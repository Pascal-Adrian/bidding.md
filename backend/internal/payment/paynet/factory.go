package paynet

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Factory makes Paynet's products (the Abstract Factory's ConcreteFactory). They all use the
// same gateway client and merchant secret.
type Factory struct {
	client *Client
	secret []byte
}

// NewFactory returns the Paynet family for one merchant account.
func NewFactory(c *Client, secret []byte) *Factory {
	return &Factory{client: c, secret: secret}
}

var _ payment.ProviderFactory = (*Factory)(nil)

func (f *Factory) Provider() payment.Provider { return payment.Paynet }

func (f *Factory) NewProcessor() payment.Processor { return &Processor{client: f.client} }

func (f *Factory) NewRefunder() payment.Refunder { return &Refunder{client: f.client} }

func (f *Factory) NewWebhookVerifier() payment.WebhookVerifier {
	return &WebhookVerifier{secret: f.secret}
}

// errorFor maps Paynet's result codes to package payment's errors.
func errorFor(code int) error {
	switch code {
	case codeInvalidData:
		return fmt.Errorf("%w: paynet: code %d", payment.ErrInvalidRequest, code)
	case codeCurrency:
		return payment.ErrUnsupportedCurrency
	case codeNotFound:
		return payment.ErrUnknownPayment
	case codeNotPaid:
		return payment.ErrNotRefundable
	case codeRefundTooLarge:
		return payment.ErrRefundTooLarge
	}
	return fmt.Errorf("%w: paynet: code %d", payment.ErrProvider, code)
}

// Processor starts Paynet payments (ConcreteProduct). Paynet settles MDL only; other
// currencies are refused before the call.
type Processor struct {
	client *Client
}

func (p *Processor) Charge(ctx context.Context, req payment.ChargeRequest) (payment.Charge, error) {
	if err := req.Validate(); err != nil {
		return payment.Charge{}, err
	}
	if req.Amount.Currency != money.MDL {
		return payment.Charge{}, fmt.Errorf("%w: paynet takes MDL, got %s", payment.ErrUnsupportedCurrency, req.Amount.Currency)
	}
	resp, err := p.client.CreatePayment(ctx, paymentRequest{
		ExternalID: req.OrderID, Amount: req.Amount.Amount, Currency: currencyMDL,
		Description: req.Description, LinkSuccess: req.ReturnURL,
	})
	if err != nil {
		return payment.Charge{}, fmt.Errorf("%w: %w", payment.ErrProvider, err)
	}
	if resp.Code != codeOK {
		return payment.Charge{}, errorFor(resp.Code)
	}
	return payment.Charge{Provider: payment.Paynet, ProviderRef: resp.PaymentID, OrderID: req.OrderID,
		Amount: req.Amount, Status: payment.StatusPending, RedirectURL: resp.RedirectURL}, nil
}

// Refunder reverses Paynet payments, fully or partly (ConcreteProduct).
type Refunder struct {
	client *Client
}

func (r *Refunder) Refund(ctx context.Context, req payment.RefundRequest) (payment.Refund, error) {
	if err := req.Validate(); err != nil {
		return payment.Refund{}, err
	}
	if req.Amount.Currency != money.MDL {
		return payment.Refund{}, fmt.Errorf("%w: paynet takes MDL, got %s", payment.ErrUnsupportedCurrency, req.Amount.Currency)
	}
	resp, err := r.client.Reverse(ctx, req.ProviderRef, req.Amount.Amount)
	if err != nil {
		return payment.Refund{}, fmt.Errorf("%w: %w", payment.ErrProvider, err)
	}
	if resp.Code != codeOK {
		return payment.Refund{}, errorFor(resp.Code)
	}
	return payment.Refund{ProviderRef: req.ProviderRef, RefundRef: resp.ReverseID, Amount: req.Amount}, nil
}

// WebhookVerifier checks Paynet callbacks (ConcreteProduct): hex HMAC-SHA256 of the whole body
// in the X-Paynet-Signature header.
type WebhookVerifier struct {
	secret []byte
}

func (v *WebhookVerifier) Verify(header http.Header, body []byte) (payment.WebhookEvent, error) {
	sig, err := hex.DecodeString(header.Get(signatureHeader))
	if err != nil || len(sig) == 0 {
		return payment.WebhookEvent{}, payment.ErrInvalidSignature
	}
	mac := hmac.New(sha256.New, v.secret)
	mac.Write(body)
	if !hmac.Equal(sig, mac.Sum(nil)) { // constant time
		return payment.WebhookEvent{}, payment.ErrInvalidSignature
	}

	var n notification
	if err := json.Unmarshal(body, &n); err != nil {
		return payment.WebhookEvent{}, fmt.Errorf("%w: paynet: %w", payment.ErrMalformedWebhook, err)
	}
	if n.Payment.ID == "" || n.Payment.Currency != currencyMDL || n.Payment.Amount <= 0 {
		return payment.WebhookEvent{}, fmt.Errorf("%w: paynet: bad payment fields", payment.ErrMalformedWebhook)
	}
	var status payment.Status
	switch n.EventType {
	case eventPaid:
		status = payment.StatusSucceeded
	case eventCanceled:
		status = payment.StatusFailed
	default:
		return payment.WebhookEvent{}, fmt.Errorf("%w: paynet: event %q", payment.ErrMalformedWebhook, n.EventType)
	}
	return payment.WebhookEvent{Provider: payment.Paynet, ProviderRef: n.Payment.ID, OrderID: n.Payment.ExternalID,
		Status: status, Amount: money.Money{Amount: n.Payment.Amount, Currency: money.MDL}}, nil
}
