package httpx

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httplog/v3"
)

// SecurityHeaders sets response headers that tell the browser to be strict with our pages:
//   - X-Content-Type-Options: nosniff — trust Content-Type, never guess (stops a JSON or
//     uploaded file from being run as a script).
//   - Referrer-Policy: strict-origin-when-cross-origin — other sites see only our origin,
//     never the full URL (which can hold IDs or tokens).
//   - Content-Security-Policy: frame-ancestors 'none' — no site may put us in an iframe
//     (clickjacking a "Place bid" button).
//
// The headers are set before next runs, so they are on every response, including errors.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// ExposeRequestID makes the ID that chi's middleware.RequestID put in the context visible:
// it is sent back in the X-Request-Id response header (so a user or the SPA can quote it in a
// bug report) and added to the httplog request log line as "http.request.id" (the ECS name).
//
// It must run inside both middleware.RequestID (which creates the ID) and
// httplog.RequestLogger (whose context SetAttrs writes to). The header is set before next
// runs, so it is also on the 500 that httplog writes after a panic.
func ExposeRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := middleware.GetReqID(r.Context()); id != "" {
			w.Header().Set(middleware.RequestIDHeader, id)
			httplog.SetAttrs(r.Context(), slog.String("http.request.id", id))
		}
		next.ServeHTTP(w, r)
	})
}
