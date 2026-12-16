package messaging

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
)

// Handler serves deal messaging (routes.go mounts it; every route needs a session):
//
//	GET  /api/threads                                         the caller's threads
//	GET  /api/threads/{threadID}                              the thread with its messages
//	POST /api/threads/{threadID}/messages                     post (parties; moderators as "Moderator")
//	POST /api/threads/{threadID}/messages/{messageID}/report  a party reports a message
//	GET  /api/admin/threads?overdue=true&reported=true        moderators: every thread
//	POST /api/admin/threads/{threadID}/actions                moderators: act on the deal
//
// Reading and posting are allowed to the thread's buyer and seller and to admins; anyone else
// gets 403. New messages are also pushed to the WebSocket topic "thread:<id>".
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

type threadResponse struct {
	ID        string    `json:"id"`
	AuctionID string    `json:"auctionId"`
	ListingID string    `json:"listingId"`
	SellerID  string    `json:"sellerId"`
	BuyerID   string    `json:"buyerId"`
	OpenedAt  time.Time `json:"openedAt"`
	ClosedAt  time.Time `json:"closedAt,omitzero"`
	OverdueAt time.Time `json:"overdueAt,omitzero"`
	Reports   *int      `json:"reports,omitempty"` // moderators only
}

type messageResponse struct {
	ID         string    `json:"id"`
	AuthorID   string    `json:"authorId"`
	AuthorRole Role      `json:"authorRole"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
	Reports    *int      `json:"reports,omitempty"` // moderators only
}

type actionResponse struct {
	ID           string    `json:"id"`
	ModeratorID  string    `json:"moderatorId"`
	Action       Action    `json:"action"`
	TargetUserID string    `json:"targetUserId,omitempty"`
	Note         string    `json:"note,omitempty"`
	Until        time.Time `json:"until,omitzero"`
	TakenAt      time.Time `json:"takenAt"`
}

type threadViewResponse struct {
	threadResponse
	Role     Role              `json:"role"` // the caller's: buyer, seller or moderator
	Messages []messageResponse `json:"messages"`
	Actions  []actionResponse  `json:"actions,omitempty"` // moderators only
}

func toThreadResponse(t Thread, moderator bool) threadResponse {
	r := threadResponse{ID: t.ID, AuctionID: t.AuctionID, ListingID: t.ListingID, SellerID: t.SellerID,
		BuyerID: t.BuyerID, OpenedAt: t.OpenedAt, ClosedAt: t.ClosedAt, OverdueAt: t.OverdueAt}
	if moderator {
		r.Reports = &t.Reports
	}
	return r
}

func toMessageResponse(m Message, moderator bool) messageResponse {
	r := messageResponse{ID: m.ID, AuthorID: m.AuthorID, AuthorRole: m.AuthorRole, Body: m.Body, CreatedAt: m.CreatedAt}
	if moderator {
		r.Reports = &m.Reports
	}
	return r
}

func toActionResponse(a ModeratorAction) actionResponse {
	return actionResponse{ID: a.ID, ModeratorID: a.ModeratorID, Action: a.Action, TargetUserID: a.TargetUserID,
		Note: a.Note, Until: a.Until, TakenAt: a.TakenAt}
}

// Threads handles GET /api/threads.
func (h *Handler) Threads(w http.ResponseWriter, r *http.Request) {
	v, ok := viewer(w, r)
	if !ok {
		return
	}
	threads, err := h.svc.Threads(r.Context(), v.UserID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeThreads(w, threads, false)
}

// AllThreads handles GET /api/admin/threads (RequireRole admin in routes.go).
func (h *Handler) AllThreads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	threads, err := h.svc.AllThreads(r.Context(), AdminFilter{
		OverdueOnly: q.Get("overdue") == "true", ReportedOnly: q.Get("reported") == "true"})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeThreads(w, threads, true)
}

func (h *Handler) writeThreads(w http.ResponseWriter, threads []Thread, moderator bool) {
	out := make([]threadResponse, len(threads))
	for i, t := range threads {
		out[i] = toThreadResponse(t, moderator)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"threads": out})
}

// Thread handles GET /api/threads/{threadID}.
func (h *Handler) Thread(w http.ResponseWriter, r *http.Request) {
	v, ok := viewer(w, r)
	if !ok {
		return
	}
	view, err := h.svc.Thread(r.Context(), chi.URLParam(r, "threadID"), v)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	mod := view.Role == RoleModerator
	resp := threadViewResponse{threadResponse: toThreadResponse(view.Thread, false), Role: view.Role,
		Messages: make([]messageResponse, len(view.Messages))}
	for i, m := range view.Messages {
		resp.Messages[i] = toMessageResponse(m, mod)
	}
	for _, a := range view.Actions {
		resp.Actions = append(resp.Actions, toActionResponse(a))
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

type postRequest struct {
	Body string `json:"body"`
}

// Post handles POST /api/threads/{threadID}/messages.
func (h *Handler) Post(w http.ResponseWriter, r *http.Request) {
	v, ok := viewer(w, r)
	if !ok {
		return
	}
	var req postRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	m, err := h.svc.Post(r.Context(), chi.URLParam(r, "threadID"), v, req.Body)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toMessageResponse(m, false))
}

type reportRequest struct {
	Reason string `json:"reason"`
}

// Report handles POST /api/threads/{threadID}/messages/{messageID}/report. 204 also when the
// caller had already reported the message.
func (h *Handler) Report(w http.ResponseWriter, r *http.Request) {
	v, ok := viewer(w, r)
	if !ok {
		return
	}
	var req reportRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	err := h.svc.Report(r.Context(), chi.URLParam(r, "threadID"), chi.URLParam(r, "messageID"), v, req.Reason)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type actionRequest struct {
	Action Action `json:"action"`
	UserID string `json:"userId"`
	Days   int    `json:"days"`
	Hours  int    `json:"hours"`
	Note   string `json:"note"`
}

// Act handles POST /api/admin/threads/{threadID}/actions (RequireRole admin in routes.go).
func (h *Handler) Act(w http.ResponseWriter, r *http.Request) {
	v, ok := viewer(w, r)
	if !ok {
		return
	}
	var req actionRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	a, err := h.svc.Act(r.Context(), chi.URLParam(r, "threadID"), v.UserID, ActionRequest(req))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toActionResponse(a))
}

// viewer returns the caller set by RequireAuth, or answers 401.
func viewer(w http.ResponseWriter, r *http.Request) (Viewer, bool) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return Viewer{}, false
	}
	return Viewer{UserID: id.UserID, Moderator: id.Role == auth.RoleAdmin}, true
}

// writeError is the one place where messaging errors (and the auction and user errors a
// moderator's action can return) become HTTP responses.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "thread_not_found", Message: "thread or message not found"})
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, httpx.Error{Code: "not_participant", Message: "only the buyer, the seller and moderators can open this thread"})
	case errors.Is(err, ErrClosed):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "thread_closed", Message: "this deal is closed; the thread is read-only"})
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "request_refused",
			Message: strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")})
	case errors.Is(err, user.ErrAdminAccount):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "request_refused", Message: "admins can't be suspended"})
	case errors.Is(err, user.ErrNotFound):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "request_refused", Message: "this account no longer exists"})
	case errors.Is(err, auction.ErrNotParty):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "not_current_buyer", Message: "this thread's buyer is no longer the auction's buyer"})
	case errors.Is(err, auction.ErrNoNextBidder):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "no_next_bidder", Message: "no other bidder to offer the car to; close the deal"})
	case errors.Is(err, auction.ErrInvalid):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "request_refused",
			Message: strings.TrimPrefix(err.Error(), auction.ErrInvalid.Error()+": ")})
	case errors.Is(err, auction.ErrInvalidTransition), errors.Is(err, auction.ErrTooEarly):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "invalid_state", Message: "not possible in the deal's current state"})
	case errors.Is(err, auction.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "auction_not_found", Message: "the thread's auction no longer exists"})
	default:
		h.logger.ErrorContext(r.Context(), "messaging handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	}
}
