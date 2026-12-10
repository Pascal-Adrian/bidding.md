package user

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// SessionCookie is the name of the cookie that holds the session token.
const SessionCookie = "session"

// Handler serves the /api/auth endpoints. Routes are registered in cmd/api/routes.go.
type Handler struct {
	svc          *Service
	logger       *slog.Logger
	secureCookie bool // Secure flag on the session cookie; see NewHandler
}

// NewHandler returns the auth handler. secureCookie sets the Secure flag on the session
// cookie: true in production (HTTPS through Caddy). In development it is false, because
// browsers drop Secure cookies on plain http:// from any host except localhost, e.g. a phone
// opening the Vite dev server at http://192.168.x.x:5173.
func NewHandler(svc *Service, logger *slog.Logger, secureCookie bool) *Handler {
	return &Handler{svc: svc, logger: logger, secureCookie: secureCookie}
}

// userResponse is the public view of a User (never the password hash).
type userResponse struct {
	ID            string    `json:"id"`
	Email         string    `json:"email"`
	Role          Role      `json:"role"`
	Phone         string    `json:"phone,omitempty"` // E.164, only once verified
	EmailVerified bool      `json:"emailVerified"`
	PhoneVerified bool      `json:"phoneVerified"`
	CreatedAt     time.Time `json:"createdAt"`
	DisplayName   string    `json:"displayName"` // "" until set in Settings
	City          string    `json:"city"`
}

func toResponse(u User) userResponse {
	return userResponse{
		ID: u.ID, Email: u.Email, Role: u.Role, Phone: u.Phone,
		EmailVerified: u.EmailVerifiedAt != nil, PhoneVerified: u.PhoneVerifiedAt != nil,
		CreatedAt: u.CreatedAt.UTC(), DisplayName: u.DisplayName, City: u.City,
	}
}

// Register handles POST /api/auth/register: 201 + user + session cookie.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	req.Device = deviceOf(r)
	login, err := h.svc.Register(r.Context(), req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.setSessionCookie(w, login)
	httpx.WriteJSON(w, http.StatusCreated, toResponse(login.User))
}

// Login handles POST /api/auth/login: 200 + user + session cookie.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	req.Device = deviceOf(r)
	login, err := h.svc.Login(r.Context(), req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.setSessionCookie(w, login)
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
	h.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// Me handles GET /api/auth/me (behind RequireAuth): the logged-in user.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toResponse(u))
}

// SendEmailCode handles POST /api/auth/verify-email/send (behind RequireAuth): emails a new
// code; 204.
func (h *Handler) SendEmailCode(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	if err := h.svc.SendEmailCode(r.Context(), u); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// VerifyEmail handles POST /api/auth/verify-email (behind RequireAuth): 200 + the user, now
// with emailVerified = true.
func (h *Handler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	var req VerifyCodeRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	u, err := h.svc.VerifyEmail(r.Context(), u, req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toResponse(u))
}

// SendPhoneCode handles POST /api/auth/verify-phone/send (behind RequireAuth): texts a code
// to the number in the body; 204.
func (h *Handler) SendPhoneCode(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	var req PhoneRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := h.svc.SendPhoneCode(r.Context(), u, req); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// VerifyPhone handles POST /api/auth/verify-phone (behind RequireAuth): 200 + the user, now
// with phone set and phoneVerified = true.
func (h *Handler) VerifyPhone(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	var req VerifyCodeRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	u, err := h.svc.VerifyPhone(r.Context(), u, req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toResponse(u))
}

// KeyLimiter caps requests per key inside a handler; *httprate.RateLimiter (from
// httpx.NewKeyLimiter) implements it. Password reset has no session to limit by, so it limits
// by the email in the body, which is only known after decoding.
type KeyLimiter interface {
	// RespondOnLimit counts a request for key; over the limit it writes the 429 and returns true.
	RespondOnLimit(w http.ResponseWriter, r *http.Request, key string) bool
}

// RequestPasswordReset returns the handler for POST /api/auth/password-reset/send: emails a
// reset code if the email has an account; 204 either way. perEmail caps requests per email,
// counted for unknown emails too, so a 429 doesn't tell which emails exist either.
func (h *Handler) RequestPasswordReset(perEmail KeyLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req PasswordResetCodeRequest
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
			return
		}
		if perEmail.RespondOnLimit(w, r, normalizeEmail(req.Email)) {
			return
		}
		if err := h.svc.RequestPasswordReset(r.Context(), req); err != nil {
			h.writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ResetPassword returns the handler for POST /api/auth/password-reset: checks the emailed
// code, sets the new password and ends every session of the account; 204. It also drops this
// browser's cookie, whose session (if any) no longer exists: the user logs in again.
// perEmail caps the guesses per email (each code also dies after 5).
func (h *Handler) ResetPassword(perEmail KeyLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req ResetPasswordRequest
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
			return
		}
		if perEmail.RespondOnLimit(w, r, normalizeEmail(req.Email)) {
			return
		}
		if err := h.svc.ResetPassword(r.Context(), req); err != nil {
			h.writeError(w, r, err)
			return
		}
		h.clearSessionCookie(w)
		w.WriteHeader(http.StatusNoContent)
	}
}

// deviceOf is the browser behind a login: its User-Agent and the client IP that chi's
// ClientIPFromXFF middleware found (empty when the route runs without it, as in tests).
func deviceOf(r *http.Request) Device {
	return Device{UserAgent: r.UserAgent(), IP: middleware.GetClientIP(r.Context())}
}

// currentUser returns the User that RequireAuth stored. If there is none (the route was
// registered without RequireAuth) it answers 401 and returns ok = false.
func currentUser(w http.ResponseWriter, r *http.Request) (User, bool) {
	u, ok := r.Context().Value(userCtxKey{}).(User)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	}
	return u, ok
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
		ctx := auth.NewContext(r.Context(), identityOf(u))
		ctx = context.WithValue(ctx, userCtxKey{}, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// OptionalAuth is RequireAuth for public routes that serve more to a logged-in caller (GET
// /ws: private topics). With a valid session it puts the caller's auth.Identity in the request
// context, and an auth.RecheckFunc that checks the same session again later (a WebSocket
// outlives the request: the user may log out or be suspended meanwhile). Without a valid
// session the request goes on anonymous.
func (h *Handler) OptionalAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(SessionCookie)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		u, err := h.svc.Authenticate(r.Context(), c.Value)
		if err != nil {
			if !errors.Is(err, ErrUnauthenticated) {
				h.logger.ErrorContext(r.Context(), "optional auth", "err", err)
			}
			next.ServeHTTP(w, r)
			return
		}
		ctx := auth.NewContext(r.Context(), identityOf(u))
		next.ServeHTTP(w, r.WithContext(auth.WithRecheck(ctx, h.recheck(c.Value, identityOf(u)))))
	})
}

