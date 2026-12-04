package main

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// newRouter builds the HTTP handler with global middleware and all routes.
func newRouter(logger *slog.Logger) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(httpx.RequestLogger(logger))
	r.Use(middleware.Recoverer)

	r.Get("/health", handleHealth)

	return r
}

type healthResponse struct {
	Status string `json:"status"`
}

// handleHealth reports that the process is up. It does not check the database yet.
func handleHealth(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}
