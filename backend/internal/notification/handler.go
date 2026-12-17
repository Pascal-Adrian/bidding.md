package notification

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// Handler serves /api/notifications. Every route needs RequireAuth; a user only ever sees and
// changes their own notifications.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// notificationResponse is one notification as the web app gets it: the kind and role pick
// the text (from its locale files), the other fields fill it in.
type notificationResponse struct {
	ID           string    `json:"id"`
	Kind         Kind      `json:"kind"`
	Role         Role      `json:"role"`
	AuctionID    string    `json:"auctionId"`
	ListingID    string    `json:"listingId"`
	ListingTitle string    `json:"listingTitle"`
	Amount       int64     `json:"amount,omitzero"` // minor units of currency; absent for the unsold kinds
	Currency     string    `json:"currency,omitzero"`
	CreatedAt    time.Time `json:"createdAt"`
	ReadAt       time.Time `json:"readAt,omitzero"` // absent while unread
}

type pageResponse struct {
	Notifications []notificationResponse `json:"notifications"`
	UnreadCount   int                    `json:"unreadCount"`
	NextBefore    *string                `json:"nextBefore"` // null on the last page
}

// List handles GET /api/notifications?before=<id>&limit=<n>: 200 with a page, newest first.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	q, err := parseListQuery(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	page, err := h.svc.List(r.Context(), id.UserID, q)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toPageResponse(page))
}

// parseListQuery reads before and limit from the query string; Service.List validates them.
func parseListQuery(r *http.Request) (ListQuery, error) {
	q := ListQuery{Before: r.URL.Query().Get("before")}
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return ListQuery{}, ValidationError{"limit": fmt.Sprintf("must be between 1 and %d", MaxPageSize)}
		}
		q.Limit = n
	}
	return q, nil
}

func toPageResponse(p Page) pageResponse {
	resp := pageResponse{Notifications: make([]notificationResponse, len(p.Notifications)), UnreadCount: p.UnreadCount}
	for i, n := range p.Notifications {
		resp.Notifications[i] = notificationResponse{ID: n.ID, Kind: n.Kind, Role: n.Role, AuctionID: n.AuctionID,
			ListingID: n.ListingID, ListingTitle: n.ListingTitle, Amount: n.Amount.Amount,
			Currency: string(n.Amount.Currency), CreatedAt: n.CreatedAt, ReadAt: n.ReadAt}
	}
	if p.NextBefore != "" {
		resp.NextBefore = &p.NextBefore
	}
	return resp
}

// MarkRead handles POST /api/notifications/{notificationID}/read: 204, also when it was read
// already.
func (h *Handler) MarkRead(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	if err := h.svc.MarkRead(r.Context(), id.UserID, chi.URLParam(r, "notificationID")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MarkAllRead handles POST /api/notifications/read-all: 204.
func (h *Handler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	if err := h.svc.MarkAllRead(r.Context(), id.UserID); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// identity returns the caller set by RequireAuth, or answers 401.
func identity(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	}
	return id, ok
}

// writeError is the one place where notification errors become HTTP responses.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "notification_not_found", Message: "notification not found"})
	default:
		h.logger.ErrorContext(r.Context(), "notification handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	}
}
