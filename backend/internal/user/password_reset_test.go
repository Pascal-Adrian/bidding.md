package user

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

const newPassword = "a brand new passphrase"

func TestPasswordResetRequestsValidate(t *testing.T) {
	tests := []struct {
		name       string
		req        interface{ Validate() error }
		wantFields []string // fields with an error; nil = valid
	}{
		{"send: valid", PasswordResetCodeRequest{Email: "ana@example.md"}, nil},
		{"send: bad email", PasswordResetCodeRequest{Email: "ana@"}, []string{"email"}},
		{"reset: valid", ResetPasswordRequest{Email: "ana@example.md", Code: "042917", Password: newPassword}, nil},
		{"reset: everything wrong", ResetPasswordRequest{Email: "", Code: "12a", Password: "short"}, []string{"code", "email", "password"}},
		{"reset: password too long", ResetPasswordRequest{Email: "ana@example.md", Code: "042917", Password: strings.Repeat("é", maxPasswordLen+1)}, []string{"password"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			var verr ValidationError
			if tt.wantFields == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if !errors.As(err, &verr) {
				t.Fatalf("Validate() = %v, want ValidationError", err)
			}
			for _, f := range tt.wantFields {
				if _, ok := verr[f]; !ok {
					t.Errorf("no error for field %q in %v", f, verr)
				}
			}
			if len(verr) != len(tt.wantFields) {
				t.Errorf("errors for %v, want only %v", verr, tt.wantFields)
			}
		})
	}
}

