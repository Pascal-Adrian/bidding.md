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
	CreatedAt       time.Time
}

// Session is one logged-in browser. Only the SHA-256 of the cookie token is kept.
type Session struct {
	TokenHash []byte
	UserID    string
	ExpiresAt time.Time
}

// Domain errors. Handlers map them to HTTP status codes in one place.
var (
	ErrNotFound   = errors.New("user: not found")
	ErrEmailTaken = errors.New("user: email already registered")
)

// Repository stores users and sessions. PostgresRepository is the real one; service tests use a fake.
type Repository interface {
	// CreateUser inserts a user with role "user". Returns ErrEmailTaken if the email exists.
	CreateUser(ctx context.Context, email, passwordHash string) (User, error)
	// UserByEmail returns ErrNotFound if no user has this (normalized) email.
	UserByEmail(ctx context.Context, email string) (User, error)

	CreateSession(ctx context.Context, s Session) error
	// UserBySession returns the owner of a session that is still valid at now, or ErrNotFound.
	UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (User, error)
	// DeleteSession is a no-op if the session doesn't exist (logging out twice is fine).
	DeleteSession(ctx context.Context, tokenHash []byte) error
	// DeleteUserSessions logs a user out everywhere (password change, ban).
	DeleteUserSessions(ctx context.Context, userID string) error
	// DeleteExpiredSessions removes sessions that expired at or before now; returns how many.
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error)
}
