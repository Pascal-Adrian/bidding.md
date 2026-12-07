package httpx

import (
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"
)

// LimitByClientIP allows at most n requests per window from one client IP, then answers 429
// with a Retry-After header (set by httprate) and our JSON error body. The counter is in
// memory, per call: each route that uses its own LimitByClientIP has its own budget.
//
// The key is the IP that chi's ClientIPFromXFF stored in the context (never httprate's
// deprecated, spoofable *RealIP helpers). httprate.CanonicalizeIP groups an IPv6 address by its
// /64, because one client usually owns a whole /64. If no client IP was stored (a malformed
// X-Forwarded-For from the proxy), the TCP peer is used so the request is still limited.
func LimitByClientIP(n int, window time.Duration) func(http.Handler) http.Handler {
	return httprate.LimitBy(n, window, clientIPKey, httprate.WithLimitHandler(TooManyRequests))
}

func clientIPKey(r *http.Request) (string, error) {
	ip := middleware.GetClientIP(r.Context())
	if ip == "" {
		ip, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	return httprate.CanonicalizeIP(ip), nil
}

// TooManyRequests is the 429 answer of every rate limiter (httprate sets Retry-After before
// calling it).
func TooManyRequests(w http.ResponseWriter, _ *http.Request) {
	WriteError(w, http.StatusTooManyRequests, Error{Code: "rate_limited", Message: "too many requests, try again later"})
}

// NewKeyLimiter returns a limiter for a key that is only known inside the handler, after the
// body is decoded, such as the email of a password reset (no session to key on). The handler
// calls RespondOnLimit(w, r, key): past n requests per window for that key it answers 429 with
// Retry-After and our JSON error body, like LimitByClientIP. Same in-memory counter.
func NewKeyLimiter(n int, window time.Duration) *httprate.RateLimiter {
	return httprate.NewRateLimiter(n, window, httprate.WithLimitHandler(TooManyRequests))
}
