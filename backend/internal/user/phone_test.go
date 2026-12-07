package user

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

func TestNormalizePhone(t *testing.T) {
	tests := []struct {
		in   string
		want string // "" = rejected
	}{
		{"+37369123456", "+37369123456"},
		{"+373 69 123 456", "+37369123456"},
		{"+373 (69) 12-34-56", "+37369123456"},
		{"0037378123456", "+37378123456"},
		{"37379123456", "+37379123456"},
		{"069123456", "+37369123456"},
		{"069.123.456", "+37369123456"},
		{"69123456", "+37369123456"},
		{"+37322123456", ""},  // Chișinău landline: no SMS
		{"022123456", ""},     // landline, national form
		{"+40721123456", ""},  // Romania
		{"+3736912345", ""},   // one digit short
		{"+373691234567", ""}, // one digit long
		{"0691234567", ""},    // national form, one digit long
		{"+373 69 12345a", ""},
		{"69+123456", ""}, // + only at the start
		{"", ""},
	}
	for _, tt := range tests {
		got, ok := normalizePhone(tt.in)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("normalizePhone(%q) = %q, %v; want %q", tt.in, got, ok, tt.want)
		}
	}
}

func TestServicePhoneVerification(t *testing.T) {
	ctx := context.Background()
	const phone = "+37369123456"

	t.Run("send and verify", func(t *testing.T) {
		s, repo, _, u := registered(t)
		if err := s.SendPhoneCode(ctx, u, PhoneRequest{Phone: "069 123 456"}); err != nil {
			t.Fatalf("SendPhoneCode: %v", err)
		}
		code := codeIn(t, smsTo(s, phone))
		if repo.users[u.Email].Phone != "" {
			t.Error("phone stored before the code was verified")
		}
		if _, err := s.VerifyPhone(ctx, u, VerifyCodeRequest{Code: "000000"}); !errors.Is(err, ErrInvalidCode) {
			t.Errorf("wrong code: err = %v, want ErrInvalidCode", err)
		}
		got, err := s.VerifyPhone(ctx, u, VerifyCodeRequest{Code: code})
		if err != nil || got.Phone != phone || got.PhoneVerifiedAt == nil {
			t.Fatalf("VerifyPhone = %+v, %v; want phone %s verified", got, err, phone)
		}
		if stored := repo.users[u.Email]; stored.Phone != phone || stored.PhoneVerifiedAt == nil {
			t.Errorf("stored user = %+v; want phone %s verified", stored, phone)
		}
		if err := s.SendPhoneCode(ctx, got, PhoneRequest{Phone: phone}); !errors.Is(err, ErrAlreadyVerified) {
			t.Errorf("send after verify: err = %v, want ErrAlreadyVerified", err)
		}
	})

	t.Run("email code can't verify the phone", func(t *testing.T) {
		s, _, _, u := registered(t)
		if err := s.SendEmailCode(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := s.SendPhoneCode(ctx, u, PhoneRequest{Phone: phone}); err != nil {
			t.Fatal(err)
		}
		emailCode := codeIn(t, mailerOf(s).last(t).Body)
		if emailCode == codeIn(t, smsTo(s, phone)) {
			t.Skip("the two random codes happen to be equal")
		}
		if _, err := s.VerifyPhone(ctx, u, VerifyCodeRequest{Code: emailCode}); !errors.Is(err, ErrInvalidCode) {
			t.Errorf("err = %v, want ErrInvalidCode", err)
		}
	})

	t.Run("number verified by another user", func(t *testing.T) {
		s, repo, _, u := registered(t)
		other := repo.users[u.Email]
		other.ID, other.Email, other.Phone = "user-other", "ion@example.md", phone
		repo.users[other.Email] = other

		if err := s.SendPhoneCode(ctx, u, PhoneRequest{Phone: phone}); !errors.Is(err, ErrPhoneTaken) {
			t.Errorf("err = %v, want ErrPhoneTaken", err)
		}
		if smsTo(s, phone) != "" {
			t.Error("SMS sent to a number that can't be confirmed")
		}
	})

	t.Run("number taken between send and verify", func(t *testing.T) {
		s, repo, _, u := registered(t)
		if err := s.SendPhoneCode(ctx, u, PhoneRequest{Phone: phone}); err != nil {
			t.Fatal(err)
		}
		repo.users["ion@example.md"] = User{ID: "user-other", Email: "ion@example.md", Phone: phone}
		if _, err := s.VerifyPhone(ctx, u, VerifyCodeRequest{Code: codeIn(t, smsTo(s, phone))}); !errors.Is(err, ErrPhoneTaken) {
			t.Errorf("err = %v, want ErrPhoneTaken", err)
		}
	})

	t.Run("invalid number", func(t *testing.T) {
		s, _, _, u := registered(t)
		var verr ValidationError
		if err := s.SendPhoneCode(ctx, u, PhoneRequest{Phone: "+40721123456"}); !errors.As(err, &verr) || verr["phone"] == "" {
			t.Errorf("err = %v, want ValidationError on phone", err)
		}
	})
}

// TestVerifyPhoneHandlers walks send → verify → me through the real handlers.
func TestVerifyPhoneHandlers(t *testing.T) {
	svc, _, _ := newTestService(&recordingPublisher{})
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), true)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /register", h.Register)
	mux.Handle("POST /verify-phone/send", h.RequireAuth(http.HandlerFunc(h.SendPhoneCode)))
	mux.Handle("POST /verify-phone", h.RequireAuth(http.HandlerFunc(h.VerifyPhone)))

	c := sessionCookie(do(t, mux, http.MethodPost, "/register", `{"email":"ana@example.md","password":"correct horse battery"}`, nil))
	if rec := do(t, mux, http.MethodPost, "/verify-phone/send", `{"phone":"022123456"}`, c); rec.Code != http.StatusUnprocessableEntity || errorCode(t, rec) != "validation_failed" {
		t.Errorf("landline: status = %d, body %s; want 422 validation_failed", rec.Code, rec.Body)
	}
	if rec := do(t, mux, http.MethodPost, "/verify-phone/send", `{"phone":"+373 79 123 456"}`, c); rec.Code != http.StatusNoContent {
		t.Fatalf("send: status = %d, body %s", rec.Code, rec.Body)
	}
	code := codeIn(t, smsTo(svc, "+37379123456"))

	rec := do(t, mux, http.MethodPost, "/verify-phone", `{"code":"`+code+`"}`, c)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"phone":"+37379123456"`) || !strings.Contains(rec.Body.String(), `"phoneVerified":true`) {
		t.Fatalf("verify: status = %d, body %s; want 200 with the phone, phoneVerified true", rec.Code, rec.Body)
	}
	if rec := do(t, mux, http.MethodPost, "/verify-phone", `{"code":"`+code+`"}`, c); rec.Code != http.StatusConflict || errorCode(t, rec) != "already_verified" {
		t.Errorf("verify again: status = %d, body %s; want 409 already_verified", rec.Code, rec.Body)
	}
}
