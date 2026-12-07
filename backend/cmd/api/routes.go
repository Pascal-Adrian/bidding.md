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
// behindProxy turns on RealIP, which takes the client IP from X-Forwarded-For /
// X-Real-IP. Only enable it when a trusted reverse proxy (Caddy in production)
// sets those headers; otherwise any client could fake its IP.
func newRouter(logger *slog.Logger, db httpx.Pinger, behindProxy bool) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	if behindProxy {
		r.Use(middleware.RealIP)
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
