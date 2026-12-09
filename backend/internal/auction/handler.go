package auction

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Handler serves the deal after bidding (routes.go mounts it):
//
//	GET  /api/auctions/{auctionID}/deal                    the seller or the current buyer
//	POST /api/auctions/{auctionID}/deal/offer              negotiation: offer or counter-offer
//	POST /api/auctions/{auctionID}/deal/accept             negotiation or second-chance offer
//	POST /api/auctions/{auctionID}/deal/decline            negotiation or second-chance offer
//	POST /api/admin/auctions/{auctionID}/back-out          moderator: the buyer backed out
//	POST /api/admin/auctions/{auctionID}/second-chance     moderator: offer to the next bidder
//	POST /api/admin/auctions/{auctionID}/unsold            moderator: close without a sale
//
// The buyer's own back-out goes through checkout (POST /api/orders/{orderID}/back-out), which
// also cancels the order.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// maxOfferMinor is the largest offer accepted: the listing price ceiling (100 million), as for
// bids.
const maxOfferMinor = 100_000_000_00

// offerRequest is the body of POST …/deal/offer. The currency must be the listing's, as for a
// bid, so an amount meant in another currency is an error instead of a mistake.
type offerRequest struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

func (r offerRequest) Validate() error {
	errs := validationError{}
	if r.Amount <= 0 || r.Amount > maxOfferMinor {
		errs["amount"] = "must be a positive amount in minor units, at most 100,000,000.00"
	}
	if !money.Currency(r.Currency).Valid() {
		errs["currency"] = "must be EUR, USD or MDL"
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

type validationError map[string]string

func (validationError) Error() string { return "auction: invalid request" }

// dealResponse is a deal as a party sees it. The hidden reserve is never sent: only whether
// it was met.
type dealResponse struct {
	AuctionID  string         `json:"auctionId"`
	ListingID  string         `json:"listingId"`
	State      StateName      `json:"state"`
	Role       Role           `json:"role"`
	Currency   money.Currency `json:"currency"`
	Price      int64          `json:"price"` // the high bid in a negotiation, else the offered or agreed price
	ReserveMet bool           `json:"reserveMet"`
	Offer      *offerResponse `json:"offer"`               // negotiation: the standing offer, null if none
	DeadlineAt time.Time      `json:"deadlineAt,omitzero"` // negotiation / second-chance offer
}

type offerResponse struct {
	Amount int64 `json:"amount"`
	By     Role  `json:"by"`
}

func toDealResponse(d Deal) dealResponse {
	r := dealResponse{
		AuctionID: d.ID, ListingID: d.ListingID, State: d.State, Role: d.Role, Currency: d.Currency,
		Price: d.Price.Amount, ReserveMet: d.ReserveMet, DeadlineAt: d.DeadlineAt,
	}
	if d.OfferBy != "" {
		by := RoleBuyer
		if d.OfferBy == d.SellerID {
			by = RoleSeller
		}
		r.Offer = &offerResponse{Amount: d.Offer.Amount, By: by}
	}
	return r
}

// adminDealResponse is what a moderator sees after acting on a deal.
type adminDealResponse struct {
	AuctionID  string         `json:"auctionId"`
	State      StateName      `json:"state"`
	SellerID   string         `json:"sellerId"`
	BuyerID    string         `json:"buyerId,omitempty"` // the second-chance bidder after an offer
	Currency   money.Currency `json:"currency"`
	Price      int64          `json:"price,omitempty"`
	DeadlineAt time.Time      `json:"deadlineAt,omitzero"`
}

// Deal handles GET /api/auctions/{auctionID}/deal.
func (h *Handler) Deal(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	d, err := h.svc.Deal(r.Context(), chi.URLParam(r, "auctionID"), id.UserID)
	h.respond(w, r, d, err)
}

// Offer handles POST /api/auctions/{auctionID}/deal/offer.
func (h *Handler) Offer(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	var req offerRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := req.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	d, err := h.svc.MakeOffer(r.Context(), chi.URLParam(r, "auctionID"), id.UserID,
		money.Money{Amount: req.Amount, Currency: money.Currency(req.Currency)})
	h.respond(w, r, d, err)
}

// Accept handles POST /api/auctions/{auctionID}/deal/accept.
func (h *Handler) Accept(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	d, err := h.svc.Accept(r.Context(), chi.URLParam(r, "auctionID"), id.UserID)
	h.respond(w, r, d, err)
}

// Decline handles POST /api/auctions/{auctionID}/deal/decline.
func (h *Handler) Decline(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	d, err := h.svc.Decline(r.Context(), chi.URLParam(r, "auctionID"), id.UserID)
	h.respond(w, r, d, err)
}

// AdminBackOut handles POST /api/admin/auctions/{auctionID}/back-out.
func (h *Handler) AdminBackOut(w http.ResponseWriter, r *http.Request) {
	h.admin(w, r, h.svc.BackOut)
}

// AdminSecondChance handles POST /api/admin/auctions/{auctionID}/second-chance.
func (h *Handler) AdminSecondChance(w http.ResponseWriter, r *http.Request) {
	h.admin(w, r, h.svc.OfferSecondChance)
}

// AdminUnsold handles POST /api/admin/auctions/{auctionID}/unsold.
func (h *Handler) AdminUnsold(w http.ResponseWriter, r *http.Request) {
	h.admin(w, r, h.svc.MarkUnsold)
}

// admin runs a moderator action (the route already requires the admin role) and logs who did it.
func (h *Handler) admin(w http.ResponseWriter, r *http.Request, action func(ctx context.Context, auctionID string) (Deal, error)) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	auctionID := chi.URLParam(r, "auctionID")
	d, err := action(r.Context(), auctionID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.logger.InfoContext(r.Context(), "auction: moderator action", "path", r.URL.Path, "auction", auctionID, "admin", id.UserID)
	httpx.WriteJSON(w, http.StatusOK, adminDealResponse{
		AuctionID: d.ID, State: d.State, SellerID: d.SellerID, BuyerID: d.BuyerID, Currency: d.Currency,
		Price: d.Price.Amount, DeadlineAt: d.DeadlineAt,
	})
}

func (h *Handler) respond(w http.ResponseWriter, r *http.Request, d Deal, err error) {
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toDealResponse(d))
}

// identity returns the caller set by RequireAuth, or answers 401.
func identity(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	}
	return id, ok
}

// writeError is the one place where auction errors become HTTP responses.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr validationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "auction_not_found", Message: "auction not found"})
	case errors.Is(err, ErrNotParty):
		httpx.WriteError(w, http.StatusForbidden, httpx.Error{Code: "not_party", Message: "you are not a party to this deal"})
	case errors.Is(err, ErrInvalid):
		// The offer or acceptance doesn't fit the deal (below the high bid, own offer, …).
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "deal_refused",
			Message: strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")})
	case errors.Is(err, ErrNoNextBidder):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "no_next_bidder", Message: "no other bidder to offer the car to; mark it unsold"})
	case errors.Is(err, ErrInvalidTransition), errors.Is(err, ErrTooEarly):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "invalid_state", Message: "not possible in the auction's current state"})
	default:
		h.logger.ErrorContext(r.Context(), "auction handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	}
}
