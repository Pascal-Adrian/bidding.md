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
		return s.emailCode(ctx, e.UserID, s.sendEmailCode)
	})
}

// emailCode is what both code subscribers do: look up the account's email (events carry only the
// user ID) and send a code to it. An account deleted in the meantime gets nothing.
func (s *Service) emailCode(ctx context.Context, userID string, send func(ctx context.Context, userID, email string) error) error {
	u, err := s.repo.ActiveUserByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return send(ctx, u.ID, u.Email)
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
	if _, err := s.useCode(ctx, u.ID, ChannelEmail, req.Code, now); err != nil {
		return User{}, err
	}
	if err := s.repo.ConfirmEmail(ctx, u.ID, now); errors.Is(err, ErrNotFound) {
		return User{}, ErrInvalidCode // used by a parallel request, or sent to an older address
	} else if err != nil {
		return User{}, err
	}
	u.EmailVerifiedAt = &now
	return u, nil
}

// SendPhoneCode texts a new code to the number in req, replacing any earlier phone code. The
// number becomes u's phone only when the code is verified. Changing a verified phone is not
// supported yet. Errors: ValidationError, ErrAlreadyVerified, ErrPhoneTaken.
func (s *Service) SendPhoneCode(ctx context.Context, u User, req PhoneRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	if u.PhoneVerifiedAt != nil {
		return ErrAlreadyVerified
	}
	phone, _ := normalizePhone(req.Phone) // Validate checked it
	// Checked before sending, so nobody pays for an SMS that can never be confirmed;
	// ConfirmPhone checks again (unique index) in case of a race.
	taken, err := s.repo.PhoneTakenByOther(ctx, phone, u.ID)
	if err != nil {
		return err
	}
	if taken {
		return ErrPhoneTaken
	}

	code := newCode()
	err = s.repo.SaveVerificationCode(ctx, VerificationCode{
		UserID:    u.ID,
		Channel:   ChannelPhone,
		Target:    phone,
		CodeHash:  hashCode(u.ID, ChannelPhone, code),
		ExpiresAt: s.now().Add(codeTTL),
	})
	if err != nil {
		return err
	}
	text := fmt.Sprintf("bidding.md code: %s. Valid %d min.", code, int(codeTTL.Minutes()))
	if err := s.sms.Send(ctx, phone, text); err != nil {
		return fmt.Errorf("user: send phone code to %s: %w", u.ID, err)
	}
	return nil
}

// VerifyPhone checks code against u's phone code and stores the number as u's verified phone.
// It returns u with Phone and PhoneVerifiedAt set.
// Errors: ValidationError, ErrAlreadyVerified, ErrInvalidCode, ErrPhoneTaken.
func (s *Service) VerifyPhone(ctx context.Context, u User, req VerifyCodeRequest) (User, error) {
	if err := req.Validate(); err != nil {
		return User{}, err
	}
	if u.PhoneVerifiedAt != nil {
		return User{}, ErrAlreadyVerified
	}
	now := s.now()
	c, err := s.useCode(ctx, u.ID, ChannelPhone, req.Code, now)
	if err != nil {
		return User{}, err
	}
	if err := s.repo.ConfirmPhone(ctx, u.ID, now); errors.Is(err, ErrNotFound) {
		return User{}, ErrInvalidCode // used by a parallel request
	} else if err != nil {
		return User{}, err // includes ErrPhoneTaken
	}
	u.Phone, u.PhoneVerifiedAt = c.Target, &now
	return u, nil
}

// useCode spends one attempt on the user's code for ch and checks code against it.
// Errors: ErrInvalidCode (wrong, expired, used up or never sent).
func (s *Service) useCode(ctx context.Context, userID string, ch Channel, code string, now time.Time) (VerificationCode, error) {
	c, err := s.repo.UseVerificationAttempt(ctx, userID, ch, maxCodeAttempts, now)
	if errors.Is(err, ErrNotFound) {
		return VerificationCode{}, ErrInvalidCode
	}
	if err != nil {
		return VerificationCode{}, err
	}
	// Constant-time compare, like the password check: timing must not leak matching bytes.
	if subtle.ConstantTimeCompare(c.CodeHash, hashCode(userID, ch, code)) != 1 {
		return VerificationCode{}, ErrInvalidCode
	}
	return c, nil
}
