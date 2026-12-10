package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
)

// The development hooks: what a person does by hand in development (read the SMS code in the
// log, make themselves an admin with SQL, wait a day for an auction), as endpoints for the
// end-to-end tests (web/apps/auto/e2e/stack) and demos. Registered only outside production,
// like devPayments.

// smsOutbox is the part of *sms.Outbox the hooks read.
type smsOutbox interface {
	Last(to string) (string, bool)
}

// adminGranter is the part of *user.Service the hooks use.
type adminGranter interface {
	GrantAdmin(ctx context.Context, email string) error
}

// fastForwarder is the part of *auction.Service the hooks use.
type fastForwarder interface {
	FastForward(ctx context.Context, auctionID string) (auction.StateName, error)
}

type devHandler struct {
	sms      smsOutbox
	users    adminGranter
	auctions fastForwarder
	logger   *slog.Logger
}

// devRoutes registers the hooks under /api/dev, next to devPayments' route.
func devRoutes(r chi.Router, h *devHandler) {
	r.Group(func(r chi.Router) {
		r.Use(middleware.Timeout(apiTimeout))
		r.Get("/dev/sms/latest", h.LatestSMS)
		r.With(middleware.AllowContentType("application/json")).Post("/dev/users/admin", h.MakeAdmin)
		r.Post("/dev/auctions/{auctionID}/fast-forward", h.FastForward)
	})
}

type smsResponse struct {
	To   string `json:"to"`
	Text string `json:"text"`
}

// LatestSMS serves GET /api/dev/sms/latest?phone=+37369123456: 200 + the last text sent to
// the number, 404 when there is none. The number is the E.164 form the API stores (a "+" in a
// query must be sent as %2B; a raw "+" arrives as a space, which is read back as "+").
func (h *devHandler) LatestSMS(w http.ResponseWriter, r *http.Request) {
	phone := strings.TrimSpace(r.URL.Query().Get("phone"))
	if phone != "" && !strings.HasPrefix(phone, "+") {
		phone = "+" + phone
	}
	text, ok := h.sms.Last(phone)
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "not_found", Message: "no SMS was sent to this number"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, smsResponse{To: phone, Text: text})
}

type makeAdminRequest struct {
	Email string `json:"email"`
}

// MakeAdmin serves POST /api/dev/users/admin {"email": "…"}: 204, or 404 for no such user.
func (h *devHandler) MakeAdmin(w http.ResponseWriter, r *http.Request) {
	var req makeAdminRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Email) == "" {
		httpx.WriteError(w, http.StatusBadRequest, httpx.Error{Code: "bad_request", Message: `body must be {"email": "…"}`})
		return
	}
	err := h.users.GrantAdmin(r.Context(), req.Email)
	if errors.Is(err, user.ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "not_found", Message: "no user with this email"})
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "dev: make admin", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type fastForwardResponse struct {
	State auction.StateName `json:"state"`
}

// FastForward serves POST /api/dev/auctions/{auctionID}/fast-forward: a scheduled auction
// starts now, a running one ends now. 200 + the new state; 404 for no such auction, 409 for an
// auction with no deadline to skip.
func (h *devHandler) FastForward(w http.ResponseWriter, r *http.Request) {
	state, err := h.auctions.FastForward(r.Context(), chi.URLParam(r, "auctionID"))
	switch {
	case errors.Is(err, auction.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "not_found", Message: "no such auction"})
	case errors.Is(err, auction.ErrInvalidTransition):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "invalid_state", Message: "the auction is neither scheduled nor running"})
	case err != nil:
		h.logger.ErrorContext(r.Context(), "dev: fast-forward", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	default:
		httpx.WriteJSON(w, http.StatusOK, fastForwardResponse{State: state})
	}
}
