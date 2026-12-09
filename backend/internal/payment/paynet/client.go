// Package paynet is the Paynet payment family: a factory and the three products that translate
// between package payment and Paynet's merchant API.
//
// Client is a mock of that API (no network). It answers in Paynet's own vocabulary: amounts in
// minor units, numeric ISO 4217 currency codes (498 = MDL, the only currency it settles), a
// numeric result code in every answer, and callbacks signed in a header (hex HMAC-SHA256 of the
// whole body). Replacing it with a real HTTP client leaves the factory and products as they are.
package paynet

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/internal/sandbox"
)

// signatureHeader carries the callback signature.
const signatureHeader = "X-Paynet-Signature"

// currencyMDL is the ISO 4217 numeric code for the Moldovan leu.
const currencyMDL = 498

// Paynet's result codes.
const (
	codeOK             = 0
	codeInvalidData    = 2
	codeCurrency       = 3
	codeNotFound       = 4
	codeNotPaid        = 5
	codeRefundTooLarge = 6
)

// Callback event types.
const (
	eventPaid     = "PAID"
	eventCanceled = "CANCELED"
)

// paymentPage is where the customer pays (fake URL).
const paymentPage = "https://paynet.example/acquiring/"

type paymentRequest struct {
	ExternalID  string `json:"ExternalID"`
	Amount      int64  `json:"Amount"` // minor units
	Currency    int    `json:"Currency"`
	Description string `json:"Description"`
	LinkSuccess string `json:"LinkUrlSuccess"`
}

type paymentResponse struct {
	Code        int    `json:"Code"`
	PaymentID   string `json:"PaymentId"`
	RedirectURL string `json:"RedirectUrl"`
}

type reverseResponse struct {
	Code      int    `json:"Code"`
	ReverseID string `json:"ReverseId"`
}

// notification is the body Paynet posts to our webhook.
type notification struct {
	EventType string `json:"EventType"` // "PAID" or "CANCELED"
	Payment   struct {
		ID         string `json:"Id"`
		ExternalID string `json:"ExternalId"`
		Amount     int64  `json:"Amount"`
		Currency   int    `json:"Currency"`
	} `json:"Payment"`
}

// Client is the fake Paynet gateway.
type Client struct {
	secret []byte
	ledger *sandbox.Ledger
}

// NewClient returns a fake gateway that signs callbacks with secret.
func NewClient(secret []byte) *Client {
	return &Client{secret: secret, ledger: sandbox.NewLedger("paynet")}
}

// CreatePayment registers a payment and returns the page to send the customer to.
func (c *Client) CreatePayment(ctx context.Context, req paymentRequest) (paymentResponse, error) {
	if err := ctx.Err(); err != nil {
		return paymentResponse{}, fmt.Errorf("paynet: %w", err)
	}
	switch {
	case req.Currency != currencyMDL:
		return paymentResponse{Code: codeCurrency}, nil
	case req.Amount <= 0 || req.ExternalID == "":
		return paymentResponse{Code: codeInvalidData}, nil
	}
	p := c.ledger.Create(req.ExternalID, req.Amount, "MDL")
	return paymentResponse{Code: codeOK, PaymentID: p.Ref, RedirectURL: paymentPage + p.Ref}, nil
}

// Reverse returns amount (minor units) of a paid payment.
func (c *Client) Reverse(ctx context.Context, paymentID string, amount int64) (reverseResponse, error) {
	if err := ctx.Err(); err != nil {
		return reverseResponse{}, fmt.Errorf("paynet: %w", err)
	}
	ref, err := c.ledger.Refund(paymentID, amount)
	switch {
	case errors.Is(err, sandbox.ErrNotFound):
		return reverseResponse{Code: codeNotFound}, nil
	case errors.Is(err, sandbox.ErrNotPaid):
		return reverseResponse{Code: codeNotPaid}, nil
	case errors.Is(err, sandbox.ErrTooMuch):
		return reverseResponse{Code: codeRefundTooLarge}, nil
	}
	return reverseResponse{Code: codeOK, ReverseID: ref}, nil
}

// Complete plays the customer paying (paid = true) or cancelling, and returns the callback
// Paynet would post: its headers and body. For tests and local demos.
func (c *Client) Complete(paymentID string, paid bool) (http.Header, []byte, error) {
	p, err := c.ledger.Settle(paymentID, paid)
	if err != nil {
		return nil, nil, fmt.Errorf("paynet: %w", err)
	}
	var n notification
	n.EventType = eventCanceled
	if paid {
		n.EventType = eventPaid
	}
	n.Payment.ID, n.Payment.ExternalID, n.Payment.Amount, n.Payment.Currency = p.Ref, p.OrderID, p.Amount, currencyMDL
	body, err := json.Marshal(n)
	if err != nil {
		return nil, nil, err
	}
	mac := hmac.New(sha256.New, c.secret)
	mac.Write(body)
	h := http.Header{}
	h.Set(signatureHeader, hex.EncodeToString(mac.Sum(nil)))
	return h, body, nil
}
