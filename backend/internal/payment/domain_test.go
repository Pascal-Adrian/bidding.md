package payment

import (
	"errors"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

func TestChargeRequestValidate(t *testing.T) {
	eur := func(minor int64) money.Money { return money.Money{Amount: minor, Currency: money.EUR} }
	tests := []struct {
		name string
		req  ChargeRequest
		ok   bool
	}{
		{"valid", ChargeRequest{OrderID: "o-1", Amount: eur(100)}, true},
		{"no order", ChargeRequest{OrderID: "  ", Amount: eur(100)}, false},
		{"zero amount", ChargeRequest{OrderID: "o-1", Amount: eur(0)}, false},
		{"negative amount", ChargeRequest{OrderID: "o-1", Amount: eur(-5)}, false},
		{"no currency", ChargeRequest{OrderID: "o-1", Amount: money.Money{Amount: 100}}, false},
	}
	for _, tt := range tests {
		err := tt.req.Validate()
		if tt.ok != (err == nil) || (!tt.ok && !errors.Is(err, ErrInvalidRequest)) {
			t.Errorf("%s: Validate = %v, want ok=%v", tt.name, err, tt.ok)
		}
	}
}

func TestRefundRequestValidate(t *testing.T) {
	tests := []struct {
		name string
		req  RefundRequest
		ok   bool
	}{
		{"valid", RefundRequest{ProviderRef: "maib-1", Amount: money.Money{Amount: 1, Currency: money.MDL}}, true},
		{"no ref", RefundRequest{Amount: money.Money{Amount: 1, Currency: money.MDL}}, false},
		{"zero amount", RefundRequest{ProviderRef: "maib-1", Amount: money.Money{Currency: money.MDL}}, false},
		{"bad currency", RefundRequest{ProviderRef: "maib-1", Amount: money.Money{Amount: 1, Currency: "RON"}}, false},
	}
	for _, tt := range tests {
		err := tt.req.Validate()
		if tt.ok != (err == nil) || (!tt.ok && !errors.Is(err, ErrInvalidRequest)) {
			t.Errorf("%s: Validate = %v, want ok=%v", tt.name, err, tt.ok)
		}
	}
}
