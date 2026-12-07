package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/mail"
)

// Verification code rules. The rate limits in cmd/api/routes.go cap how often codes are
// sent and checked; these cap what one code is worth.
const (
	codeDigits      = 6
	codeTTL         = 15 * time.Minute
	maxCodeAttempts = 5 // after 5 guesses the code is dead and the user asks for a new one
)

var (
	// ErrInvalidCode covers a wrong, expired, used-up or never-sent code: the caller gets one
	// answer and requests a new code in every case.
	ErrInvalidCode = errors.New("user: invalid or expired verification code")
	// ErrAlreadyVerified means the email (or phone) is verified already; no code is sent.
	ErrAlreadyVerified = errors.New("user: already verified")
)

// newCode returns a random code of codeDigits digits, e.g. "042917". crypto/rand.Int picks
// uniformly in [0, 10^6), with no modulo bias.
func newCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil { // rand.Reader never fails since Go 1.24; keep the check for the API's sake
		panic(fmt.Sprintf("user: crypto/rand: %v", err))
	}
	return fmt.Sprintf("%0*d", codeDigits, n)
}

// hashCode binds a code to its user and channel, so the same digits hash differently for
// different users and an email code can't be replayed as a phone code.
func hashCode(userID string, ch Channel, code string) []byte {
	sum := sha256.Sum256([]byte(userID + ":" + string(ch) + ":" + code))
	return sum[:]
}

// SubscribeVerification registers the handler that emails a verification code when a user
// registers (Observer: the user service is both the publisher of UserRegistered and, through
// this subscription, one of its observers). Registration doesn't wait for the email, and a
// failed send doesn't fail it: the user can ask for a new code.
func (s *Service) SubscribeVerification(sub eventbus.Subscriber) error {
	return eventbus.On(sub, "user.verification", func(ctx context.Context, e UserRegistered) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second) // the bus gives no deadline
		defer cancel()
		return s.sendEmailCode(ctx, e.UserID, e.Email)
	})
}

// SendEmailCode emails a new code to u, replacing any earlier one.
// Errors: ErrAlreadyVerified.
func (s *Service) SendEmailCode(ctx context.Context, u User) error {
	if u.EmailVerifiedAt != nil {
		return ErrAlreadyVerified
	}
	return s.sendEmailCode(ctx, u.ID, u.Email)
}

func (s *Service) sendEmailCode(ctx context.Context, userID, email string) error {
	code := newCode()
	err := s.repo.SaveVerificationCode(ctx, VerificationCode{
		UserID:    userID,
		Channel:   ChannelEmail,
		Target:    email,
		CodeHash:  hashCode(userID, ChannelEmail, code),
		ExpiresAt: s.now().Add(codeTTL),
	})
	if err != nil {
		return err
	}
	msg := mail.Message{
		To:      email,
		Subject: "Your bidding.md verification code",
		Body: fmt.Sprintf("Your verification code is %s.\n\nIt expires in %d minutes. "+
			"If you didn't create a bidding.md account, ignore this email.\n", code, int(codeTTL.Minutes())),
	}
	if err := s.mailer.Send(ctx, msg); err != nil {
		return fmt.Errorf("user: send email code to %s: %w", userID, err)
	}
	return nil
}

// VerifyEmail checks code against u's email code and marks the email verified. It returns u
// with EmailVerifiedAt set. Each call uses one of the code's attempts, right or wrong.
// Errors: ValidationError, ErrAlreadyVerified, ErrInvalidCode.
func (s *Service) VerifyEmail(ctx context.Context, u User, req VerifyCodeRequest) (User, error) {
	if err := req.Validate(); err != nil {
		return User{}, err
	}
	if u.EmailVerifiedAt != nil {
		return User{}, ErrAlreadyVerified
	}
	now := s.now()
	c, err := s.repo.UseVerificationAttempt(ctx, u.ID, ChannelEmail, maxCodeAttempts, now)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrInvalidCode
	}
	if err != nil {
		return User{}, err
	}
	// Constant-time compare, like the password check: timing must not leak matching bytes.
	if subtle.ConstantTimeCompare(c.CodeHash, hashCode(u.ID, ChannelEmail, req.Code)) != 1 {
		return User{}, ErrInvalidCode
	}
	if err := s.repo.ConfirmEmail(ctx, u.ID, now); errors.Is(err, ErrNotFound) {
		return User{}, ErrInvalidCode // used by a parallel request, or sent to an older address
	} else if err != nil {
		return User{}, err
	}
	u.EmailVerifiedAt = &now
	return u, nil
}
