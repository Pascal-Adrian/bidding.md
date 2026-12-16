package user

import "time"

// Events carry the user's ID, never their email or phone: admin's event log keeps every event,
// and must not keep what deleting the account erases (ADR 0012). Subscribers look it up.

// UserRegistered is published after a new account is stored. Planned subscribers:
// notification (welcome + verification email), audit.
type UserRegistered struct {
	UserID       string
	RegisteredAt time.Time // UTC
}

func (UserRegistered) EventName() string { return "user.registered" }

// PasswordResetRequested is published when someone asks for a password reset code for an
// existing account. The code is created and emailed by the subscriber, so the HTTP answer
// takes the same time whether or not the email has an account.
// Subscribers: user.reset_code (emails the code).
type PasswordResetRequested struct {
	UserID      string
	RequestedAt time.Time // UTC
}

func (PasswordResetRequested) EventName() string { return "user.password_reset_requested" }

// PasswordReset is published after a password was changed with a reset code and every
// session of the user was deleted. Planned subscribers: notification ("your password was
// changed" email), audit.
type PasswordReset struct {
	UserID  string
	ResetAt time.Time // UTC
}

func (PasswordReset) EventName() string { return "user.password_reset" }
