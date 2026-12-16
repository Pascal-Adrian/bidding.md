package user

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/mail"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/sms"
)

// DefaultSessionTTL is how long a login lasts. Fixed (not sliding): after 30 days the user
// logs in again.
const DefaultSessionTTL = 30 * 24 * time.Hour

var (
	// ErrInvalidCredentials is the one answer for an unknown email and a wrong password, so a
	// login attempt can't tell which emails have accounts.
	ErrInvalidCredentials = errors.New("user: invalid email or password")
	// ErrUnauthenticated means the session token is missing, unknown or expired.
	ErrUnauthenticated = errors.New("user: not logged in")
	// ErrSuspended: a moderator suspended the account; Login returns a *SuspendedError.
	ErrSuspended = errors.New("user: account suspended")
)

// SuspendedError is ErrSuspended with the time the suspension ends.
type SuspendedError struct{ Until time.Time }

func (e *SuspendedError) Error() string {
	return "user: account suspended until " + e.Until.Format(time.RFC3339)
}

func (e *SuspendedError) Unwrap() error { return ErrSuspended }

// Service is the user module's business logic: accounts, sessions and verification.
type Service struct {
	repo       Repository
	events     eventbus.Publisher
	mailer     mail.Sender // email verification codes
	sms        sms.Sender  // phone verification codes
	logger     *slog.Logger
	now        func() time.Time // time.Now; tests replace it to move the clock
	sessionTTL time.Duration
	hashParams argonParams // defaultParams; tests use cheaper ones
}

func NewService(repo Repository, events eventbus.Publisher, mailer mail.Sender, smsSender sms.Sender, logger *slog.Logger) *Service {
	return &Service{
		repo:       repo,
		events:     events,
		mailer:     mailer,
		sms:        smsSender,
		logger:     logger,
		now:        time.Now,
		sessionTTL: DefaultSessionTTL,
		hashParams: defaultParams,
	}
}

// Login is what Register and Login return: the user and the session for the cookie.
type Login struct {
	User      User
	Token     string // goes into the cookie; never stored
	ExpiresAt time.Time
}

// GrantAdmin makes the user with this email an admin (a moderator). Only the development hook
// POST /api/dev/users/admin calls it: there is no screen for roles yet. ErrNotFound for no such
// user. Sessions read the role on every request, so it applies at once.
func (s *Service) GrantAdmin(ctx context.Context, email string) error {
	return s.repo.SetRole(ctx, normalizeEmail(email), RoleAdmin)
}

// Register creates an account with role "user", logs it in and publishes UserRegistered.
// Errors: ValidationError, ErrEmailTaken.
func (s *Service) Register(ctx context.Context, req RegisterRequest) (Login, error) {
	if err := req.Validate(); err != nil {
		return Login{}, err
	}
	u, err := s.repo.CreateUser(ctx, normalizeEmail(req.Email), hashPassword(req.Password, s.hashParams))
	if err != nil {
		return Login{}, err
	}

	// The account is stored, so a failed publish must not fail the registration: the event
	// only drives side effects (emails). Log it so it can be noticed.
	ev := UserRegistered{UserID: u.ID, RegisteredAt: u.CreatedAt.UTC()}
	if err := s.events.Publish(ctx, ev); err != nil {
		s.logger.ErrorContext(ctx, "publish user.registered", "user_id", u.ID, "err", err)
	}

	return s.startSession(ctx, u, req.Device)
}

// Login checks the email and password and starts a new session.
// Errors: ValidationError, ErrInvalidCredentials.
func (s *Service) Login(ctx context.Context, req LoginRequest) (Login, error) {
	if err := req.Validate(); err != nil {
		return Login{}, err
	}
	u, err := s.repo.UserByEmail(ctx, normalizeEmail(req.Email))
	if errors.Is(err, ErrNotFound) {
		_, _ = verifyPassword(req.Password, dummyHash()) // same work as a real check; see dummyHash
		return Login{}, ErrInvalidCredentials
	}
	if err != nil {
		return Login{}, err
	}

	ok, err := verifyPassword(req.Password, u.PasswordHash)
	if err != nil {
		return Login{}, fmt.Errorf("user: verify password of %s: %w", u.ID, err)
	}
	if !ok {
		return Login{}, ErrInvalidCredentials
	}
	if u.Suspended(s.now()) { // only after the password: don't tell strangers who is suspended
		return Login{}, &SuspendedError{Until: *u.SuspendedUntil}
	}
	return s.startSession(ctx, u, req.Device)
}

// Suspend suspends the user until until (a moderator's action, from messaging or admin) and
// logs them out everywhere. Until then Login is refused, so they can't bid or post either.
// Errors: ErrAdminAccount, ErrNotFound (unknown or deleted). The admin rule is checked here, not
// only by the callers, so no path to a suspension can skip it.
func (s *Service) Suspend(ctx context.Context, userID string, until time.Time) error {
	u, err := s.repo.ActiveUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.Role == RoleAdmin {
		return ErrAdminAccount
	}
	if err := s.repo.SuspendUser(ctx, userID, until.UTC()); err != nil {
		return err
	}
	return s.repo.DeleteUserSessions(ctx, userID)
}

// Reactivate ends a suspension early (a moderator's action, from admin): the user can log in
// again. Their sessions were deleted when they were suspended, so nothing else changes.
func (s *Service) Reactivate(ctx context.Context, userID string) error {
	return s.repo.ReactivateUser(ctx, userID)
}

// Logout ends the session behind token. An empty or unknown token is not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repo.DeleteSession(ctx, hashToken(token))
}

// Authenticate returns the user who owns a valid session token, or ErrUnauthenticated.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrUnauthenticated
	}
	hash, now := hashToken(token), s.now()
	u, err := s.repo.UserBySession(ctx, hash, now)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, err
	}
	// "Last active" is only shown to the user: a failure is logged, not fatal.
	if err := s.repo.TouchSession(ctx, hash, now, now.Add(-touchEvery)); err != nil {
		s.logger.WarnContext(ctx, "touch session", "err", err)
	}
	return u, nil
}

// maxUserAgent is how much of the User-Agent header a session keeps (sessions.user_agent).
const maxUserAgent = 512

// touchEvery is how stale a session's last-used time may get before a request updates it.
const touchEvery = 5 * time.Minute

func (s *Service) startSession(ctx context.Context, u User, d Device) (Login, error) {
	token, hash := newSessionToken()
	expires := s.now().Add(s.sessionTTL)
	if len(d.UserAgent) > maxUserAgent {
		d.UserAgent = strings.ToValidUTF8(d.UserAgent[:maxUserAgent], "")
	}
	if err := s.repo.CreateSession(ctx, Session{TokenHash: hash, UserID: u.ID, ExpiresAt: expires, Device: d}); err != nil {
		return Login{}, err
	}
	return Login{User: u, Token: token, ExpiresAt: expires}, nil
}
