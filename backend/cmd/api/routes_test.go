package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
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

// TestRealIP checks that X-Forwarded-For is trusted only behind a proxy.
func TestRealIP(t *testing.T) {
	tests := []struct {
		name        string
		behindProxy bool
		want        string
	}{
		{name: "direct: header ignored", behindProxy: false, want: "192.0.2.1:1234"},
		{name: "behind proxy: header used", behindProxy: true, want: "203.0.113.7"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got string
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			router := newRouter(logger, okPinger{}, tt.behindProxy).(chi.Router)
			router.Get("/ip", func(w http.ResponseWriter, r *http.Request) { got = r.RemoteAddr })

			req := httptest.NewRequest(http.MethodGet, "/ip", nil)
			req.RemoteAddr = "192.0.2.1:1234"
			req.Header.Set("X-Forwarded-For", "203.0.113.7")
			router.ServeHTTP(httptest.NewRecorder(), req)

			if got != tt.want {
				t.Errorf("RemoteAddr = %q, want %q", got, tt.want)
			}
		})
	}
}