// recheckTimeout bounds one session check of a long-lived connection.
const recheckTimeout = 3 * time.Second

// recheck returns the auth.RecheckFunc for the session behind token. A database error keeps
// the last identity (logged): a hiccup must not drop every open WebSocket.
func (h *Handler) recheck(token string, last auth.Identity) auth.RecheckFunc {
	return func(ctx context.Context) (auth.Identity, bool) {
		ctx, cancel := context.WithTimeout(ctx, recheckTimeout)
		defer cancel()
		u, err := h.svc.Authenticate(ctx, token)
		switch {
		case errors.Is(err, ErrUnauthenticated):
			return auth.Identity{}, false
		case err != nil:
			h.logger.ErrorContext(ctx, "recheck session", "err", err)
			return last, true
		}
		return identityOf(u), true
	}
}

// identityOf is what other modules learn about the caller.
func identityOf(u User) auth.Identity {
	return auth.Identity{
		UserID:   u.ID,
		Role:     string(u.Role),
		Verified: u.EmailVerifiedAt != nil && u.PhoneVerifiedAt != nil,
	}
}

// writeError is the one place where this module's errors become HTTP responses.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	var serr *SuspendedError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
	case errors.Is(err, ErrEmailTaken):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "email_taken", Message: "an account with this email already exists"})
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, httpx.Error{Code: "invalid_credentials", Message: "wrong email or password"})
	case errors.Is(err, ErrPhoneTaken):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "phone_taken", Message: "this phone number is already verified on another account"})
	case errors.Is(err, ErrInvalidCode):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "invalid_code", Message: "the code is wrong or has expired; request a new one"})
	case errors.Is(err, ErrAlreadyVerified):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "already_verified", Message: "already verified"})
	case errors.As(err, &serr):
		httpx.WriteError(w, http.StatusForbidden, httpx.Error{Code: "account_suspended",
			Message: "your account is suspended until " + serr.Until.UTC().Format(time.RFC3339)})
	case errors.Is(err, ErrUnauthenticated):
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	default:
		h.logger.ErrorContext(r.Context(), "user handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	}
}

// setSessionCookie stores the token in a cookie JavaScript can't read (HttpOnly), sent only
// over HTTPS in production (Secure, see NewHandler), and not sent on cross-site POSTs
// (SameSite=Lax), which blocks CSRF from other sites.
func (h *Handler) setSessionCookie(w http.ResponseWriter, l Login) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    l.Token,
		Path:     "/",
		Expires:  l.ExpiresAt,
		MaxAge:   int(time.Until(l.ExpiresAt).Seconds()),
		HttpOnly: true,
		Secure:   h.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

// clearSessionCookie tells the browser to delete the cookie (MaxAge < 0).
func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: h.secureCookie, SameSite: http.SameSiteLaxMode,
	})
}
