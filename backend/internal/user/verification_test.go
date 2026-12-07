package user

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

var sixDigits = regexp.MustCompile(`\b\d{6}\b`)

// codeIn extracts the verification code from an email body.
func codeIn(t *testing.T, body string) string {
	t.Helper()
	code := sixDigits.FindString(body)
	if code == "" {
		t.Fatalf("no 6-digit code in email body %q", body)
	}
	return code
}

func TestNewCode(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		c := newCode()
		if len(c) != codeDigits || !sixDigits.MatchString(c) {
			t.Fatalf("code %q is not %d digits", c, codeDigits)
		}
		seen[c] = true
	}
	if len(seen) < 45 { // 50 draws from 10^6 values: repeats are possible but rare
		t.Errorf("only %d distinct codes in 50; not random?", len(seen))
	}
}

func TestHashCodeIsBound(t *testing.T) {
	h := hashCode("user-1", ChannelEmail, "123456")
	if bytes.Equal(h, hashCode("user-2", ChannelEmail, "123456")) {
		t.Error("same code for another user hashes the same")
	}
	if bytes.Equal(h, hashCode("user-1", ChannelPhone, "123456")) {
		t.Error("same code on another channel hashes the same")
	}
}

func TestVerifyCodeRequestValidate(t *testing.T) {
	tests := []struct {
		code string
		ok   bool
	}{
		{"042917", true},
		{"", false},
		{"12345", false},
		{"1234567", false},
		{"12a456", false},
		{" 123456", false},
		{"١٢٣٤٥٦", false}, // non-ASCII digits
	}
	for _, tt := range tests {
		err := VerifyCodeRequest{Code: tt.code}.Validate()
		if (err == nil) != tt.ok {
			t.Errorf("Validate(%q) = %v, want ok=%v", tt.code, err, tt.ok)
		}
	}
}

// registered returns a service and a freshly registered (unverified) user.
func registered(t *testing.T) (*Service, *fakeRepo, *time.Time, User) {
	t.Helper()
	s, repo, now := newTestService(&recordingPublisher{})
	login, err := s.Register(context.Background(), RegisterRequest{Email: "ana@example.md", Password: "correct horse battery"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return s, repo, now, login.User
}

func TestServiceSendEmailCode(t *testing.T) {
	s, repo, now, u := registered(t)
	if err := s.SendEmailCode(context.Background(), u); err != nil {
		t.Fatalf("SendEmailCode: %v", err)
	}

	msg := mailerOf(s).last(t)
	code := codeIn(t, msg.Body)
	if msg.To != "ana@example.md" {
		t.Errorf("sent to %q, want ana@example.md", msg.To)
	}
	stored := repo.codes[u.ID+":email"]
	if !bytes.Equal(stored.CodeHash, hashCode(u.ID, ChannelEmail, code)) || bytes.Contains(stored.CodeHash, []byte(code)) {
		t.Error("stored hash doesn't match the emailed code, or contains it in clear")
	}
	if !stored.ExpiresAt.Equal(now.Add(codeTTL)) || stored.Target != u.Email {
		t.Errorf("stored code = %+v; want target %s, expiry in %s", stored, u.Email, codeTTL)
	}

	t.Run("already verified", func(t *testing.T) {
		v := u
		v.EmailVerifiedAt = now
		if err := s.SendEmailCode(context.Background(), v); !errors.Is(err, ErrAlreadyVerified) {
			t.Errorf("err = %v, want ErrAlreadyVerified", err)
		}
	})
	t.Run("mail server down", func(t *testing.T) {
		mailerOf(s).err = errors.New("connection refused")
		defer func() { mailerOf(s).err = nil }()
		if err := s.SendEmailCode(context.Background(), u); err == nil {
			t.Error("SendEmailCode succeeded although the mail wasn't sent")
		}
	})
}

func TestServiceVerifyEmail(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		// prepare runs after a code was sent and returns the code to submit.
		prepare func(s *Service, now *time.Time, u User, code string) string
		wantErr error
	}{
		{name: "right code", prepare: func(_ *Service, _ *time.Time, _ User, code string) string { return code }},
		{name: "wrong code", prepare: func(*Service, *time.Time, User, string) string { return "000000" }, wantErr: ErrInvalidCode},
		{name: "expired", wantErr: ErrInvalidCode, prepare: func(_ *Service, now *time.Time, _ User, code string) string {
			*now = now.Add(codeTTL)
			return code
		}},
		{name: "locked after 5 wrong guesses", wantErr: ErrInvalidCode, prepare: func(s *Service, _ *time.Time, u User, code string) string {
			for range maxCodeAttempts {
				s.VerifyEmail(ctx, u, VerifyCodeRequest{Code: "000000"})
			}
			return code
		}},
		{name: "replaced by a newer code", wantErr: ErrInvalidCode, prepare: func(s *Service, _ *time.Time, u User, code string) string {
			if err := s.SendEmailCode(ctx, u); err != nil {
				panic(err)
			}
			return code // the first code
		}},
		{name: "malformed", prepare: func(*Service, *time.Time, User, string) string { return "12" }, wantErr: ValidationError{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, repo, now, u := registered(t)
			if err := s.SendEmailCode(ctx, u); err != nil {
				t.Fatalf("SendEmailCode: %v", err)
			}
			code := tt.prepare(s, now, u, codeIn(t, mailerOf(s).last(t).Body))

			got, err := s.VerifyEmail(ctx, u, VerifyCodeRequest{Code: code})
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
				return
			}
			if got.EmailVerifiedAt == nil || repo.users[u.Email].EmailVerifiedAt == nil {
				t.Error("email not marked verified")
			}
			if _, ok := repo.codes[u.ID+":email"]; ok {
				t.Error("code not deleted after use")
			}
			if _, err := s.VerifyEmail(ctx, got, VerifyCodeRequest{Code: code}); !errors.Is(err, ErrAlreadyVerified) {
				t.Errorf("second VerifyEmail err = %v, want ErrAlreadyVerified", err)
			}
		})
	}
}

