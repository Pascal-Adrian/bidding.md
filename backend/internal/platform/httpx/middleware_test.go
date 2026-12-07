package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5/middleware"
)

// TestSecurityHeaders checks that the headers are on every response, whatever the handler does.
func TestSecurityHeaders(t *testing.T) {
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "strict-origin-when-cross-origin",
		"Content-Security-Policy": "frame-ancestors 'none'",
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "ok", handler: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hi")) }},
		{name: "error", handler: func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "nope", http.StatusNotFound)
		}},
		{name: "nothing written", handler: func(w http.ResponseWriter, r *http.Request) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			SecurityHeaders(tt.handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			for k, v := range want {
				if got := rec.Header().Get(k); got != v {
					t.Errorf("%s = %q, want %q", k, got, v)
				}
			}
		})
	}
}

// TestExposeRequestID checks that the ID from the context is sent back, and that no
// header is invented when there is no ID.
func TestExposeRequestID(t *testing.T) {
	tests := []struct {
		name string
		id   string // "" = no ID in the context
	}{
		{name: "ID in context", id: "host/abc-000001"},
		{name: "no ID", id: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.id != "" {
				req = req.WithContext(context.WithValue(req.Context(), middleware.RequestIDKey, tt.id))
			}
			rec := httptest.NewRecorder()
			ExposeRequestID(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)

			if got := rec.Header().Get(middleware.RequestIDHeader); got != tt.id {
				t.Errorf("X-Request-Id = %q, want %q", got, tt.id)
			}
		})
	}
}
