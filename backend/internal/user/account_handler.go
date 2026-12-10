package user

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// AccountHandler serves My account (/api/me/*, behind RequireAuth). Routes are registered in
// cmd/api/routes.go. It shares the login handler's error mapping and cookie.
type AccountHandler struct {
	acc   *AccountService
	users *Handler
}

// NewAccountHandler returns the account handler.
func NewAccountHandler(acc *AccountService, users *Handler) *AccountHandler {
	return &AccountHandler{acc: acc, users: users}
}

type notificationPrefsJSON struct {
	Outbid  bool `json:"outbid"`
	Watched bool `json:"watched"`
	Results bool `json:"results"`
	News    bool `json:"news"`
}

// accountResponse is the user as Settings shows it: /auth/me plus profile and switches.
type accountResponse struct {
	userResponse
	AvatarURL     string                `json:"avatarUrl,omitempty"`
	Notifications notificationPrefsJSON `json:"notifications"`
}

func (h *AccountHandler) toAccount(u User) accountResponse {
	p := u.Notify
	return accountResponse{
		userResponse:  toResponse(u),
		AvatarURL:     h.acc.AvatarURL(u.AvatarKey),
		Notifications: notificationPrefsJSON{Outbid: p.Outbid, Watched: p.Watched, Results: p.Results, News: p.News},
	}
}

// Get handles GET /api/me: 200 + the account.
func (h *AccountHandler) Get(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.toAccount(u))
}

// UpdateProfile handles PATCH /api/me/profile: 200 + the account.
func (h *AccountHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	var req ProfileRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	h.respond(w, r)(h.acc.UpdateProfile(r.Context(), u.ID, req))
}

// SetAvatar handles PUT /api/me/avatar (multipart/form-data, field photo): 200 + the account.
func (h *AccountHandler) SetAvatar(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	limit := int64(avatarLimits.MaxBytes)
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20)) // + room for the multipart framing
	data, err := readPart(r, "photo", limit)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) || int64(len(data)) > limit {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, httpx.Error{Code: "too_large", Message: "the photo must be at most 5 MB"})
		return
	}
	if err != nil {
		h.users.writeError(w, r, ValidationError{"photo": "send the image as multipart/form-data in a field named photo"})
		return
	}
	h.respond(w, r)(h.acc.SetAvatar(r.Context(), u.ID, data))
}

// readPart returns the multipart field name, reading at most one byte over limit.
func readPart(r *http.Request, name string, limit int64) ([]byte, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			return nil, err // io.EOF: no such field
		}
		if part.FormName() == name {
			return io.ReadAll(io.LimitReader(part, limit+1))
		}
	}
}

// RemoveAvatar handles DELETE /api/me/avatar: 200 + the account.
func (h *AccountHandler) RemoveAvatar(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	h.respond(w, r)(h.acc.RemoveAvatar(r.Context(), u.ID))
}

// UpdateNotifications handles PUT /api/me/notifications: 200 + the account.
func (h *AccountHandler) UpdateNotifications(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	var req notificationPrefsJSON
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	p := NotificationPrefs{Outbid: req.Outbid, Watched: req.Watched, Results: req.Results, News: req.News}
	h.respond(w, r)(h.acc.UpdateNotificationPrefs(r.Context(), u.ID, p))
}

// respond writes the account, or the error.
func (h *AccountHandler) respond(w http.ResponseWriter, r *http.Request) func(User, error) {
	return func(u User, err error) {
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, h.toAccount(u))
	}
}

// ChangePassword handles POST /api/me/password: 204; every other device is signed out.
func (h *AccountHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	var req ChangePasswordRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := h.acc.ChangePassword(r.Context(), u, sessionToken(r), req); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type sessionResponse struct {
	ID         string    `json:"id"`
	Browser    string    `json:"browser"`
	OS         string    `json:"os"`
	Kind       string    `json:"kind"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	Current    bool      `json:"current"`
}

// Sessions handles GET /api/me/sessions: 200 + the signed-in devices, this one first.
func (h *AccountHandler) Sessions(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	sessions, err := h.acc.Sessions(r.Context(), u.ID, sessionToken(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := make([]sessionResponse, len(sessions))
	for i, s := range sessions {
		out[i] = sessionResponse{
			ID: s.ID, Browser: s.Browser, OS: s.OS, Kind: s.Kind, IP: s.IP,
			CreatedAt: s.CreatedAt.UTC(), LastSeenAt: s.LastSeenAt.UTC(), Current: s.Current,
		}
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Sessions []sessionResponse `json:"sessions"`
	}{out})
}

// SignOut handles DELETE /api/me/sessions/{sessionID}: 204. Signing out this device also
// deletes the cookie.
func (h *AccountHandler) SignOut(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	if err := h.acc.SignOut(r.Context(), u.ID, chi.URLParam(r, "sessionID")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SignOutOthers handles POST /api/me/sessions/sign-out-others: 200 + how many were signed out.
func (h *AccountHandler) SignOutOthers(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	n, err := h.acc.SignOutOthers(r.Context(), u.ID, sessionToken(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		SignedOut int64 `json:"signedOut"`
	}{n})
}

// Delete handles DELETE /api/me with {"password"}: 204 and the cookie is deleted; 409
// account_has_obligations (with the counts) while something is still running.
func (h *AccountHandler) Delete(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := h.acc.DeleteAccount(r.Context(), u, req.Password); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.users.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// Watch handles PUT /api/me/watchlist/{listingID}: 204 (also when already watched).
func (h *AccountHandler) Watch(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	if err := h.acc.Watch(r.Context(), u.ID, chi.URLParam(r, "listingID")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Unwatch handles DELETE /api/me/watchlist/{listingID}: 204 (also when not watched).
func (h *AccountHandler) Unwatch(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(w, r)
	if !ok {
		return
	}
	if err := h.acc.Unwatch(r.Context(), u.ID, chi.URLParam(r, "listingID")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sessionToken is this request's session token (RequireAuth already checked it).
func sessionToken(r *http.Request) string {
	if c, err := r.Cookie(SessionCookie); err == nil {
		return c.Value
	}
	return ""
}

// writeError maps the account errors, then the login handler's.
func (h *AccountHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var oerr *ObligationsError
	switch {
	case errors.Is(err, ErrWrongPassword):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "wrong_password", Message: "the password is wrong"})
	case errors.As(err, &oerr):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{
			Code:    "account_has_obligations",
			Message: "finish or withdraw your listings, bids and deals first",
			Fields: map[string]string{
				"listings": strconv.Itoa(oerr.Listings), "leadingBids": strconv.Itoa(oerr.LeadingBids), "deals": strconv.Itoa(oerr.Deals),
			},
		})
	case errors.Is(err, ErrNotWatchable):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "not_found", Message: "no auction to watch"})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "not_found", Message: "not found"})
	default:
		h.users.writeError(w, r, err)
	}
}
