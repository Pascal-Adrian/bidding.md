package checkout

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Handler serves the checkout routes. Every route except the payment webhook needs
// RequireAuth; it only calls the facade.
type Handler struct {
	checkout *CheckoutFacade
	logger   *slog.Logger
}

func NewHandler(checkout *CheckoutFacade, logger *slog.Logger) *Handler {
	return &Handler{checkout: checkout, logger: logger}
}

// orderResponse is the checkout page's data for the caller.
type orderResponse struct {
	ID           string            `json:"id"`
	AuctionID    string            `json:"auctionId"`
	ListingID    string            `json:"listingId"`
	ListingTitle string            `json:"listingTitle"`
	Role         Role              `json:"role"`
	Status       Status            `json:"status"`
	Price        int64             `json:"price"` // minor units of currency
	Currency     string            `json:"currency"`
	DeadlineAt   time.Time         `json:"deadlineAt"`
	CompletedAt  time.Time         `json:"completedAt,omitzero"`
	CancelledAt  time.Time         `json:"cancelledAt,omitzero"`
	OverdueAt    time.Time         `json:"overdueAt,omitzero"`
	Fee          feeResponse       `json:"fee"`
	Checklist    checklistResponse `json:"checklist"`
	Contact      *contactResponse  `json:"contact"` // null until the buyer fee is paid
}

// feeResponse: the seller only learns the status; the buyer also gets the charge, or the quote
// while there is no charge to pay.
type feeResponse struct {
	Status      FeeStatus        `json:"status"`
	Amount      int64            `json:"amount,omitempty"` // minor units of currency, as charged
	Currency    string           `json:"currency,omitempty"`
	Provider    payment.Provider `json:"provider,omitempty"`
	RedirectURL string           `json:"redirectUrl,omitempty"` // where the buyer pays a pending charge
	QuoteEUR    int64            `json:"quoteEur,omitempty"`    // EUR minor units, while unpaid or failed
}

type checklistResponse struct {
	Steps          []bool    `json:"steps"` // the caller's steps 1–4
	ConfirmedAt    time.Time `json:"confirmedAt,omitzero"`
	OtherStepsDone int       `json:"otherStepsDone"`
	OtherConfirmed bool      `json:"otherConfirmed"`
}

type contactResponse struct {
	Role  Role   `json:"role"` // whose contact: the other party
	Email string `json:"email"`
	Phone string `json:"phone"`
}

func toOrderResponse(v View) orderResponse {
	o := v.Order
	resp := orderResponse{
		ID: o.ID, AuctionID: o.AuctionID, ListingID: o.ListingID, ListingTitle: v.ListingTitle,
		Role: v.Role, Status: o.Status, Price: o.Price.Amount, Currency: string(o.Price.Currency),
		DeadlineAt: o.DeadlineAt, CompletedAt: o.CompletedAt, CancelledAt: o.CancelledAt, OverdueAt: o.OverdueAt,
		Fee: feeResponse{Status: o.Fee.Status},
		Checklist: checklistResponse{Steps: v.Steps.List(), ConfirmedAt: v.ConfirmedAt,
			OtherStepsDone: v.OtherSteps, OtherConfirmed: v.OtherConfirmed},
	}
	if v.Role == RoleBuyer {
		resp.Fee = toFeeResponse(o.Fee)
		resp.Fee.QuoteEUR = v.FeeQuote.Amount
	}
	if v.Contact != nil {
		resp.Contact = &contactResponse{Role: other(v.Role), Email: v.Contact.Email, Phone: v.Contact.Phone}
	}
	return resp
}

func toFeeResponse(f Fee) feeResponse {
	resp := feeResponse{Status: f.Status, Amount: f.Amount.Amount, Currency: string(f.Amount.Currency), Provider: f.Provider}
	if f.Status == FeePending {
		resp.RedirectURL = f.RedirectURL
	}
	return resp
}

// Order handles GET /api/auctions/{auctionID}/order: 200 with the caller's view.
func (h *Handler) Order(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	v, err := h.checkout.Order(r.Context(), chi.URLParam(r, "auctionID"), id.UserID)
	h.respond(w, r, v, err)
}

type payFeeRequest struct {
	Provider payment.Provider `json:"provider"`
}

// PayFee handles POST /api/orders/{orderID}/fee {"provider": "maib"}: 200 with the charge;
// the web app sends the buyer to redirectUrl.
func (h *Handler) PayFee(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	var req payFeeRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	fee, err := h.checkout.PayFee(r.Context(), chi.URLParam(r, "orderID"), id.UserID, req.Provider)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toFeeResponse(fee))
}

