package user

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/mail"
)

// Password reset by email: RequestPasswordReset emails a 6-digit code (through the
// PasswordResetRequested event), ResetPassword checks it, sets the new password and logs the
// user out on every device. Codes follow the verification rules (codeTTL, maxCodeAttempts).
//
// Neither step tells a caller whether an email has an account: an unknown email gets the same
// answer as a known one (RequestPasswordReset) or as a wrong code (ResetPassword).

// resetPublishTimeout caps how long RequestPasswordReset waits for room in the bus queue.
const resetPublishTimeout = 100 * time.Millisecond

// RequestPasswordReset starts a reset for the account with req.Email, if there is one. It
// returns nil for an unknown email too. Errors: ValidationError.
func (s *Service) RequestPasswordReset(ctx context.Context, req PasswordResetCodeRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	u, err := s.repo.UserByEmail(ctx, normalizeEmail(req.Email))
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// The code is made and emailed by the subscriber (SubscribePasswordReset), after this
	// returns, so the answer doesn't take longer for an existing account. Publish blocks while
	// the subscriber's queue is full, so it gets only a short wait, and a failure is logged,
	// not returned: a slow answer or a 500 would tell the caller the account exists.
	ev := PasswordResetRequested{UserID: u.ID, Email: u.Email, RequestedAt: s.now().UTC()}
	pubCtx, cancel := context.WithTimeout(ctx, resetPublishTimeout)
	defer cancel()
	if err := s.events.Publish(pubCtx, ev); err != nil {
		s.logger.ErrorContext(ctx, "publish user.password_reset_requested", "user_id", u.ID, "err", err)
	}
	return nil
}

// SubscribePasswordReset registers the handler that emails a reset code when a reset is
// requested (Observer, like SubscribeVerification).
func (s *Service) SubscribePasswordReset(sub eventbus.Subscriber) error {
	return eventbus.On(sub, "user.reset_code", func(ctx context.Context, e PasswordResetRequested) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second) // the bus gives no deadline
		defer cancel()
		return s.sendResetCode(ctx, e.UserID, e.Email)
	})
}

func (s *Service) sendResetCode(ctx context.Context, userID, email string) error {
	code := newCode()
	err := s.repo.SaveVerificationCode(ctx, VerificationCode{
		UserID:    userID,
		Channel:   ChannelPasswordReset,
		Target:    email,
		CodeHash:  hashCode(userID, ChannelPasswordReset, code),
		ExpiresAt: s.now().Add(codeTTL),
	})
	if err != nil {
		return err
	}
	msg := mail.Message{
		To:      email,
		Subject: "Your bidding.md password reset code",
		Body: fmt.Sprintf("Your password reset code is %s.\n\nIt expires in %d minutes. "+
			"If you didn't ask to reset your password, ignore this email: your password stays the same.\n",
			code, int(codeTTL.Minutes())),
	}
	if err := s.mailer.Send(ctx, msg); err != nil {
		return fmt.Errorf("user: send password reset code to %s: %w", userID, err)
	}
	return nil
}

// ResetPassword checks the emailed code, stores the new password and deletes every session of
// the user, so a stolen session stops working. The user logs in again with the new password.
// Each call uses one of the code's attempts, right or wrong.
// Errors: ValidationError, ErrInvalidCode (also for an unknown email).
func (s *Service) ResetPassword(ctx context.Context, req ResetPasswordRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	u, err := s.repo.UserByEmail(ctx, normalizeEmail(req.Email))
	if errors.Is(err, ErrNotFound) {
		return ErrInvalidCode
	}
	if err != nil {
		return err
	}
	now := s.now()
	if _, err := s.useCode(ctx, u.ID, ChannelPasswordReset, req.Code, now); err != nil {
		return err
	}
	// Hashed only after the code matched: argon2id is the expensive part of this request.
	err = s.repo.ResetPassword(ctx, u.ID, hashPassword(req.Password, s.hashParams), now)
	if errors.Is(err, ErrNotFound) {
		return ErrInvalidCode // used by a parallel request
	}
	if err != nil {
		return err
	}

	// The password is changed, so a failed publish must not fail the request; log it.
	if err := s.events.Publish(ctx, PasswordReset{UserID: u.ID, ResetAt: now.UTC()}); err != nil {
		s.logger.ErrorContext(ctx, "publish user.password_reset", "user_id", u.ID, "err", err)
	}
	return nil
}
