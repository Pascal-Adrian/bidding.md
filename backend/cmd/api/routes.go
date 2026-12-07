package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// newRouter builds the HTTP handler with global middleware and all routes.
// db is used by /api/health; in production it is the *pgxpool.Pool.
// The client IP is stored in the request context (read it with
// middleware.GetClientIP); r.RemoteAddr is never changed.
//   - behindProxy (production, behind Caddy): the IP is the rightmost
//     X-Forwarded-For entry, the one Caddy added. Entries further left and
//     headers like True-Client-IP / X-Real-IP come from the client and are
//     ignored. The backend must only be reachable through Caddy.
//   - otherwise: the IP is the TCP peer (r.RemoteAddr); headers are ignored.
func newRouter(logger *slog.Logger, db httpx.Pinger, behindProxy bool) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	if behindProxy {
		r.Use(middleware.ClientIPFromXFFTrustedProxies(1)) // one proxy hop: Caddy
	} else {
		r.Use(middleware.ClientIPFromRemoteAddr)
	}
	r.Use(httpx.RequestLogger(logger))
	r.Use(middleware.Recoverer)

	// Every API route lives under /api; the rest of the URL space is for the SPA
	// (served by this binary in production).
	r.Route("/api", func(r chi.Router) {
		r.Get("/health", httpx.Health(db, 2*time.Second))
	})

	return r
}
