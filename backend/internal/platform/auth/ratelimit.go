package auth

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/httprate"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// LimitByUser allows at most n requests per window from one logged-in user, then answers 429
// (Retry-After + our JSON body), like httpx.LimitByClientIP but keyed on the user ID. It must
// run after RequireAuth; without an identity in the context it answers 500, because that is a
// wiring mistake. It lives here, not in httpx, because httpx can't import auth (auth imports
// httpx, and Go forbids import cycles).
func LimitByUser(n int, window time.Duration) func(http.Handler) http.Handler {
	return httprate.LimitBy(n, window, userKey,
		httprate.WithLimitHandler(httpx.TooManyRequests),
		httprate.WithErrorHandler(func(w http.ResponseWriter, _ *http.Request, _ error) {
			httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
		}))
}

var errNoIdentity = errors.New("auth: LimitByUser used without RequireAuth")

func userKey(r *http.Request) (string, error) {
	id, ok := FromContext(r.Context())
	if !ok {
		return "", errNoIdentity
	}
	return id.UserID, nil
}
