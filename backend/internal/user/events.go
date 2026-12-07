package user

import "time"

// UserRegistered is published after a new account is stored. Planned subscribers:
// notification (welcome + verification email), audit.
type UserRegistered struct {
	UserID       string
	Email        string
	RegisteredAt time.Time // UTC
}

func (UserRegistered) EventName() string { return "user.registered" }
