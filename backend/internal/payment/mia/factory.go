package mia

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Factory makes MIA's products (the Abstract Factory's ConcreteFactory). They all use the same
// API client and merchant secret.
type Factory struct {
	client *Client
	secret []byte
}

// NewFactory returns the MIA family for one merchant account.
func NewFactory(c *Client, secret []byte) *Factory {
	return &Factory{client: c, secret: secret}
}

var _ payment.ProviderFactory = (*Factory)(nil)

func (f *Factory) Provider() payment.Provider { return payment.MIA }

func (f *Factory) NewProcessor() payment.Processor { return &Processor{client: f.client} }

func (f *Factory) NewRefunder() payment.Refunder { return &Refunder{client: f.client} }

func (f *Factory) NewWebhookVerifier() payment.WebhookVerifier {
	return &WebhookVerifier{secret: f.secret}
}

// errorFor maps the API's error codes to package payment's errors.
func errorFor(code string) error {
	switch code {
	case errInvalidAmount:
		return fmt.Errorf("%w: mia: %s", payment.ErrInvalidRequest, code)
	case errNotFound:
		return payment.ErrUnknownPayment
	case errNotPaid:
		return payment.ErrNotRefundable
	case errReturnTooBig:
		return payment.ErrRefundTooLarge
	}
	return fmt.Errorf("%w: mia: error %q", payment.ErrProvider, code)
}

// requireMDL refuses other currencies: MIA has no currency field, it moves lei only.
func requireMDL(m money.Money) error {
	if m.Currency != money.MDL {
		return fmt.Errorf("%w: mia takes MDL, got %s", payment.ErrUnsupportedCurrency, m.Currency)
	}
	return nil
}

// Processor creates MIA QR payments (ConcreteProduct). RedirectURL is the QR code's link: the
// web app shows it as a QR code on desktop and opens it on a phone.
type Processor struct {
	client *Client
}

func (p *Processor) Charge(ctx context.Context, req payment.ChargeRequest) (payment.Charge, error) {
	if err := req.Validate(); err != nil {
		return payment.Charge{}, err
	}
	if err := requireMDL(req.Amount); err != nil {
		return payment.Charge{}, err
	}
	resp, err := p.client.CreateQR(ctx, qrRequest{OrderRef: req.OrderID, AmountBani: req.Amount.Amount,
		Description: req.Description, RedirectURL: req.ReturnURL})
	if err != nil {
		return payment.Charge{}, fmt.Errorf("%w: %w", payment.ErrProvider, err)
	}
	if resp.Error != "" {
		return payment.Charge{}, errorFor(resp.Error)
	}
	return payment.Charge{Provider: payment.MIA, ProviderRef: resp.QRID, OrderID: req.OrderID,
		Amount: req.Amount, Status: payment.StatusPending, RedirectURL: resp.QRAsText}, nil
}

// Refunder returns MIA payments to the payer's account, fully or partly (ConcreteProduct).
type Refunder struct {
	client *Client
}

func (r *Refunder) Refund(ctx context.Context, req payment.RefundRequest) (payment.Refund, error) {
	if err := req.Validate(); err != nil {
		return payment.Refund{}, err
	}
	if err := requireMDL(req.Amount); err != nil {
		return payment.Refund{}, err
	}
	resp, err := r.client.ReturnPayment(ctx, req.ProviderRef, req.Amount.Amount)
	if err != nil {
		return payment.Refund{}, fmt.Errorf("%w: %w", payment.ErrProvider, err)
	}
	if resp.Error != "" {
		return payment.Refund{}, errorFor(resp.Error)
	}
	return payment.Refund{ProviderRef: req.ProviderRef, RefundRef: resp.ReturnID, Amount: req.Amount}, nil
}

// WebhookVerifier checks MIA callbacks (ConcreteProduct): base64 HMAC-SHA512 of the whole body
// in the X-MIA-Signature header.
type WebhookVerifier struct {
	secret []byte
}

func (v *WebhookVerifier) Verify(header http.Header, body []byte) (payment.WebhookEvent, error) {
	sig, err := base64.StdEncoding.DecodeString(header.Get(signatureHeader))
	if err != nil || len(sig) == 0 {
		return payment.WebhookEvent{}, payment.ErrInvalidSignature
	}
	mac := hmac.New(sha512.New, v.secret)
	mac.Write(body)
	if !hmac.Equal(sig, mac.Sum(nil)) { // constant time
		return payment.WebhookEvent{}, payment.ErrInvalidSignature
	}

	var cb callback
	if err := json.Unmarshal(body, &cb); err != nil {
		return payment.WebhookEvent{}, fmt.Errorf("%w: mia: %w", payment.ErrMalformedWebhook, err)
	}
	if cb.QRID == "" || cb.AmountBani <= 0 {
		return payment.WebhookEvent{}, fmt.Errorf("%w: mia: bad qrId or amount", payment.ErrMalformedWebhook)
	}
	var status payment.Status
	switch cb.Status {
	case "Paid":
		status = payment.StatusSucceeded
	case "Expired":
		status = payment.StatusFailed
	default:
		return payment.WebhookEvent{}, fmt.Errorf("%w: mia: status %q", payment.ErrMalformedWebhook, cb.Status)
	}
	return payment.WebhookEvent{Provider: payment.MIA, ProviderRef: cb.QRID, OrderID: cb.OrderRef,
		Status: status, Amount: money.Money{Amount: cb.AmountBani, Currency: money.MDL}}, nil
}
