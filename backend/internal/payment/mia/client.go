// Package mia is the MIA family (Moldova Instant Payments, run by BNM): a factory and the three
// products that translate between package payment and a bank's MIA QR API.
//
// Client is a mock of that API (no network). It answers in its own vocabulary: the customer
// pays by scanning a QR code in their bank app, amounts are in bani with no currency field
// (MIA moves MDL only), statuses are "Paid"/"Expired", errors are dotted codes, and callbacks
// are signed in a header (base64 HMAC-SHA512 of the body). Replacing it with a real HTTP client
// leaves the factory and products as they are.
package mia

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/internal/sandbox"
)

// signatureHeader carries the callback signature.
const signatureHeader = "X-MIA-Signature"

// Error codes, as the API sends them.
const (
	errInvalidAmount = "qr.invalidAmount"
	errNotFound      = "qr.notFound"
	errNotPaid       = "qr.notPaid"
	errReturnTooBig  = "return.amountExceeded"
)

type qrRequest struct {
	OrderRef    string `json:"orderRef"`
	AmountBani  int64  `json:"amountBani"`
	Description string `json:"description"`
	RedirectURL string `json:"redirectUrl"`
}

type qrResponse struct {
	QRID     string `json:"qrId"`
	QRAsText string `json:"qrAsText"` // the link the QR code encodes
	Error    string `json:"error,omitempty"`
}

type returnResponse struct {
	ReturnID string `json:"returnId"`
	Error    string `json:"error,omitempty"`
}

// callback is the body posted to our webhook.
type callback struct {
	QRID       string `json:"qrId"`
	OrderRef   string `json:"orderRef"`
	Status     string `json:"status"` // "Paid" or "Expired"
	AmountBani int64  `json:"amountBani"`
}

// Client is the fake MIA QR API.
type Client struct {
	secret []byte
	ledger *sandbox.Ledger
}

// NewClient returns a fake API that signs callbacks with secret.
func NewClient(secret []byte) *Client {
	return &Client{secret: secret, ledger: sandbox.NewLedger("mia")}
}

// CreateQR creates a one-time QR code for the amount.
func (c *Client) CreateQR(ctx context.Context, req qrRequest) (qrResponse, error) {
	if err := ctx.Err(); err != nil {
		return qrResponse{}, fmt.Errorf("mia: %w", err)
	}
	if req.AmountBani <= 0 {
		return qrResponse{Error: errInvalidAmount}, nil
	}
	p := c.ledger.Create(req.OrderRef, req.AmountBani, "MDL")
	return qrResponse{QRID: p.Ref, QRAsText: "https://qr.mia.example/" + p.Ref}, nil
}

// ReturnPayment sends amountBani of a paid QR payment back to the payer.
func (c *Client) ReturnPayment(ctx context.Context, qrID string, amountBani int64) (returnResponse, error) {
	if err := ctx.Err(); err != nil {
		return returnResponse{}, fmt.Errorf("mia: %w", err)
	}
	ref, err := c.ledger.Refund(qrID, amountBani)
	switch {
	case errors.Is(err, sandbox.ErrNotFound):
		return returnResponse{Error: errNotFound}, nil
	case errors.Is(err, sandbox.ErrNotPaid):
		return returnResponse{Error: errNotPaid}, nil
	case errors.Is(err, sandbox.ErrTooMuch):
		return returnResponse{Error: errReturnTooBig}, nil
	}
	return returnResponse{ReturnID: ref}, nil
}

// Complete plays the customer scanning and paying (paid = true) or the QR code expiring, and
// returns the callback the API would post: its headers and body. For tests and local demos.
func (c *Client) Complete(qrID string, paid bool) (http.Header, []byte, error) {
	p, err := c.ledger.Settle(qrID, paid)
	if err != nil {
		return nil, nil, fmt.Errorf("mia: %w", err)
	}
	status := "Expired"
	if paid {
		status = "Paid"
	}
	body, err := json.Marshal(callback{QRID: p.Ref, OrderRef: p.OrderID, Status: status, AmountBani: p.Amount})
	if err != nil {
		return nil, nil, err
	}
	mac := hmac.New(sha512.New, c.secret)
	mac.Write(body)
	h := http.Header{}
	h.Set(signatureHeader, base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return h, body, nil
}
