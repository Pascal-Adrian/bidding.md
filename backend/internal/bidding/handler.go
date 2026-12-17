package bidding

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Handler serves /api/auctions/{auctionID}/bids and …/buy-now. It is the Command pattern's
// Client: it turns a request into a PlaceBid, RetractBid or BuyNow and hands it to the invoker (Service.Execute).
// Placing and retracting need RequireAuth and are rate-limited per user; the history is public
// (OptionalAuth) and marks the caller's own bids when there is a caller (routes.go).
type Handler struct {
	svc       *Service
	purchases Purchases
	logger    *slog.Logger
}

// Purchases is what bidding needs from the checkout module: how many sales a user completed as
// the buyer. checkout.CheckoutFacade implements it.
type Purchases interface {
	CompletedPurchases(ctx context.Context, userID string) (int, error)
}

func NewHandler(svc *Service, purchases Purchases, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, purchases: purchases, logger: logger}
}

// placeBidRequest is the body of POST /bids: the amount in minor units and its currency,
// which must be the auction's (the history response says which). Sending the currency makes a
// bid of 5000 meant as euros on a lei auction an error instead of a mistake.
type placeBidRequest struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// MaxBidMinor is the largest bid accepted, in minor units: the listing price ceiling
// (catalog.MaxPriceMinor, 100 million). Anything above it is a typo or an attack, and could
// overflow the conversion to EUR.
const MaxBidMinor = 100_000_000_00

