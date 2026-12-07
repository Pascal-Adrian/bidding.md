package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/config"
)

// testConfig is a development config with the default trusted proxy (loopback) and the
// given CORS origins.
func testConfig(corsOrigins []string) config.Config {
	return config.Config{
		Env:                config.EnvDevelopment,
		TrustedProxies:     []string{"127.0.0.1/8", "::1/128"},
		CORSAllowedOrigins: corsOrigins,
	}
}

type okPinger struct{}

func (okPinger) Ping(context.Context) error { return nil }

// TestRoutes checks that routes are wired to the router; handler behaviour
// (DB up/down/timeout) is tested in internal/platform/httpx/health_test.go.
func TestRoutes(t *testing.T) {
	router := newRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), okPinger{}, testConfig(nil))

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
	const (
		direct = "192.0.2.1:1234" // a client connecting straight to the backend
		proxy  = "127.0.0.1:5678" // a trusted proxy (inside testConfig's TRUSTED_PROXIES)
	)
	tests := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		want       string
	}{
		{
			name:       "direct: TCP peer used, headers ignored",
			remoteAddr: direct,
			headers:    map[string]string{"X-Forwarded-For": "203.0.113.7", "True-Client-IP": "1.2.3.4"},
			want:       "192.0.2.1",
		},
		{
			name:       "via trusted proxy: entry added by the proxy used",
			remoteAddr: proxy,
			headers:    map[string]string{"X-Forwarded-For": "203.0.113.7"},
			want:       "203.0.113.7",
		},
		{
			name:       "via trusted proxy: spoofed left XFF entry ignored",
			remoteAddr: proxy,
			headers:    map[string]string{"X-Forwarded-For": "1.2.3.4, 203.0.113.7"},
			want:       "203.0.113.7",
		},
		{
			name:       "via trusted proxy: True-Client-IP and X-Real-IP ignored",
			remoteAddr: proxy,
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
			router := newRouter(logger, okPinger{}, testConfig(nil)).(chi.Router)
			router.Get("/ip", func(w http.ResponseWriter, r *http.Request) {
				got = middleware.GetClientIP(r.Context())
				gotRemote = r.RemoteAddr
			})

			req := httptest.NewRequest(http.MethodGet, "/ip", nil)
			req.RemoteAddr = tt.remoteAddr
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			router.ServeHTTP(httptest.NewRecorder(), req)

			if got != tt.want {
				t.Errorf("client IP = %q, want %q", got, tt.want)
			}
			if gotRemote != tt.remoteAddr {
				t.Errorf("RemoteAddr changed to %q", gotRemote)
			}
		})
	}
}

// serveLogged sends req through a router whose log lines go to a buffer, and returns the
// response and the decoded log lines. setup can add test routes.
func serveLogged(t *testing.T, corsOrigins []string, setup func(chi.Router), req *http.Request) (*httptest.ResponseRecorder, []map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	router := newRouter(logger, okPinger{}, testConfig(corsOrigins)).(chi.Router)
	if setup != nil {
		setup(router)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var lines []map[string]any
	for line := range bytes.Lines(buf.Bytes()) {
		var l map[string]any
		if err := json.Unmarshal(line, &l); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		lines = append(lines, l)
	}
	return rec, lines
}

// TestMiddlewareStack checks the assembled chain, not each library middleware: a panicking
// handler answers 500 (httplog recovers it), the response carries the request ID and the
// security headers (set by decorators further out than the panic), and the panic is logged
// once, as an error, with the same request ID.
func TestMiddlewareStack(t *testing.T) {
	setup := func(r chi.Router) {
		r.Get("/panic", func(http.ResponseWriter, *http.Request) { panic("boom") })
	}
	rec, lines := serveLogged(t, nil, setup, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	id := rec.Header().Get(middleware.RequestIDHeader)
	if id == "" {
		t.Error("response has no X-Request-Id")
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}

	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want 1: %v", len(lines), lines)
	}
	if lines[0]["level"] != "ERROR" {
		t.Errorf("log level = %v, want ERROR", lines[0]["level"])
	}
	if lines[0]["http.request.id"] != id {
		t.Errorf("logged request ID = %v, want %q", lines[0]["http.request.id"], id)
	}
}

// TestRequestIDFromProxy checks that an X-Request-Id sent by the proxy is kept and echoed,
// so Caddy's logs and ours share one ID.
func TestRequestIDFromProxy(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set(middleware.RequestIDHeader, "caddy-7f3a")
	rec, _ := serveLogged(t, nil, nil, req)

	if got := rec.Header().Get(middleware.RequestIDHeader); got != "caddy-7f3a" {
		t.Errorf("X-Request-Id = %q, want caddy-7f3a", got)
	}
}

// TestCORSMiddleware checks the CORS decorator: only configured origins get CORS headers,
// preflights are answered before routing, and an empty list never means "allow all".
func TestCORSMiddleware(t *testing.T) {
	const allowed = "https://preview.bidding.md"
	tests := []struct {
		name        string
		origins     []string
		method      string
		origin      string
		preflight   bool
		wantStatus  int
		wantAllowed bool // Access-Control-Allow-Origin == origin, with credentials
	}{
		{name: "simple request, allowed origin", origins: []string{allowed}, method: http.MethodGet, origin: allowed, wantStatus: http.StatusOK, wantAllowed: true},
		{name: "preflight, allowed origin", origins: []string{allowed}, method: http.MethodOptions, origin: allowed, preflight: true, wantStatus: http.StatusOK, wantAllowed: true},
		{name: "simple request, other origin", origins: []string{allowed}, method: http.MethodGet, origin: "https://evil.example", wantStatus: http.StatusOK},
		{name: "preflight, other origin", origins: []string{allowed}, method: http.MethodOptions, origin: "https://evil.example", preflight: true, wantStatus: http.StatusOK},
		{name: "no origins configured: off, not *", origins: nil, method: http.MethodGet, origin: "https://evil.example", wantStatus: http.StatusOK},
		{name: "same-origin request (no Origin header)", origins: []string{allowed}, method: http.MethodGet, wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/api/health", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.preflight {
				req.Header.Set("Access-Control-Request-Method", http.MethodPost)
				req.Header.Set("Access-Control-Request-Headers", "Content-Type")
			}
			rec, _ := serveLogged(t, tt.origins, nil, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			gotOrigin := rec.Header().Get("Access-Control-Allow-Origin")
			gotCreds := rec.Header().Get("Access-Control-Allow-Credentials")
			if tt.wantAllowed {
				if gotOrigin != tt.origin || gotCreds != "true" {
					t.Errorf("Allow-Origin = %q, Allow-Credentials = %q; want %q, true", gotOrigin, gotCreds, tt.origin)
				}
				if tt.preflight && rec.Header().Get("Access-Control-Allow-Methods") == "" {
					t.Error("preflight answer has no Access-Control-Allow-Methods")
				}
			} else if gotOrigin != "" {
				t.Errorf("Allow-Origin = %q, want none", gotOrigin)
			}
		})
	}
}
