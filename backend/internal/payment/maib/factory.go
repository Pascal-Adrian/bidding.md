package maib

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Factory makes MAIB's products (the Abstract Factory's ConcreteFactory). They all use the
// same gateway client and merchant secret.
type Factory struct {
	client *Client
	secret []byte
}

// NewFactory returns the MAIB family for one merchant account.
func NewFactory(c *Client, secret []byte) *Factory {
	return &Factory{client: c, secret: secret}
}

var _ payment.ProviderFactory = (*Factory)(nil)

func (f *Factory) Provider() payment.Provider { return payment.MAIB }

func (f *Factory) NewProcessor() payment.Processor { return &Processor{client: f.client} }

func (f *Factory) NewRefunder() payment.Refunder { return &Refunder{client: f.client} }

func (f *Factory) NewWebhookVerifier() payment.WebhookVerifier {
	return &WebhookVerifier{secret: f.secret}
}

// errorFor maps MAIB's error codes to package payment's errors.
func errorFor(code string) error {
	switch code {
	case codeInvalidAmount:
		return fmt.Errorf("%w: maib: %s", payment.ErrInvalidRequest, code)
	case codeInvalidCurrency:
		return payment.ErrUnsupportedCurrency
	case codeNotFound:
		return payment.ErrUnknownPayment
	case codeNotCompleted:
		return payment.ErrNotRefundable
	case codeRefundExceeded:
		return payment.ErrRefundTooLarge
	}
	return fmt.Errorf("%w: maib: error code %q", payment.ErrProvider, code)
}

// Processor starts MAIB card payments (ConcreteProduct). MAIB takes EUR, USD and MDL.
type Processor struct {
	client *Client
}

func (p *Processor) Charge(ctx context.Context, req payment.ChargeRequest) (payment.Charge, error) {
	if err := req.Validate(); err != nil {
		return payment.Charge{}, err
	}
	resp, err := p.client.Pay(ctx, payRequest{
		OrderID: req.OrderID, Amount: formatAmount(req.Amount.Amount), Currency: string(req.Amount.Currency),
		Description: req.Description, OkURL: req.ReturnURL,
	})
	if err != nil {
		return payment.Charge{}, fmt.Errorf("%w: %w", payment.ErrProvider, err)
	}
	if resp.ErrorCode != "" {
		return payment.Charge{}, errorFor(resp.ErrorCode)
	}
	return payment.Charge{Provider: payment.MAIB, ProviderRef: resp.PayID, OrderID: req.OrderID,
		Amount: req.Amount, Status: payment.StatusPending, RedirectURL: resp.PayURL}, nil
}

// Refunder returns MAIB card payments, fully or partly (ConcreteProduct).
type Refunder struct {
	client *Client
}

func (r *Refunder) Refund(ctx context.Context, req payment.RefundRequest) (payment.Refund, error) {
	if err := req.Validate(); err != nil {
		return payment.Refund{}, err
	}
	resp, err := r.client.Refund(ctx, req.ProviderRef, formatAmount(req.Amount.Amount))
	if err != nil {
		return payment.Refund{}, fmt.Errorf("%w: %w", payment.ErrProvider, err)
	}
	if resp.ErrorCode != "" {
		return payment.Refund{}, errorFor(resp.ErrorCode)
	}
	if resp.Status != "OK" {
		return payment.Refund{}, fmt.Errorf("%w: maib: refund status %q", payment.ErrProvider, resp.Status)
	}
	return payment.Refund{ProviderRef: req.ProviderRef, RefundRef: resp.RefundID, Amount: req.Amount}, nil
}

// WebhookVerifier checks MAIB callbacks (ConcreteProduct): the signature is in the body, over
// the raw "result" object.
type WebhookVerifier struct {
	secret []byte
}

func (v *WebhookVerifier) Verify(_ http.Header, body []byte) (payment.WebhookEvent, error) {
	var cb callback
	if err := json.Unmarshal(body, &cb); err != nil || len(cb.Result) == 0 {
		return payment.WebhookEvent{}, fmt.Errorf("%w: maib: no result", payment.ErrMalformedWebhook)
	}
	sig, err := base64.StdEncoding.DecodeString(cb.Signature)
	if err != nil {
		return payment.WebhookEvent{}, payment.ErrInvalidSignature
	}
	mac := hmac.New(sha256.New, v.secret)
	mac.Write(cb.Result)
	if !hmac.Equal(sig, mac.Sum(nil)) { // constant time
		return payment.WebhookEvent{}, payment.ErrInvalidSignature
	}

	var res callbackResult
	if err := json.Unmarshal(cb.Result, &res); err != nil {
		return payment.WebhookEvent{}, fmt.Errorf("%w: maib: %w", payment.ErrMalformedWebhook, err)
	}
	minor, ok := parseAmount(res.Amount)
	cur := money.Currency(res.Currency)
	if !ok || !cur.Valid() || res.PayID == "" {
		return payment.WebhookEvent{}, fmt.Errorf("%w: maib: bad amount, currency or payId", payment.ErrMalformedWebhook)
	}
	var status payment.Status
	switch res.Status {
	case "OK":
		status = payment.StatusSucceeded
	case "FAILED":
		status = payment.StatusFailed
	default:
		return payment.WebhookEvent{}, fmt.Errorf("%w: maib: status %q", payment.ErrMalformedWebhook, res.Status)
	}
	return payment.WebhookEvent{Provider: payment.MAIB, ProviderRef: res.PayID, OrderID: res.OrderID,
		Status: status, Amount: money.Money{Amount: minor, Currency: cur}}, nil
}
