// Package auth carries the logged-in user's identity through a request. The user module's
// RequireAuth middleware puts it in the context; any module's handler reads it with
// FromContext, so modules never import the user module to know who is calling.
package auth

import (
	"context"
	"net/http"
	"slices"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// Role values match the users.role column.
const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// Identity is who is making the request.
type Identity struct {
	UserID string
	Role   string
	// Verified is true once both the email and the phone are verified, which selling and
	// bidding require.
	Verified bool
}

// ctxKey is unexported, so no other package can read or overwrite the value by accident.
type ctxKey struct{}

// NewContext returns a copy of ctx that carries id.
func NewContext(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// FromContext returns the identity stored by RequireAuth; ok is false on public routes.
func FromContext(ctx context.Context) (id Identity, ok bool) {
	id, ok = ctx.Value(ctxKey{}).(Identity)
	return id, ok
}

// recheckKey holds a RecheckFunc; unexported like ctxKey.
type recheckKey struct{}

// RecheckFunc reads the caller's identity again. ok is false once the session behind the
// request has ended (logout, suspension, expiry).
type RecheckFunc func(ctx context.Context) (id Identity, ok bool)

// WithRecheck returns a copy of ctx that carries fn. A connection that outlives its request
// (GET /ws) keeps the request's values, so the identity in it can be stale; fn tells what it
// is now.
func WithRecheck(ctx context.Context, fn RecheckFunc) context.Context {
	return context.WithValue(ctx, recheckKey{}, fn)
}

// Recheck returns the caller's identity as it is now: the answer of the RecheckFunc stored by
// WithRecheck, or FromContext when there is none (an ordinary request, or an anonymous one).
func Recheck(ctx context.Context) (Identity, bool) {
	if fn, ok := ctx.Value(recheckKey{}).(RecheckFunc); ok {
		return fn(ctx)
	}
	return FromContext(ctx)
}

// RequireRole lets a request through only if its identity has one of roles: 401 without an
// identity, 403 with the wrong role. Use it after the user module's RequireAuth.
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, ok := FromContext(r.Context())
			switch {
			case !ok:
				httpx.WriteError(w, http.StatusUnauthorized, ErrUnauthorized)
			case !slices.Contains(roles, id.Role):
				httpx.WriteError(w, http.StatusForbidden, httpx.Error{Code: "forbidden", Message: "you are not allowed to do this"})
			default:
				next.ServeHTTP(w, r)
			}
		})
	}
}

// ErrUnauthorized is the response body for a request without a valid session.
var ErrUnauthorized = httpx.Error{Code: "unauthenticated", Message: "log in to continue"}
