package main

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/checkout"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// paymentCompleter is a mock gateway client's Complete: it plays the customer paying (or not)
// and returns the signed callback the provider would post.
type paymentCompleter func(ref string, paid bool) (http.Header, []byte, error)

type devPaymentRequest struct {
	Paid *bool `json:"paid"`
}

// devPayments serves POST /api/dev/payments/{provider}/{ref}/complete {"paid": true} in
// development only: the mock provider produces its signed webhook, which goes through the
// same verification and settlement as a real callback (CheckoutFacade.HandleWebhook). With
// mock providers this is the only way a buyer fee reaches "paid". 204 when handled.
func devPayments(completers map[payment.Provider]paymentCompleter, facade *checkout.CheckoutFacade, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		provider := payment.Provider(chi.URLParam(r, "provider"))
		complete, ok := completers[provider]
		if !ok {
			httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "unknown_provider", Message: "no such mock provider"})
			return
		}
		var req devPaymentRequest
		if err := httpx.DecodeJSON(w, r, &req); err != nil || req.Paid == nil {
			httpx.WriteError(w, http.StatusBadRequest, httpx.Error{Code: "bad_request", Message: `body must be {"paid": true|false}`})
			return
		}
		header, body, err := complete(chi.URLParam(r, "ref"), *req.Paid)
		if err != nil { // unknown charge, or settled already
			httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "payment_not_pending", Message: err.Error()})
			return
		}
		if err := facade.HandleWebhook(r.Context(), provider, header, body); err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, checkout.ErrInvalidWebhook) {
				status = http.StatusBadRequest
			}
			logger.ErrorContext(r.Context(), "dev payment webhook", "err", err)
			httpx.WriteError(w, status, httpx.Error{Code: "webhook_failed", Message: "the webhook was not accepted"})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