func TestServiceRequestPasswordReset(t *testing.T) {
	ctx := context.Background()
	pub := &recordingPublisher{}
	s, _, now := newTestService(pub)
	login, err := s.Register(ctx, RegisterRequest{Email: "ana@example.md", Password: "correct horse battery"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	pub.events = nil // drop UserRegistered

	t.Run("existing account, email typed differently", func(t *testing.T) {
		if err := s.RequestPasswordReset(ctx, PasswordResetCodeRequest{Email: " Ana@Example.md "}); err != nil {
			t.Fatalf("RequestPasswordReset: %v", err)
		}
		want := PasswordResetRequested{UserID: login.User.ID, Email: "ana@example.md", RequestedAt: now.UTC()}
		if len(pub.events) != 1 || pub.events[0] != want {
			t.Errorf("published %v, want [%v]", pub.events, want)
		}
	})
	t.Run("unknown email: same answer, nothing published", func(t *testing.T) {
		pub.events = nil
		if err := s.RequestPasswordReset(ctx, PasswordResetCodeRequest{Email: "nobody@example.md"}); err != nil {
			t.Errorf("err = %v, want nil (must not reveal which emails have accounts)", err)
		}
		if len(pub.events) != 0 {
			t.Errorf("published %v for an unknown email", pub.events)
		}
	})
	t.Run("invalid email", func(t *testing.T) {
		var verr ValidationError
		if err := s.RequestPasswordReset(ctx, PasswordResetCodeRequest{Email: "ana@"}); !errors.As(err, &verr) {
			t.Errorf("err = %v, want ValidationError", err)
		}
	})
}

func TestServiceResetPassword(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		// prepare runs after a reset code was emailed and returns the request to send.
		prepare func(s *Service, now *time.Time, u User, code string) ResetPasswordRequest
		wantErr error
	}{
		{name: "right code", prepare: func(_ *Service, _ *time.Time, u User, code string) ResetPasswordRequest {
			return ResetPasswordRequest{Email: u.Email, Code: code, Password: newPassword}
		}},
		{name: "wrong code", wantErr: ErrInvalidCode, prepare: func(_ *Service, _ *time.Time, u User, _ string) ResetPasswordRequest {
			return ResetPasswordRequest{Email: u.Email, Code: "000000", Password: newPassword}
		}},
		{name: "expired", wantErr: ErrInvalidCode, prepare: func(_ *Service, now *time.Time, u User, code string) ResetPasswordRequest {
			*now = now.Add(codeTTL)
			return ResetPasswordRequest{Email: u.Email, Code: code, Password: newPassword}
		}},
		{name: "locked after 5 wrong guesses", wantErr: ErrInvalidCode, prepare: func(s *Service, _ *time.Time, u User, code string) ResetPasswordRequest {
			for range maxCodeAttempts {
				s.ResetPassword(ctx, ResetPasswordRequest{Email: u.Email, Code: "000000", Password: newPassword})
			}
			return ResetPasswordRequest{Email: u.Email, Code: code, Password: newPassword}
		}},
		{name: "unknown email answers like a wrong code", wantErr: ErrInvalidCode, prepare: func(_ *Service, _ *time.Time, _ User, code string) ResetPasswordRequest {
			return ResetPasswordRequest{Email: "nobody@example.md", Code: code, Password: newPassword}
		}},
		{name: "an email verification code is not a reset code", wantErr: ErrInvalidCode, prepare: func(s *Service, _ *time.Time, u User, _ string) ResetPasswordRequest {
			if err := s.SendEmailCode(ctx, u); err != nil {
				panic(err)
			}
			return ResetPasswordRequest{Email: u.Email, Code: codeIn(t, mailerOf(s).last(t).Body), Password: newPassword}
		}},
		{name: "new password too short", wantErr: ValidationError{}, prepare: func(_ *Service, _ *time.Time, u User, code string) ResetPasswordRequest {
			return ResetPasswordRequest{Email: u.Email, Code: code, Password: "short"}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pub := &recordingPublisher{}
			s, repo, now := newTestService(pub)
			login, err := s.Register(ctx, RegisterRequest{Email: "ana@example.md", Password: "correct horse battery"})
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			u := login.User
			if err := s.sendResetCode(ctx, u.ID, u.Email); err != nil {
				t.Fatalf("sendResetCode: %v", err)
			}
			req := tt.prepare(s, now, u, codeIn(t, mailerOf(s).last(t).Body))

			err = s.ResetPassword(ctx, req)
			var verr ValidationError
			switch {
			case errors.As(tt.wantErr, &verr):
				if !errors.As(err, &verr) {
					t.Fatalf("err = %v, want ValidationError", err)
				}
			case !errors.Is(err, tt.wantErr):
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if _, err := s.Login(ctx, LoginRequest{Email: u.Email, Password: "correct horse battery"}); err != nil {
					t.Errorf("old password stopped working after a failed reset: %v", err)
				}
				return
			}

			if _, err := s.Authenticate(ctx, login.Token); !errors.Is(err, ErrUnauthenticated) {
				t.Errorf("old session still valid (err = %v); reset must log out every device", err)
			}
			if _, err := s.Login(ctx, LoginRequest{Email: u.Email, Password: "correct horse battery"}); !errors.Is(err, ErrInvalidCredentials) {
				t.Errorf("old password login err = %v, want ErrInvalidCredentials", err)
			}
			if _, err := s.Login(ctx, LoginRequest{Email: u.Email, Password: newPassword}); err != nil {
				t.Errorf("new password login: %v", err)
			}
			if repo.users[u.Email].EmailVerifiedAt == nil {
				t.Error("email not marked verified, although the code proved it")
			}
			if err := s.ResetPassword(ctx, req); !errors.Is(err, ErrInvalidCode) {
				t.Errorf("second use of the code err = %v, want ErrInvalidCode", err)
			}
			last := pub.events[len(pub.events)-1]
			if want := (PasswordReset{UserID: u.ID, ResetAt: now.UTC()}); last != want {
				t.Errorf("last event = %v, want %v", last, want)
			}
		})
	}
}

// TestSubscribePasswordReset wires the service to a real bus (Observer): a reset request
// publishes PasswordResetRequested, and the subscriber emails a code that resets the password.
func TestSubscribePasswordReset(t *testing.T) {
	ctx := context.Background()
	bus := eventbus.New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	s, _, _ := newTestService(bus)
	if err := s.SubscribePasswordReset(bus); err != nil {
		t.Fatalf("SubscribePasswordReset: %v", err)
	}
	if _, err := s.Register(ctx, RegisterRequest{Email: "ion@example.md", Password: "correct horse battery"}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	if err := s.RequestPasswordReset(ctx, PasswordResetCodeRequest{Email: "ion@example.md"}); err != nil {
		t.Fatalf("RequestPasswordReset: %v", err)
	}
	shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := bus.Shutdown(shutdownCtx); err != nil { // drains the queue: the handler has run after this
		t.Fatalf("Shutdown: %v", err)
	}

	msg := mailerOf(s).last(t)
	req := ResetPasswordRequest{Email: "ion@example.md", Code: codeIn(t, msg.Body), Password: newPassword}
	if err := s.ResetPassword(ctx, req); err != nil || msg.To != "ion@example.md" {
		t.Errorf("email to %q; ResetPassword with its code = %v; want ion@example.md, nil", msg.To, err)
	}
}
