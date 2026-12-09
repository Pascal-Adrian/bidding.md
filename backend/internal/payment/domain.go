// Package payment talks to Moldovan payment providers (MAIB, Paynet, MIA) through one set of
// interfaces. Each provider is a family of three objects that must work together: a Processor
// that starts a charge, a Refunder that returns money, and a WebhookVerifier that checks and
// reads the provider's callbacks. A ProviderFactory (the Abstract Factory pattern) makes the
// three of one family, so code that pays never mixes a MAIB processor with a Paynet verifier.
//
// The families live in subpackages (maib, paynet, mia). Their gateway clients are mocks for
// now: the platform does not process car payments (MVP), only fees later.
package payment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Provider names a payment provider family.
type Provider string

const (
	MAIB   Provider = "maib"   // MAIB e-commerce: card payment page
	Paynet Provider = "paynet" // Paynet: wallet, cards and terminals
	MIA    Provider = "mia"    // MIA instant payments (BNM): pay by QR code from a bank app
)

// Status is where a charge is.
type Status string

const (
	StatusPending   Status = "pending"   // the customer was sent to the provider
	StatusSucceeded Status = "succeeded" // the provider took the money
	StatusFailed    Status = "failed"    // declined, cancelled or expired
)

// ChargeRequest asks a provider to take Amount for one of our orders.
type ChargeRequest struct {
	OrderID     string // our reference; comes back in the webhook
	Amount      money.Money
	Description string // shown to the customer on the provider's page
	ReturnURL   string // where the provider sends the customer back
}

// Validate checks what every provider needs. A provider may refuse more (e.g. a currency).
func (r ChargeRequest) Validate() error {
	switch {
	case strings.TrimSpace(r.OrderID) == "":
		return fmt.Errorf("%w: order ID is required", ErrInvalidRequest)
	case !r.Amount.Currency.Valid():
		return fmt.Errorf("%w: %w %q", ErrInvalidRequest, money.ErrUnknownCurrency, r.Amount.Currency)
	case r.Amount.Amount <= 0:
		return fmt.Errorf("%w: amount must be positive", ErrInvalidRequest)
	}
	return nil
}

// Charge is a started payment. The customer finishes it on RedirectURL (a card page or a QR
// code); the result arrives later as a webhook.
type Charge struct {
	Provider    Provider
	ProviderRef string // the provider's ID for this payment
	OrderID     string
	Amount      money.Money
	Status      Status
	RedirectURL string
}

// RefundRequest returns Amount (all or part) of a succeeded charge.
type RefundRequest struct {
	ProviderRef string
	Amount      money.Money
}

// Validate checks the request before it reaches a provider.
func (r RefundRequest) Validate() error {
	switch {
	case strings.TrimSpace(r.ProviderRef) == "":
		return fmt.Errorf("%w: provider reference is required", ErrInvalidRequest)
	case !r.Amount.Currency.Valid():
		return fmt.Errorf("%w: %w %q", ErrInvalidRequest, money.ErrUnknownCurrency, r.Amount.Currency)
	case r.Amount.Amount <= 0:
		return fmt.Errorf("%w: amount must be positive", ErrInvalidRequest)
	}
	return nil
}

// Refund is a completed refund.
type Refund struct {
	ProviderRef string // the charge
	RefundRef   string // the provider's ID for the refund
	Amount      money.Money
}

// WebhookEvent is a provider callback after it has been verified, in our vocabulary.
type WebhookEvent struct {
	Provider    Provider
	ProviderRef string
	OrderID     string
	Status      Status // StatusSucceeded or StatusFailed
	Amount      money.Money
}

// Processor starts charges (abstract product).
type Processor interface {
	Charge(ctx context.Context, req ChargeRequest) (Charge, error)
}

// Refunder returns money of a succeeded charge (abstract product).
type Refunder interface {
	Refund(ctx context.Context, req RefundRequest) (Refund, error)
}

// WebhookVerifier checks that a callback really comes from the provider (its signature) and
// reads it (abstract product). Pass the request headers and the raw body, unparsed: the
// signature is over the exact bytes.
type WebhookVerifier interface {
	Verify(header http.Header, body []byte) (WebhookEvent, error)
}

// ProviderFactory makes the three products of one provider family (the Abstract Factory).
// The products it returns share the family's gateway client and secret.
type ProviderFactory interface {
	Provider() Provider
	NewProcessor() Processor
	NewRefunder() Refunder
	NewWebhookVerifier() WebhookVerifier
}

var (
	ErrInvalidRequest      = errors.New("payment: invalid request")
	ErrUnsupportedCurrency = errors.New("payment: currency not supported by the provider")
	ErrUnknownProvider     = errors.New("payment: unknown provider")
	ErrUnknownPayment      = errors.New("payment: unknown payment")
	ErrNotRefundable       = errors.New("payment: payment has not succeeded")
	ErrRefundTooLarge      = errors.New("payment: refund larger than what is left of the charge")
	ErrInvalidSignature    = errors.New("payment: webhook signature is invalid")
	ErrMalformedWebhook    = errors.New("payment: webhook cannot be read")
	// ErrProvider means the provider failed or answered something unexpected. Products wrap
	// their gateway errors with it.
	ErrProvider = errors.New("payment: provider failed")
)

// Providers holds one factory per provider; the caller picks a family by name.
type Providers map[Provider]ProviderFactory

// NewProviders indexes the factories by their Provider.
func NewProviders(factories ...ProviderFactory) Providers {
	ps := make(Providers, len(factories))
	for _, f := range factories {
		ps[f.Provider()] = f
	}
	return ps
}

// Get returns the factory for p, or ErrUnknownProvider.
func (ps Providers) Get(p Provider) (ProviderFactory, error) {
	f, ok := ps[p]
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnknownProvider, p)
	}
	return f, nil
}

// Names lists the configured providers, sorted.
func (ps Providers) Names() []Provider {
	names := make([]Provider, 0, len(ps))
	for p := range ps {
		names = append(names, p)
	}
	slices.Sort(names)
	return names
}