// TestSubscribeVerificationOnRegister wires the service to a real bus (Observer): registering
// publishes UserRegistered, and the subscriber emails the code asynchronously.
func TestSubscribeVerificationOnRegister(t *testing.T) {
	bus := eventbus.New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	s, _, _ := newTestService(bus)
	if err := s.SubscribeVerification(bus); err != nil {
		t.Fatalf("SubscribeVerification: %v", err)
	}

	login, err := s.Register(context.Background(), RegisterRequest{Email: "ion@example.md", Password: "correct horse battery"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bus.Shutdown(ctx); err != nil { // drains the queue: the handler has run after this
		t.Fatalf("Shutdown: %v", err)
	}

	msg := mailerOf(s).last(t)
	if _, err := s.VerifyEmail(context.Background(), login.User, VerifyCodeRequest{Code: codeIn(t, msg.Body)}); err != nil || msg.To != "ion@example.md" {
		t.Errorf("email to %q; VerifyEmail with its code = %v; want ion@example.md, nil", msg.To, err)
	}
}

// TestVerifyEmailHandlers walks register → send → wrong code → right code → send again
// through the real handlers.
func TestVerifyEmailHandlers(t *testing.T) {
	svc, _, _ := newTestService(&recordingPublisher{})
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), true)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /register", h.Register)
	mux.Handle("POST /verify-email/send", h.RequireAuth(http.HandlerFunc(h.SendEmailCode)))
	mux.Handle("POST /verify-email", h.RequireAuth(http.HandlerFunc(h.VerifyEmail)))

	c := sessionCookie(do(t, mux, http.MethodPost, "/register", `{"email":"ana@example.md","password":"correct horse battery"}`, nil))
	if rec := do(t, mux, http.MethodPost, "/verify-email/send", "", c); rec.Code != http.StatusNoContent {
		t.Fatalf("send: status = %d, body %s", rec.Code, rec.Body)
	}
	code := codeIn(t, mailerOf(svc).last(t).Body)

	if rec := do(t, mux, http.MethodPost, "/verify-email", `{"code":"000000"}`, c); rec.Code != http.StatusUnprocessableEntity || errorCode(t, rec) != "invalid_code" {
		t.Errorf("wrong code: status = %d, body %s; want 422 invalid_code", rec.Code, rec.Body)
	}
	if rec := do(t, mux, http.MethodPost, "/verify-email", `{"code":"12"}`, c); rec.Code != http.StatusUnprocessableEntity || errorCode(t, rec) != "validation_failed" {
		t.Errorf("malformed code: status = %d, body %s; want 422 validation_failed", rec.Code, rec.Body)
	}
	rec := do(t, mux, http.MethodPost, "/verify-email", `{"code":"`+code+`"}`, c)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"emailVerified":true`) {
		t.Fatalf("right code: status = %d, body %s; want 200 with emailVerified true", rec.Code, rec.Body)
	}
	if rec := do(t, mux, http.MethodPost, "/verify-email/send", "", c); rec.Code != http.StatusConflict || errorCode(t, rec) != "already_verified" {
		t.Errorf("send after verify: status = %d, body %s; want 409 already_verified", rec.Code, rec.Body)
	}
}
