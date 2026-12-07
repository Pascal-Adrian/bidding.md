package money

import (
	"errors"
	"testing"
)

func TestParseCurrency(t *testing.T) {
	tests := []struct {
		in      string
		want    Currency
		wantErr bool
	}{
		{in: "EUR", want: EUR},
		{in: "usd", want: USD},
		{in: " MDL ", want: MDL},
		{in: "", want: EUR}, // default
		{in: "RON", wantErr: true},
		{in: "EURO", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseCurrency(tt.in)
			if tt.wantErr {
				if !errors.Is(err, ErrUnknownCurrency) {
					t.Errorf("ParseCurrency(%q) error = %v, want ErrUnknownCurrency", tt.in, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("ParseCurrency(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
			}
		})
	}
}

func TestNew(t *testing.T) {
	m, err := New(1250000, EUR)
	if err != nil || m != (Money{Amount: 1250000, Currency: EUR}) {
		t.Errorf("New(1250000, EUR) = %v, %v", m, err)
	}
	for _, c := range []Currency{"", "eur", "GBP"} {
		if _, err := New(100, c); !errors.Is(err, ErrUnknownCurrency) {
			t.Errorf("New(100, %q) error = %v, want ErrUnknownCurrency", c, err)
		}
	}
}

func TestCmp(t *testing.T) {
	eur := func(a int64) Money { return Money{Amount: a, Currency: EUR} }
	tests := []struct {
		name string
		a, b Money
		want int
	}{
		{name: "less", a: eur(100), b: eur(101), want: -1},
		{name: "equal", a: eur(100), b: eur(100), want: 0},
		{name: "greater", a: eur(250), b: eur(100), want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := tt.a.Cmp(tt.b); err != nil || got != tt.want {
				t.Errorf("%v.Cmp(%v) = %d, %v; want %d", tt.a, tt.b, got, err, tt.want)
			}
		})
	}

	if _, err := eur(100).Cmp(Money{Amount: 100, Currency: MDL}); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("EUR vs MDL error = %v, want ErrCurrencyMismatch", err)
	}
}

func TestString(t *testing.T) {
	tests := []struct {
		m    Money
		want string
	}{
		{Money{Amount: 1250000, Currency: EUR}, "12500.00 EUR"},
		{Money{Amount: 5, Currency: MDL}, "0.05 MDL"},
		{Money{Amount: 0, Currency: USD}, "0.00 USD"},
		{Money{Amount: -1999, Currency: EUR}, "-19.99 EUR"},
	}
	for _, tt := range tests {
		if got := tt.m.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
	}
}