func (r placeBidRequest) Validate() error {
	errs := validationError{}
	if r.Amount <= 0 || r.Amount > MaxBidMinor {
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

func (validationError) Error() string { return "bidding: invalid request" }

// bidResponse is one bid. Bidders are shown by number (1 = the first to bid on this
// auction), not by ID or name; mine marks the caller's own bids.
type bidResponse struct {
	ID           string    `json:"id"`
	BidderNumber int       `json:"bidderNumber"`
	Mine         bool      `json:"mine"`
	Amount       int64     `json:"amount"`
	PlacedAt     time.Time `json:"placedAt"`
	RetractedAt  time.Time `json:"retractedAt,omitzero"`
}

type historyResponse struct {
	AuctionID  string        `json:"auctionId"`
	Currency   string        `json:"currency"`
	HighBid    *bidResponse  `json:"highBid"` // null without a standing bid
	MinimumBid int64         `json:"minimumBid"`
	Bids       []bidResponse `json:"bids"` // newest first, retracted ones included
}

type placedResponse struct {
	ID       string    `json:"id"`
	Amount   int64     `json:"amount"`
	Currency string    `json:"currency"`
	PlacedAt time.Time `json:"placedAt"`
}

// PlaceBid handles POST /api/auctions/{auctionID}/bids: 201 with the bid.
func (h *Handler) PlaceBid(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	var req placeBidRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := req.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	bidder, err := h.bidder(r, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	cmd := PlaceBid{
		Auction: chi.URLParam(r, "auctionID"),
		Bidder:  bidder,
		Amount:  money.Money{Amount: req.Amount, Currency: money.Currency(req.Currency)},
	}
	rec, err := h.svc.Execute(r.Context(), cmd)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, placedResponse{ID: rec.BidID, Amount: rec.Amount.Amount,
		Currency: string(rec.Amount.Currency), PlacedAt: rec.At})
}

// bidder is the caller as the validation chains see them. The completed purchases are read
// before the command runs, not inside the auction's locked transaction: that would hold the
// lock longer and need a second connection. A completed purchase stays completed, so the count
// can't become too high in between.
func (h *Handler) bidder(r *http.Request, id auth.Identity) (Bidder, error) {
	completed, err := h.purchases.CompletedPurchases(r.Context(), id.UserID)
	if err != nil {
		return Bidder{}, err
	}
	return Bidder{ID: id.UserID, Verified: id.Verified, CompletedDeals: completed}, nil
}

// BuyNow handles POST /api/auctions/{auctionID}/buy-now (no body: the price is the listing's):
// 201 with the purchase, stored as the auction's last bid. The auction is over at once and the
// caller is its buyer.
func (h *Handler) BuyNow(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	buyer, err := h.bidder(r, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	rec, err := h.svc.Execute(r.Context(), BuyNow{Auction: chi.URLParam(r, "auctionID"), Buyer: buyer})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, placedResponse{ID: rec.BidID, Amount: rec.Amount.Amount,
		Currency: string(rec.Amount.Currency), PlacedAt: rec.At})
}

// RetractBid handles DELETE /api/auctions/{auctionID}/bids/{bidID}: 204. Only the bidder's
// own standing bid, until RetractCutoff before the end.
func (h *Handler) RetractBid(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	// Bids are stored and compared in canonical (lower-case) form; a UUID written in upper case
	// is the same bid. Anything that isn't a UUID can't be a bid.
	bidID, err := uuid.Parse(chi.URLParam(r, "bidID"))
	if err != nil {
		h.writeError(w, r, ErrBidNotFound)
		return
	}
	cmd := RetractBid{Auction: chi.URLParam(r, "auctionID"), BidderID: id.UserID, BidID: bidID.String()}
	if _, err := h.svc.Execute(r.Context(), cmd); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// History handles GET /api/auctions/{auctionID}/bids: 200 with the bids (newest first), the
// high bid and the minimum next bid. Public: anonymous callers see the same bidder numbers,
// with no bid marked as theirs.
func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.FromContext(r.Context()) // zero Identity (UserID "") when anonymous
	hist, err := h.svc.History(r.Context(), chi.URLParam(r, "auctionID"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toHistoryResponse(hist, id.UserID))
}

func toHistoryResponse(h History, callerID string) historyResponse {
	numbers := map[string]int{} // bidder ID → number, in order of their first bid
	for _, b := range h.Bids {
		if _, ok := numbers[b.BidderID]; !ok {
			numbers[b.BidderID] = len(numbers) + 1
		}
	}
	view := func(b Bid) bidResponse {
		return bidResponse{ID: b.ID, BidderNumber: numbers[b.BidderID], Mine: callerID != "" && b.BidderID == callerID,
			Amount: b.Amount.Amount, PlacedAt: b.PlacedAt, RetractedAt: b.RetractedAt}
	}
	resp := historyResponse{AuctionID: h.AuctionID, Currency: string(h.Currency),
		MinimumBid: h.MinimumBid.Amount, Bids: make([]bidResponse, 0, len(h.Bids))}
	for _, b := range slices.Backward(h.Bids) {
		resp.Bids = append(resp.Bids, view(b))
	}
	if h.HasHigh {
		high := view(h.High)
		resp.HighBid = &high
	}
	return resp
}

// identity returns the caller set by RequireAuth, or answers 401.
func identity(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	}
	return id, ok
}

// writeError is the one place where bidding errors become HTTP responses.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr validationError
	status, code, message := 0, "", strings.TrimPrefix(err.Error(), "bidding: ")
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
		return
	case errors.Is(err, auction.ErrNotFound):
		status, code, message = http.StatusNotFound, "auction_not_found", "auction not found"
	case errors.Is(err, auction.ErrNoBuyNow):
		status, code, message = http.StatusConflict, "no_buy_now", "this auction has no buy-now price"
	case errors.Is(err, auction.ErrBuyNowClosed):
		status, code, message = http.StatusConflict, "buy_now_closed", "someone has bid, so buy-now is no longer available"
	case errors.Is(err, ErrBidNotFound):
		status, code = http.StatusNotFound, "bid_not_found"
	case errors.Is(err, ErrAuctionNotOpen):
		status, code, message = http.StatusConflict, "auction_not_open", "the auction is not taking bids"
	case errors.Is(err, ErrNotVerified):
		status, code = http.StatusForbidden, "verification_required"
	case errors.Is(err, ErrBanned):
		status, code = http.StatusForbidden, "bidding_banned"
	case errors.Is(err, ErrOwnAuction):
		status, code = http.StatusForbidden, "own_auction"
	case errors.Is(err, ErrOverLimit):
		status, code = http.StatusForbidden, "bid_limit"
	case errors.Is(err, ErrNotYourBid):
		status, code = http.StatusForbidden, "not_your_bid"
	case errors.Is(err, ErrWrongCurrency):
		status, code = http.StatusUnprocessableEntity, "wrong_currency"
	case errors.Is(err, ErrBelowMinimum):
		status, code = http.StatusConflict, "below_minimum"
	case errors.Is(err, ErrAlreadyRetracted):
		status, code = http.StatusConflict, "already_retracted"
	case errors.Is(err, ErrRetractClosed):
		status, code = http.StatusConflict, "retract_closed"
	default:
		h.logger.ErrorContext(r.Context(), "bidding handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
		return
	}
	// The bidding messages are written for people ("the bid is below the minimum: at least
	// 5200.00 EUR"), so they are sent without the package prefix; those that may
	// wrap the auction module's errors get a fixed message instead.
	httpx.WriteError(w, status, httpx.Error{Code: code, Message: message})
}
