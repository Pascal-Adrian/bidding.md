package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type okPinger struct{}

func (okPinger) Ping(context.Context) error { return nil }

// TestRoutes checks that routes are wired to the router; handler behaviour
// (DB up/down/timeout) is tested in internal/platform/httpx/health_test.go.
func TestRoutes(t *testing.T) {
	router := newRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), okPinger{}, false)

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{name: "GET /api/health", method: http.MethodGet, path: "/api/health", wantStatus: http.StatusOK},
		{name: "POST /api/health not allowed", method: http.MethodPost, path: "/api/health", wantStatus: http.StatusMethodNotAllowed},
		{name: "unknown path", method: http.MethodGet, path: "/nope", wantStatus: http.StatusNotFound},
		{name: "health only under /api", method: http.MethodGet, path: "/health", wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

// TestClientIP checks which client IP the router records, and that a client
// can't choose it by sending forwarding headers.
func TestClientIP(t *testing.T) {
	tests := []struct {
		name        string
		behindProxy bool
		headers     map[string]string
		want        string
	}{
		{
			name:    "direct: TCP peer used, headers ignored",
			headers: map[string]string{"X-Forwarded-For": "203.0.113.7", "True-Client-IP": "1.2.3.4"},
			want:    "192.0.2.1",
		},
		{
			name:        "behind proxy: entry added by Caddy used",
			behindProxy: true,
			headers:     map[string]string{"X-Forwarded-For": "203.0.113.7"},
			want:        "203.0.113.7",
		},
		{
			name:        "behind proxy: spoofed left XFF entry ignored",
			behindProxy: true,
			headers:     map[string]string{"X-Forwarded-For": "1.2.3.4, 203.0.113.7"},
			want:        "203.0.113.7",
		},
		{
			name:        "behind proxy: True-Client-IP and X-Real-IP ignored",
			behindProxy: true,
			headers: map[string]string{
				"X-Forwarded-For": "203.0.113.7",
				"True-Client-IP":  "1.2.3.4",
				"X-Real-IP":       "5.6.7.8",
			},
			want: "203.0.113.7",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got, gotRemote string
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			router := newRouter(logger, okPinger{}, tt.behindProxy).(chi.Router)
			router.Get("/ip", func(w http.ResponseWriter, r *http.Request) {
				got = middleware.GetClientIP(r.Context())
				gotRemote = r.RemoteAddr
			})

			req := httptest.NewRequest(http.MethodGet, "/ip", nil)
			req.RemoteAddr = "192.0.2.1:1234"
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			router.ServeHTTP(httptest.NewRecorder(), req)

			if got != tt.want {
				t.Errorf("client IP = %q, want %q", got, tt.want)
			}
			if gotRemote != "192.0.2.1:1234" {
				t.Errorf("RemoteAddr changed to %q", gotRemote)
			}
		})
	}
}
