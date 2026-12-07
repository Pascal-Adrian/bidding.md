package user

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// SessionCookie is the name of the cookie that holds the session token.
const SessionCookie = "session"

// Handler serves the /api/auth endpoints. Routes are registered in cmd/api/routes.go.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// userResponse is the public view of a User (never the password hash).
type userResponse struct {
	ID            string    `json:"id"`
	Email         string    `json:"email"`
	Role          Role      `json:"role"`
	EmailVerified bool      `json:"emailVerified"`
	PhoneVerified bool      `json:"phoneVerified"`
	CreatedAt     time.Time `json:"createdAt"`
}

func toResponse(u User) userResponse {
	return userResponse{
		ID: u.ID, Email: u.Email, Role: u.Role,
		EmailVerified: u.EmailVerifiedAt != nil, PhoneVerified: u.PhoneVerifiedAt != nil,
		CreatedAt: u.CreatedAt.UTC(),
	}
}

// Register handles POST /api/auth/register: 201 + user + session cookie.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	login, err := h.svc.Register(r.Context(), req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	setSessionCookie(w, login)
	httpx.WriteJSON(w, http.StatusCreated, toResponse(login.User))
}

// Login handles POST /api/auth/login: 200 + user + session cookie.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	login, err := h.svc.Login(r.Context(), req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	setSessionCookie(w, login)
	httpx.WriteJSON(w, http.StatusOK, toResponse(login.User))
}

// Logout handles POST /api/auth/logout: deletes the session (if any) and the cookie; 204.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookie); err == nil {
		if err := h.svc.Logout(r.Context(), c.Value); err != nil {
			h.writeError(w, r, err)
			return
		}
	}
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// Me handles GET /api/auth/me (behind RequireAuth): the logged-in user.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	u, ok := r.Context().Value(userCtxKey{}).(User)
	if !ok { // only if the route was registered without RequireAuth
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toResponse(u))
}

// userCtxKey stores the full User for this module's own handlers (Me); other modules only
// get the auth.Identity.
type userCtxKey struct{}

// RequireAuth lets a request through only with a valid session cookie, and puts the caller's
// auth.Identity (and, for this module, the User) in the request context. Otherwise 401.
func (h *Handler) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string
		if c, err := r.Cookie(SessionCookie); err == nil {
			token = c.Value
		}
		u, err := h.svc.Authenticate(r.Context(), token)
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		ctx := auth.NewContext(r.Context(), auth.Identity{UserID: u.ID, Role: string(u.Role)})
		ctx = context.WithValue(ctx, userCtxKey{}, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// writeError is the one place where this module's errors become HTTP responses.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
	case errors.Is(err, ErrEmailTaken):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "email_taken", Message: "an account with this email already exists"})
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, httpx.Error{Code: "invalid_credentials", Message: "wrong email or password"})
	case errors.Is(err, ErrUnauthenticated):
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	default:
		h.logger.ErrorContext(r.Context(), "user handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	}
}

// setSessionCookie stores the token in a cookie JavaScript can't read (HttpOnly), sent only
// over HTTPS (Secure; browsers also allow it on http://localhost), and not sent on cross-site
// POSTs (SameSite=Lax), which blocks CSRF from other sites.
func setSessionCookie(w http.ResponseWriter, l Login) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    l.Token,
		Path:     "/",
		Expires:  l.ExpiresAt,
		MaxAge:   int(time.Until(l.ExpiresAt).Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

// clearSessionCookie tells the browser to delete the cookie (MaxAge < 0).
func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
}
