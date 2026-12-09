package payment_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/maib"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/mia"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/paynet"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// family is one provider as the tests see it: its factory (all the code under test uses),
// plus the mock gateway's Complete, which plays the customer and returns the callback.
type family struct {
	factory  payment.ProviderFactory
	complete func(ref string, paid bool) (http.Header, []byte, error)
	currency money.Currency // one the provider accepts
}

func families(secret []byte) []family {
	m, p, q := maib.NewClient(secret), paynet.NewClient(secret), mia.NewClient(secret)
	return []family{
		{maib.NewFactory(m, secret), m.Complete, money.EUR},
		{paynet.NewFactory(p, secret), p.Complete, money.MDL},
		{mia.NewFactory(q, secret), q.Complete, money.MDL},
	}
}

var secret = []byte("test-merchant-secret")

// charge is client code: it only knows the abstract factory and its products.
func charge(t *testing.T, f payment.ProviderFactory, amount money.Money) payment.Charge {
	t.Helper()
	c, err := f.NewProcessor().Charge(context.Background(), payment.ChargeRequest{
		OrderID: "order-42", Amount: amount, Description: "Featured promotion", ReturnURL: "https://auto.bidding.md/back",
	})
	if err != nil {
		t.Fatalf("Charge: %v", err)
	}
	return c
}

// TestFamilyPaymentFlow: the same client code charges, reads the webhook and refunds with any
// family, and every product of a family agrees with the others.
func TestFamilyPaymentFlow(t *testing.T) {
	for _, fam := range families(secret) {
		t.Run(string(fam.factory.Provider()), func(t *testing.T) {
			f := fam.factory
			amount := money.Money{Amount: 12550, Currency: fam.currency}
			c := charge(t, f, amount)
			if c.Provider != f.Provider() || c.Status != payment.StatusPending || c.ProviderRef == "" ||
				c.RedirectURL == "" || c.Amount != amount || c.OrderID != "order-42" {
				t.Fatalf("Charge = %+v", c)
			}

			header, body, err := fam.complete(c.ProviderRef, true)
			if err != nil {
				t.Fatalf("complete: %v", err)
			}
			ev, err := f.NewWebhookVerifier().Verify(header, body)
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			want := payment.WebhookEvent{Provider: f.Provider(), ProviderRef: c.ProviderRef, OrderID: "order-42",
				Status: payment.StatusSucceeded, Amount: amount}
			if ev != want {
				t.Errorf("event = %+v, want %+v", ev, want)
			}

			refunder := f.NewRefunder()
			refund := func(minor int64) (payment.Refund, error) {
				return refunder.Refund(context.Background(), payment.RefundRequest{
					ProviderRef: c.ProviderRef, Amount: money.Money{Amount: minor, Currency: fam.currency}})
			}
			r, err := refund(5000)
			if err != nil || r.RefundRef == "" || r.Amount.Amount != 5000 {
				t.Fatalf("partial refund = %+v, %v", r, err)
			}
			if _, err := refund(7551); !errors.Is(err, payment.ErrRefundTooLarge) {
				t.Errorf("refund over the rest: %v, want ErrRefundTooLarge", err)
			}
			if _, err := refund(7550); err != nil {
				t.Errorf("refund of the rest: %v", err)
			}
		})
	}
}

func TestFamilyFailedPayment(t *testing.T) {
	for _, fam := range families(secret) {
		t.Run(string(fam.factory.Provider()), func(t *testing.T) {
			amount := money.Money{Amount: 2500, Currency: fam.currency}
			c := charge(t, fam.factory, amount)
			header, body, err := fam.complete(c.ProviderRef, false)
			if err != nil {
				t.Fatalf("complete: %v", err)
			}
			ev, err := fam.factory.NewWebhookVerifier().Verify(header, body)
			if err != nil || ev.Status != payment.StatusFailed {
				t.Fatalf("event = %+v, %v; want StatusFailed", ev, err)
			}
			_, err = fam.factory.NewRefunder().Refund(context.Background(),
				payment.RefundRequest{ProviderRef: c.ProviderRef, Amount: amount})
			if !errors.Is(err, payment.ErrNotRefundable) {
				t.Errorf("refund of a failed payment: %v, want ErrNotRefundable", err)
			}
			_, err = fam.factory.NewRefunder().Refund(context.Background(),
				payment.RefundRequest{ProviderRef: "nope-1", Amount: amount})
			if !errors.Is(err, payment.ErrUnknownPayment) {
				t.Errorf("refund of an unknown payment: %v, want ErrUnknownPayment", err)
			}
		})
	}
}

