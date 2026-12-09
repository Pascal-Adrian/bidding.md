// Package maib is the MAIB payment family: a factory and the three products that translate
// between package payment and MAIB's e-commerce API.
//
// Client is a mock of that API (no network). It answers in MAIB's own vocabulary: amounts as
// decimal strings ("125.50"), alphabetic currency codes, "OK"/"FAILED" statuses, error codes
// in the response, and callbacks that carry their signature in the body. Replacing it with a
// real HTTP client leaves the factory and products as they are.
package maib

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/internal/sandbox"
)

// MAIB's error codes, as the provider sends them.
const (
	codeInvalidAmount   = "INVALID_AMOUNT"
	codeInvalidCurrency = "INVALID_CURRENCY"
	codeNotFound        = "PAYMENT_NOT_FOUND"
	codeNotCompleted    = "PAYMENT_NOT_COMPLETED"
	codeRefundExceeded  = "REFUND_AMOUNT_EXCEEDED"
)

type payRequest struct {
	OrderID     string `json:"orderId"`
	Amount      string `json:"amount"` // "125.50"
	Currency    string `json:"currency"`
	Description string `json:"description"`
	OkURL       string `json:"okUrl"`
}

type payResponse struct {
	PayID     string `json:"payId"`
	PayURL    string `json:"payUrl"`
	ErrorCode string `json:"errorCode,omitempty"`
}

type refundResponse struct {
	RefundID  string `json:"refundId"`
	Status    string `json:"status"` // "OK"
	ErrorCode string `json:"errorCode,omitempty"`
}

// callback is the body MAIB posts to our webhook. Signature is base64 HMAC-SHA256 of the raw
// Result JSON with the merchant's secret.
type callback struct {
	Result    json.RawMessage `json:"result"`
	Signature string          `json:"signature"`
}

type callbackResult struct {
	PayID    string `json:"payId"`
	OrderID  string `json:"orderId"`
	Status   string `json:"status"` // "OK" or "FAILED"
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

// Client is the fake MAIB gateway.
type Client struct {
	secret []byte
	ledger *sandbox.Ledger
}

// NewClient returns a fake gateway that signs callbacks with secret.
func NewClient(secret []byte) *Client {
	return &Client{secret: secret, ledger: sandbox.NewLedger("maib")}
}

// Pay starts a payment and returns the card page URL.
func (c *Client) Pay(ctx context.Context, req payRequest) (payResponse, error) {
	if err := ctx.Err(); err != nil {
		return payResponse{}, fmt.Errorf("maib: %w", err)
	}
	minor, ok := parseAmount(req.Amount)
	if !ok || minor <= 0 {
		return payResponse{ErrorCode: codeInvalidAmount}, nil
	}
	switch req.Currency {
	case "EUR", "USD", "MDL":
	default:
		return payResponse{ErrorCode: codeInvalidCurrency}, nil
	}
	p := c.ledger.Create(req.OrderID, minor, req.Currency)
	return payResponse{PayID: p.Ref, PayURL: "https://maib.example/pay/" + p.Ref}, nil
}

// Refund returns amount ("40.00") of a paid payment.
func (c *Client) Refund(ctx context.Context, payID, amount string) (refundResponse, error) {
	if err := ctx.Err(); err != nil {
		return refundResponse{}, fmt.Errorf("maib: %w", err)
	}
	minor, ok := parseAmount(amount)
	if !ok {
		return refundResponse{ErrorCode: codeInvalidAmount}, nil
	}
	ref, err := c.ledger.Refund(payID, minor)
	switch {
	case errors.Is(err, sandbox.ErrNotFound):
		return refundResponse{ErrorCode: codeNotFound}, nil
	case errors.Is(err, sandbox.ErrNotPaid):
		return refundResponse{ErrorCode: codeNotCompleted}, nil
	case errors.Is(err, sandbox.ErrTooMuch):
		return refundResponse{ErrorCode: codeRefundExceeded}, nil
	}
	return refundResponse{RefundID: ref, Status: "OK"}, nil
}

// Complete plays the customer finishing (paid = true) or abandoning the card page, and returns
// the callback MAIB would post: its headers (none needed, the signature is in the body) and
// body. For tests and local demos.
func (c *Client) Complete(payID string, paid bool) (http.Header, []byte, error) {
	p, err := c.ledger.Settle(payID, paid)
	if err != nil {
		return nil, nil, fmt.Errorf("maib: %w", err)
	}
	status := "FAILED"
	if paid {
		status = "OK"
	}
	result, err := json.Marshal(callbackResult{PayID: p.Ref, OrderID: p.OrderID, Status: status,
		Amount: formatAmount(p.Amount), Currency: p.Currency})
	if err != nil {
		return nil, nil, err
	}
	mac := hmac.New(sha256.New, c.secret)
	mac.Write(result)
	body, err := json.Marshal(callback{Result: result, Signature: base64.StdEncoding.EncodeToString(mac.Sum(nil))})
	return http.Header{}, body, err
}

// formatAmount writes minor units as MAIB's decimal string: 12550 → "125.50".
func formatAmount(minor int64) string {
	return fmt.Sprintf("%d.%02d", minor/100, minor%100)
}

// parseAmount reads MAIB's decimal string into minor units without floats. It accepts "125",
// "125.5" and "125.50"; anything else (signs, three decimals, spaces) is not an amount.
func parseAmount(s string) (int64, bool) {
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || len(frac) > 2 || strings.ContainsAny(whole+frac, "+- ") {
		return 0, false
	}
	frac += strings.Repeat("0", 2-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}
