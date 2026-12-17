package user

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/mail"
)

// fakeRepo is an in-memory Repository for service tests.
type fakeRepo struct {
	mu       sync.Mutex
	users    map[string]User             // by email
	sessions map[string]Session          // by string(token hash)
	codes    map[string]VerificationCode // by userID + ":" + channel
	nextID   int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{users: map[string]User{}, sessions: map[string]Session{}, codes: map[string]VerificationCode{}}
}

func (r *fakeRepo) CreateUser(_ context.Context, email, passwordHash string) (User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.users[email]; ok {
		return User{}, ErrEmailTaken
	}
	r.nextID++
	u := User{ID: fmt.Sprintf("user-%d", r.nextID), Email: email,
		PasswordHash: passwordHash, Role: RoleUser, CreatedAt: time.Now()}
	r.users[email] = u
	return u, nil
}

func (r *fakeRepo) UserByEmail(_ context.Context, email string) (User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[email]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (r *fakeRepo) ActiveUserByID(_ context.Context, id string) (User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.ID == id {
			return u, nil
		}
	}
	return User{}, ErrNotFound
}

func (r *fakeRepo) CreateSession(_ context.Context, s Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[string(s.TokenHash)] = s
	return nil
}

func (r *fakeRepo) TouchSession(context.Context, []byte, time.Time, time.Time) error { return nil }

func (r *fakeRepo) UserBySession(_ context.Context, tokenHash []byte, now time.Time) (User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[string(tokenHash)]
	if !ok || !s.ExpiresAt.After(now) {
		return User{}, ErrNotFound
	}
	for _, u := range r.users {
		if u.ID == s.UserID && !u.Suspended(now) { // like GetUserBySession
			return u, nil
		}
	}
	return User{}, ErrNotFound
}

func (r *fakeRepo) DeleteSession(_ context.Context, tokenHash []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, string(tokenHash))
	return nil
}

func (r *fakeRepo) DeleteUserSessions(_ context.Context, userID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, s := range r.sessions {
		if s.UserID == userID {
			delete(r.sessions, k)
		}
	}
	return nil
}

func (r *fakeRepo) DeleteExpiredSessions(context.Context, time.Time) (int64, error) { return 0, nil }

func (r *fakeRepo) SetRole(_ context.Context, email string, role Role) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[email]
	if !ok {
		return ErrNotFound
	}
	u.Role = role
	r.users[email] = u
	return nil
}

func (r *fakeRepo) SuspendUser(_ context.Context, userID string, until time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for email, u := range r.users {
		if u.ID == userID {
			u.SuspendedUntil = &until
			r.users[email] = u
			return nil
		}
	}
	return ErrNotFound
}

func (r *fakeRepo) ReactivateUser(_ context.Context, userID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for email, u := range r.users {
		if u.ID == userID {
			u.SuspendedUntil = nil
			r.users[email] = u
			return nil
		}
	}
	return ErrNotFound
}

func (r *fakeRepo) SaveVerificationCode(_ context.Context, c VerificationCode) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.Attempts = 0
	r.codes[c.UserID+":"+string(c.Channel)] = c
	return nil
}

func (r *fakeRepo) UseVerificationAttempt(_ context.Context, userID string, ch Channel, maxAttempts int, now time.Time) (VerificationCode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := userID + ":" + string(ch)
	c, ok := r.codes[key]
	if !ok || !c.ExpiresAt.After(now) || c.Attempts >= maxAttempts {
		return VerificationCode{}, ErrNotFound
	}
	c.Attempts++
	r.codes[key] = c
	return c, nil
}

func (r *fakeRepo) ConfirmEmail(_ context.Context, userID string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := userID + ":" + string(ChannelEmail)
	c, ok := r.codes[key]
	if !ok {
		return ErrNotFound
	}
	delete(r.codes, key)
	u, ok := r.users[c.Target]
	if !ok || u.ID != userID {
		return ErrNotFound
	}
	u.EmailVerifiedAt = &now
	r.users[c.Target] = u
	return nil
}

func (r *fakeRepo) PhoneTakenByOther(_ context.Context, phone, userID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.Phone == phone && u.ID != userID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) ConfirmPhone(_ context.Context, userID string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := userID + ":" + string(ChannelPhone)
	c, ok := r.codes[key]
	if !ok {
		return ErrNotFound
	}
	for _, u := range r.users { // the unique index on users.phone
		if u.Phone == c.Target && u.ID != userID {
			return ErrPhoneTaken
		}
	}
	delete(r.codes, key)
	for email, u := range r.users {
		if u.ID == userID {
			u.Phone, u.PhoneVerifiedAt = c.Target, &now
			r.users[email] = u
		}
	}
	return nil
}

