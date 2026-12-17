// Package user owns accounts, roles and login sessions.
package user

import (
	"context"
	"errors"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
)

// Role decides what a user may do. Stored in the users.role column (Postgres enum user_role).
type Role string

// The values come from internal/platform/auth, which other modules check roles against.
const (
	RoleUser  Role = auth.RoleUser
	RoleAdmin Role = auth.RoleAdmin
)

// User is an account. PasswordHash never leaves this module: HTTP responses use their own types.
type User struct {
	ID              string // UUID
	Email           string // normalized: trimmed, lower-case
	PasswordHash    string // argon2id hash string
	Role            Role
	Phone           string     // "" until phone verification
	EmailVerifiedAt *time.Time // nil = not verified
	PhoneVerifiedAt *time.Time // nil = not verified
	SuspendedUntil  *time.Time // nil = never suspended; a past time = no longer
	CreatedAt       time.Time

	// My account (Settings).
	DisplayName string // "" until the user sets one
	City        string
	AvatarKey   string // storage key of the profile photo; "" = none
	Notify      NotificationPrefs
}

// NotificationPrefs are the four switches of Settings → Notifications. The notification module
// reads them (from the users table) before it notifies.
type NotificationPrefs struct {
	Outbid  bool // someone bid more than me
	Watched bool // auctions I watch: ending soon, results
	Results bool // results of my auctions (as seller)
	News    bool // platform news (nothing is sent yet)
}

// Suspended reports whether u is suspended at now.
func (u User) Suspended(now time.Time) bool {
	return u.SuspendedUntil != nil && now.Before(*u.SuspendedUntil)
}

// Session is one logged-in browser. Only the SHA-256 of the cookie token is kept.
type Session struct {
	TokenHash []byte
	UserID    string
	ExpiresAt time.Time
	Device    Device
}

// Device is the browser a session was opened from, for "Signed-in devices".
type Device struct {
	UserAgent string // the User-Agent header, cut to 512 bytes
	IP        string // the client IP as chi's ClientIPFromXFF found it
}

// Channel is how a verification code reaches the user (Postgres enum verification_channel).
type Channel string

const (
	ChannelEmail         Channel = "email"
	ChannelPhone         Channel = "phone"
	ChannelPasswordReset Channel = "password_reset" // emailed, like ChannelEmail, but for a new password
)

// VerificationCode is a one-time code sent to Target (also used for password reset). Only the hash of the code is kept.
type VerificationCode struct {
	UserID    string
	Channel   Channel
	Target    string // the email address or phone number the code was sent to
	CodeHash  []byte
	Attempts  int // guesses used, including the current one
	ExpiresAt time.Time
}

// Domain errors. Handlers map them to HTTP status codes in one place.
var (
	ErrNotFound   = errors.New("user: not found")
	ErrEmailTaken = errors.New("user: email already registered")
	ErrPhoneTaken = errors.New("user: phone verified by another account")
	// ErrAdminAccount: an admin's account can't be suspended, whichever module asks.
	ErrAdminAccount = errors.New("user: admins can't be suspended")
)

// Repository stores users and sessions. PostgresRepository is the real one; service tests use a fake.
type Repository interface {
	// CreateUser inserts a user with role "user". Returns ErrEmailTaken if the email exists.
	CreateUser(ctx context.Context, email, passwordHash string) (User, error)
	// UserByEmail returns ErrNotFound if no user has this (normalized) email.
	UserByEmail(ctx context.Context, email string) (User, error)
	// ActiveUserByID returns ErrNotFound for an unknown or deleted account.
	ActiveUserByID(ctx context.Context, id string) (User, error)

	CreateSession(ctx context.Context, s Session) error
	// UserBySession returns the owner of a session that is still valid at now, or ErrNotFound.
	UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (User, error)
	// TouchSession records that the session was used at now, if the last record is older than
	// staleBefore.
	TouchSession(ctx context.Context, tokenHash []byte, now, staleBefore time.Time) error
	// DeleteSession is a no-op if the session doesn't exist (logging out twice is fine).
	DeleteSession(ctx context.Context, tokenHash []byte) error
	// DeleteUserSessions logs a user out everywhere (password change, ban).
	DeleteUserSessions(ctx context.Context, userID string) error
	// SuspendUser suspends the user until until, keeping a running suspension that ends later;
	// ErrNotFound for an unknown user.
	SuspendUser(ctx context.Context, userID string, until time.Time) error
	// ReactivateUser ends the user's suspension (no-op if none); ErrNotFound for an unknown user.
	ReactivateUser(ctx context.Context, userID string) error
	// SetRole gives the user with this (normalized) email the role; ErrNotFound for no such
	// user (or a deleted one).
	SetRole(ctx context.Context, email string, role Role) error
	// DeleteExpiredSessions removes sessions that expired at or before now; returns how many.
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error)

	// SaveVerificationCode stores c, replacing the user's previous code for c.Channel.
	SaveVerificationCode(ctx context.Context, c VerificationCode) error
	// UseVerificationAttempt spends one attempt on the user's code for ch and returns it, if the
	// code is valid at now and has fewer than maxAttempts attempts used; otherwise ErrNotFound.
	UseVerificationAttempt(ctx context.Context, userID string, ch Channel, maxAttempts int, now time.Time) (VerificationCode, error)
	// ConfirmEmail deletes the user's email code and sets email_verified_at = now, if the code
	// was sent to the user's current email. ErrNotFound if there was no such code.
	ConfirmEmail(ctx context.Context, userID string, now time.Time) error
	// PhoneTakenByOther reports whether a user other than userID has verified phone.
	PhoneTakenByOther(ctx context.Context, phone, userID string) (bool, error)
	// ConfirmPhone deletes the user's phone code and stores its target as the verified phone.
	// ErrNotFound if there was no code; ErrPhoneTaken if another user verified the number first.
	ConfirmPhone(ctx context.Context, userID string, now time.Time) error
	// ResetPassword deletes the user's password reset code, stores passwordHash and deletes all
	// of the user's sessions, if the code was sent to the user's current email. It also marks
	// the email verified (the code proved it). ErrNotFound if there was no such code.
	ResetPassword(ctx context.Context, userID, passwordHash string, now time.Time) error
}
