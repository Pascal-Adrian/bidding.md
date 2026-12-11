package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/sms"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
)

// fakeGranter knows one user.
type fakeGranter struct{ granted []string }

func (f *fakeGranter) GrantAdmin(_ context.Context, email string) error {
	if email != "mod@example.md" {
		return user.ErrNotFound
	}
	f.granted = append(f.granted, email)
	return nil
}

// fakeForwarder: a1 is scheduled, a2 has nothing left to skip, anything else doesn't exist.
type fakeForwarder struct{}

func (fakeForwarder) FastForward(_ context.Context, id string) (auction.StateName, error) {
	switch id {
	case "a1":
		return auction.StateActive, nil
	case "a2":
		return "", auction.ErrInvalidTransition
	}
	return "", auction.ErrNotFound
}

func TestDevHooks(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	outbox := sms.NewOutbox(sms.NewLogSender(discard))
	if err := outbox.Send(context.Background(), "+37369123456", "Your bidding.md code: 123456"); err != nil {
		t.Fatal(err)
	}
	granter := &fakeGranter{}
	deps := testDeps()
	deps.Dev = &devHandler{sms: outbox, users: granter, auctions: fakeForwarder{}, logger: discard}
	router := newRouter(discard, testConfig(nil), deps)

	tests := []struct {
		name, method, path, body string
		wantStatus               int
		wantBody                 string
	}{
		{"latest SMS", http.MethodGet, "/api/dev/sms/latest?phone=%2B37369123456", "", http.StatusOK, `"text":"Your bidding.md code: 123456"`},
		{"latest SMS, + sent raw", http.MethodGet, "/api/dev/sms/latest?phone=+37369123456", "", http.StatusOK, `"to":"+37369123456"`},
		{"no SMS for the number", http.MethodGet, "/api/dev/sms/latest?phone=%2B37369000000", "", http.StatusNotFound, `"not_found"`},
		{"make admin", http.MethodPost, "/api/dev/users/admin", `{"email":"mod@example.md"}`, http.StatusNoContent, ""},
		{"make admin, unknown user", http.MethodPost, "/api/dev/users/admin", `{"email":"x@example.md"}`, http.StatusNotFound, `"not_found"`},
		{"make admin, no email", http.MethodPost, "/api/dev/users/admin", `{}`, http.StatusBadRequest, `"bad_request"`},
		{"fast-forward", http.MethodPost, "/api/dev/auctions/a1/fast-forward", "", http.StatusOK, `{"state":"active"}`},
		{"fast-forward, nothing to skip", http.MethodPost, "/api/dev/auctions/a2/fast-forward", "", http.StatusConflict, `"invalid_state"`},
		{"fast-forward, unknown auction", http.MethodPost, "/api/dev/auctions/zz/fast-forward", "", http.StatusNotFound, `"not_found"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			if tt.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body = %s, want it to contain %s", rec.Body, tt.wantBody)
			}
		})
	}
	if len(granter.granted) != 1 {
		t.Errorf("granted = %v, want one admin", granter.granted)
	}
}