func (r *fakeRepo) ResetPassword(_ context.Context, userID, passwordHash string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := userID + ":" + string(ChannelPasswordReset)
	c, ok := r.codes[key]
	if !ok {
		return ErrNotFound
	}
	delete(r.codes, key)
	u, ok := r.users[c.Target]
	if !ok || u.ID != userID {
		return ErrNotFound
	}
	u.PasswordHash = passwordHash
	if u.EmailVerifiedAt == nil {
		u.EmailVerifiedAt = &now
	}
	r.users[c.Target] = u
	for k, s := range r.sessions {
		if s.UserID == userID {
			delete(r.sessions, k)
		}
	}
	return nil
}

// fakeSMS keeps sent texts by phone number.
type fakeSMS struct {
	mu   sync.Mutex
	sent map[string]string // phone → last text
}

func (f *fakeSMS) Send(_ context.Context, to, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sent == nil {
		f.sent = map[string]string{}
	}
	f.sent[to] = text
	return nil
}

// fakeMailer keeps sent messages; err makes Send fail.
type fakeMailer struct {
	mu   sync.Mutex
	sent []mail.Message
	err  error
}

func (m *fakeMailer) Send(_ context.Context, msg mail.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	return m.err
}

// last returns the most recent message, or fails the test if nothing was sent.
func (m *fakeMailer) last(t *testing.T) mail.Message {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		t.Fatal("no email sent")
	}
	return m.sent[len(m.sent)-1]
}

// recordingPublisher keeps published events; err makes Publish fail.
type recordingPublisher struct {
	events []eventbus.Event
	err    error
}

func (p *recordingPublisher) Publish(_ context.Context, e eventbus.Event) error {
	p.events = append(p.events, e)
	return p.err
}