// TestWebhookForgeries: a callback signed with another secret, or changed after signing, is
// refused.
func TestWebhookForgeries(t *testing.T) {
	impostors := families([]byte("someone-else"))
	for i, fam := range families(secret) {
		t.Run(string(fam.factory.Provider()), func(t *testing.T) {
			verify := fam.factory.NewWebhookVerifier().Verify

			// The impostor's own gateway signs a real-looking callback with the wrong secret.
			imp := impostors[i]
			c := charge(t, imp.factory, money.Money{Amount: 1000, Currency: imp.currency})
			header, body, err := imp.complete(c.ProviderRef, true)
			if err != nil {
				t.Fatalf("complete: %v", err)
			}
			if _, err := verify(header, body); !errors.Is(err, payment.ErrInvalidSignature) {
				t.Errorf("wrong secret: %v, want ErrInvalidSignature", err)
			}

			c = charge(t, fam.factory, money.Money{Amount: 1000, Currency: fam.currency})
			header, body, err = fam.complete(c.ProviderRef, true)
			if err != nil {
				t.Fatalf("complete: %v", err)
			}
			tampered := bytes.Clone(body)
			for j := range tampered { // change one signed byte: the first "1" (in the ID) becomes "9"
				if tampered[j] == '1' {
					tampered[j] = '9'
					break
				}
			}
			if _, err := verify(header, tampered); err == nil {
				t.Errorf("tampered body accepted")
			}
			if _, err := verify(http.Header{}, []byte("not json")); err == nil {
				t.Errorf("garbage accepted")
			}
		})
	}
}

// TestFamiliesDoNotMix: a callback from one provider is refused by every other provider's
// verifier, even with the same secret. Products only work within their family.
func TestFamiliesDoNotMix(t *testing.T) {
	fams := families(secret)
	for _, from := range fams {
		c := charge(t, from.factory, money.Money{Amount: 1000, Currency: from.currency})
		header, body, err := from.complete(c.ProviderRef, true)
		if err != nil {
			t.Fatalf("complete: %v", err)
		}
		for _, to := range fams {
			if to.factory.Provider() == from.factory.Provider() {
				continue
			}
			if ev, err := to.factory.NewWebhookVerifier().Verify(header, body); err == nil {
				t.Errorf("%s verified a %s callback: %+v", to.factory.Provider(), from.factory.Provider(), ev)
			}
		}
	}
}

func TestChargeCurrencies(t *testing.T) {
	tests := []struct {
		fam      int
		currency money.Currency
		ok       bool
	}{
		{0, money.EUR, true}, {0, money.USD, true}, {0, money.MDL, true}, // MAIB
		{1, money.MDL, true}, {1, money.EUR, false}, {1, money.USD, false}, // Paynet
		{2, money.MDL, true}, {2, money.EUR, false}, // MIA
	}
	fams := families(secret)
	for _, tt := range tests {
		f := fams[tt.fam].factory
		_, err := f.NewProcessor().Charge(context.Background(), payment.ChargeRequest{
			OrderID: "o", Amount: money.Money{Amount: 100, Currency: tt.currency}})
		if tt.ok != (err == nil) || (!tt.ok && !errors.Is(err, payment.ErrUnsupportedCurrency)) {
			t.Errorf("%s %s: err = %v, want ok=%v", f.Provider(), tt.currency, err, tt.ok)
		}
	}
}

// TestProviderFailure: a gateway that fails (here: the request was cancelled) is ErrProvider,
// wrapping the cause.
func TestProviderFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, fam := range families(secret) {
		_, err := fam.factory.NewProcessor().Charge(ctx, payment.ChargeRequest{
			OrderID: "o", Amount: money.Money{Amount: 100, Currency: fam.currency}})
		if !errors.Is(err, payment.ErrProvider) || !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v, want ErrProvider wrapping context.Canceled", fam.factory.Provider(), err)
		}
	}
}

func TestProviders(t *testing.T) {
	ps := payment.NewProviders(families(secret)[0].factory, families(secret)[2].factory)
	f, err := ps.Get(payment.MIA)
	if err != nil || f.Provider() != payment.MIA {
		t.Errorf("Get(mia) = %v, %v", f, err)
	}
	if _, err := ps.Get(payment.Paynet); !errors.Is(err, payment.ErrUnknownProvider) {
		t.Errorf("Get(paynet) = %v, want ErrUnknownProvider", err)
	}
	if got := ps.Names(); len(got) != 2 || got[0] != payment.MAIB || got[1] != payment.MIA {
		t.Errorf("Names = %v", got)
	}
}
