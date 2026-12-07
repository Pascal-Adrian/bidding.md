package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// Pinger is anything that can check its connection. *pgxpool.Pool satisfies it.
// Depending on this small interface (not on pgx) keeps the handler easy to test.
type Pinger interface {
	Ping(ctx context.Context) error
}

// HealthResponse is the body of GET /health.
type HealthResponse struct {
	Status string `json:"status"` // "ok" or "unavailable"
	DB     string `json:"db"`     // "ok" or "down"
}

// Health returns a handler that reports process and database status.
// It answers 200 when the database responds within timeout, otherwise 503,
// so load balancers and docker healthchecks can act on the status code.
func Health(db Pinger, timeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		if err := db.Ping(ctx); err != nil {
			// The client went away (cancelled probe, closed tab): the ping failed
			// because of that, not because of the database, so don't log or answer.
			if r.Context().Err() != nil {
				return
			}
			slog.WarnContext(r.Context(), "health: database ping failed", "err", err)
			WriteJSON(w, http.StatusServiceUnavailable, HealthResponse{Status: "unavailable", DB: "down"})
			return
		}
		WriteJSON(w, http.StatusOK, HealthResponse{Status: "ok", DB: "ok"})
	}
}