// newTestService returns a service with cheap hashing, a fakeMailer (see mailerOf) and a
// clock the test can move.
func newTestService(pub eventbus.Publisher) (*Service, *fakeRepo, *time.Time) {
	repo := newFakeRepo()
	s := NewService(repo, pub, &fakeMailer{}, &fakeSMS{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.hashParams = cheapParams
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, repo, &now
}

// mailerOf returns the fakeMailer that newTestService installed.
func mailerOf(s *Service) *fakeMailer { return s.mailer.(*fakeMailer) }

// smsTo returns the last text the fakeSMS installed by newTestService sent to phone.
func smsTo(s *Service, phone string) string {
	f := s.sms.(*fakeSMS)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent[phone]
}

func TestServiceRegister(t *testing.T) {
	pub := &recordingPublisher{}
	s, repo, now := newTestService(pub)
	ctx := context.Background()

	login, err := s.Register(ctx, RegisterRequest{Email: "  Ana@Example.MD ", Password: "correct horse battery"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if login.User.Email != "ana@example.md" || login.User.Role != RoleUser {
		t.Errorf("user = %+v; want normalized email and role user", login.User)
	}
	if login.Token == "" || !login.ExpiresAt.Equal(now.Add(DefaultSessionTTL)) {
		t.Errorf("login = %+v; want a token expiring in %s", login, DefaultSessionTTL)
	}
	if _, ok := repo.sessions[string(hashToken(login.Token))]; !ok {
		t.Error("session not stored under the token's hash")
	}
	if strings.Contains(repo.users["ana@example.md"].PasswordHash, "correct horse") {
		t.Error("password stored in clear")
	}

	if len(pub.events) != 1 {
		t.Fatalf("published %d events, want 1", len(pub.events))
	}
	ev, ok := pub.events[0].(UserRegistered)
	if !ok || ev.UserID != login.User.ID || ev.EventName() != "user.registered" {
		t.Errorf("event = %#v; want UserRegistered for %s", pub.events[0], login.User.ID)
	}

	t.Run("same email, other case", func(t *testing.T) {
		_, err := s.Register(ctx, RegisterRequest{Email: "ANA@example.md", Password: "another password"})
		if !errors.Is(err, ErrEmailTaken) {
			t.Errorf("err = %v, want ErrEmailTaken", err)
		}
	})
	t.Run("invalid request", func(t *testing.T) {
		var verr ValidationError
		if _, err := s.Register(ctx, RegisterRequest{Email: "nope"}); !errors.As(err, &verr) {
			t.Errorf("err = %v, want ValidationError", err)
		}
	})
}

// TestServiceRegisterPublishFails checks that a bus failure doesn't undo a stored account.
func TestServiceRegisterPublishFails(t *testing.T) {
	s, _, _ := newTestService(&recordingPublisher{err: eventbus.ErrClosed})
	if _, err := s.Register(context.Background(), RegisterRequest{Email: "ion@example.md", Password: "correct horse battery"}); err != nil {
		t.Errorf("Register = %v, want success even though publish failed", err)
	}
}

func TestServiceLogin(t *testing.T) {
	s, _, _ := newTestService(&recordingPublisher{})
	ctx := context.Background()
	if _, err := s.Register(ctx, RegisterRequest{Email: "ana@example.md", Password: "correct horse battery"}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	tests := []struct {
		name    string
		req     LoginRequest
		wantErr error
	}{
		{name: "right password", req: LoginRequest{Email: "ana@example.md", Password: "correct horse battery"}},
		{name: "email in other case", req: LoginRequest{Email: " ANA@example.md", Password: "correct horse battery"}},
		{name: "wrong password", req: LoginRequest{Email: "ana@example.md", Password: "wrong horse battery"}, wantErr: ErrInvalidCredentials},
		{name: "unknown email: same error", req: LoginRequest{Email: "ion@example.md", Password: "correct horse battery"}, wantErr: ErrInvalidCredentials},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			login, err := s.Login(ctx, tt.req)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Login err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && login.Token == "" {
				t.Error("no session token")
			}
		})
	}
}

// TestServiceSuspend: a suspension logs the user out everywhere and refuses logins (after
// the password check) until it ends; then logging in works again.
func TestServiceSuspend(t *testing.T) {
	s, _, now := newTestService(&recordingPublisher{})
	ctx := context.Background()
	creds := LoginRequest{Email: "ana@example.md", Password: "correct horse battery"}
	reg, err := s.Register(ctx, RegisterRequest{Email: creds.Email, Password: creds.Password})
	if err != nil {
		t.Fatal(err)
	}
	until := now.Add(3 * 24 * time.Hour)
	if err := s.Suspend(ctx, reg.User.ID, until); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if _, err := s.Authenticate(ctx, reg.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("old session: %v, want ErrUnauthenticated", err)
	}
	_, err = s.Login(ctx, creds)
	var serr *SuspendedError
	if !errors.As(err, &serr) || !errors.Is(err, ErrSuspended) || !serr.Until.Equal(until) {
		t.Errorf("Login while suspended: %v, want SuspendedError until %s", err, until)
	}
	if _, err := s.Login(ctx, LoginRequest{Email: creds.Email, Password: "wrong horse battery"}); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password while suspended: %v, want ErrInvalidCredentials (no hint)", err)
	}
	if err := s.Suspend(ctx, "nobody", until); !errors.Is(err, ErrNotFound) {
		t.Errorf("Suspend(unknown): %v, want ErrNotFound", err)
	}
	admin, err := s.Register(ctx, RegisterRequest{Email: "admin@example.md", Password: creds.Password})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.GrantAdmin(ctx, "admin@example.md"); err != nil {
		t.Fatal(err)
	}
	if err := s.Suspend(ctx, admin.User.ID, until); !errors.Is(err, ErrAdminAccount) {
		t.Errorf("Suspend(admin): %v, want ErrAdminAccount", err)
	}
	if _, err := s.Authenticate(ctx, admin.Token); err != nil {
		t.Errorf("the admin's session after the refusal: %v, want still valid", err)
	}
	*now = until
	if _, err := s.Login(ctx, creds); err != nil {
		t.Errorf("Login when the suspension ended: %v", err)
	}
}

func TestServiceAuthenticate(t *testing.T) {
	s, _, now := newTestService(&recordingPublisher{})
	ctx := context.Background()
	login, err := s.Register(ctx, RegisterRequest{Email: "ana@example.md", Password: "correct horse battery"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	if u, err := s.Authenticate(ctx, login.Token); err != nil || u.ID != login.User.ID {
		t.Errorf("Authenticate(valid) = %+v, %v; want user %s", u, err, login.User.ID)
	}
	for _, tok := range []string{"", "not-a-real-token"} {
		if _, err := s.Authenticate(ctx, tok); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("Authenticate(%q) err = %v, want ErrUnauthenticated", tok, err)
		}
	}

	t.Run("expired", func(t *testing.T) {
		saved := *now
		*now = now.Add(DefaultSessionTTL)
		defer func() { *now = saved }()
		if _, err := s.Authenticate(ctx, login.Token); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("err = %v, want ErrUnauthenticated after %s", err, DefaultSessionTTL)
		}
	})

	t.Run("after logout", func(t *testing.T) {
		if err := s.Logout(ctx, login.Token); err != nil {
			t.Fatalf("Logout: %v", err)
		}
		if _, err := s.Authenticate(ctx, login.Token); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("err = %v, want ErrUnauthenticated", err)
		}
		if err := s.Logout(ctx, login.Token); err != nil {
			t.Errorf("second Logout = %v, want nil", err)
		}
	})
}