type stepRequest struct {
	Done *bool `json:"done"`
}

// SetStep handles PUT /api/orders/{orderID}/steps/{step} {"done": true}: 200 with the view.
func (h *Handler) SetStep(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	var req stepRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if req.Done == nil {
		h.writeError(w, r, ValidationError{"done": "is required"})
		return
	}
	n, err := strconv.Atoi(chi.URLParam(r, "step"))
	if err != nil {
		n = 0 // the facade reports the range
	}
	v, err := h.checkout.SetStep(r.Context(), chi.URLParam(r, "orderID"), id.UserID, n, *req.Done)
	h.respond(w, r, v, err)
}

// BackOut handles POST /api/orders/{orderID}/back-out: the buyer withdraws from the deal.
func (h *Handler) BackOut(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	v, err := h.checkout.BackOut(r.Context(), chi.URLParam(r, "orderID"), id.UserID)
	h.respond(w, r, v, err)
}

// Confirm handles POST /api/orders/{orderID}/confirm: 200 with the view (completed once both
// parties have confirmed).
func (h *Handler) Confirm(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	v, err := h.checkout.Confirm(r.Context(), chi.URLParam(r, "orderID"), id.UserID)
	h.respond(w, r, v, err)
}

// maxWebhookBody caps a provider callback; real ones are a few hundred bytes.
const maxWebhookBody = 64 << 10

// Webhook handles POST /api/payments/{provider}/webhook (public: the provider calls it; the
// signature is the authentication). 204 when handled or ignored, 400 when it fails
// verification, 500 on our errors (providers retry non-2xx answers).
func (h *Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.Error{Code: "bad_request", Message: "unreadable body"})
		return
	}
	provider := payment.Provider(chi.URLParam(r, "provider"))
	if err := h.checkout.HandleWebhook(r.Context(), provider, r.Header, body); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) respond(w http.ResponseWriter, r *http.Request, v View, err error) {
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toOrderResponse(v))
}

// identity returns the caller set by RequireAuth, or answers 401.
func identity(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	}
	return id, ok
}

// conflicts are the 409 answers: the request is fine but the order's state refuses it.
var conflicts = []struct {
	err  error
	code string
	msg  string
}{
	{ErrFeeAlreadyPaid, "fee_already_paid", "the buyer fee is already paid"},
	{ErrFeeNotPaid, "fee_not_paid", "the buyer fee must be paid first"},
	{ErrStepsIncomplete, "checklist_incomplete", "finish steps 1 to 4 before confirming"},
	{ErrAlreadyConfirmed, "already_confirmed", "you have already confirmed"},
	{ErrCompleted, "order_completed", "the sale is completed"},
	{ErrCancelled, "order_cancelled", "the buyer backed out of this order"},
	{auction.ErrInvalidTransition, "order_changed", "the deal changed, reload it"},
	{auction.ErrNotParty, "order_changed", "the deal changed, reload it"},
	{auction.ErrInvalid, "order_changed", "the deal changed, reload it"},
	{ErrConflict, "order_changed", "the order changed, reload it"},
}

// writeError is the one place where checkout errors become HTTP responses.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
		return
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "order_not_found", Message: "order not found"})
		return
	case errors.Is(err, ErrNotBuyer):
		httpx.WriteError(w, http.StatusForbidden, httpx.Error{Code: "not_buyer", Message: "only the buyer can do this"})
		return
	case errors.Is(err, ErrInvalidWebhook):
		h.logger.WarnContext(r.Context(), "payment webhook rejected", "err", err)
		httpx.WriteError(w, http.StatusBadRequest, httpx.Error{Code: "invalid_webhook", Message: "webhook verification failed"})
		return
	case errors.Is(err, money.ErrRatesUnavailable):
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.Error{Code: "rates_unavailable", Message: "exchange rates are temporarily unavailable"})
		return
	case errors.Is(err, payment.ErrProvider), errors.Is(err, payment.ErrUnsupportedCurrency):
		h.logger.ErrorContext(r.Context(), "payment provider", "err", err)
		httpx.WriteError(w, http.StatusBadGateway, httpx.Error{Code: "payment_provider_failed", Message: "the payment provider failed, try again or choose another"})
		return
	}
	for _, c := range conflicts {
		if errors.Is(err, c.err) {
			httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: c.code, Message: c.msg})
			return
		}
	}
	h.logger.ErrorContext(r.Context(), "checkout handler", "err", err)
	httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
}
