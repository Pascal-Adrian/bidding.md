package money

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

// bnmRates are BNM's official rates of 08.12.2026: 1 EUR = 20.1169 lei, 1 USD = 18.5060 lei.
func bnmRates() ExchangeRates {
	return ExchangeRates{Date: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), MDLPer: map[Currency]Rate{
		EUR: {Num: 201169, Den: 10000}, USD: {Num: 185060, Den: 10000}, MDL: {Num: 1, Den: 1}}}
}

func TestConvert(t *testing.T) {
	tests := []struct {
		name    string
		in      Money
		to      Currency
		want    int64
		wantErr error
	}{
		{"EUR to EUR unchanged", Money{1_460_000, EUR}, EUR, 1_460_000, nil},
		{"EUR to MDL", Money{1_460_000, EUR}, MDL, 29_370_674, nil}, // €14,600 × 20.1169 = 293,706.74 lei
		{"MDL to EUR", Money{29_370_674, MDL}, EUR, 1_460_000, nil}, // and back
		{"USD to EUR", Money{1_000_000, USD}, EUR, 919_923, nil},    // $10,000 × 18.5060 / 20.1169 = €9,199.229…
		{"USD to MDL", Money{1_000_000, USD}, MDL, 18_506_000, nil}, // exact
		{"rounds half up", Money{1, EUR}, MDL, 20, nil},             // 0.01 € = 20.1169 bani → 20
		{"negative rounds away from zero", Money{-1_000_000, USD}, EUR, -919_923, nil},
		{"zero", Money{0, MDL}, EUR, 0, nil},
		{"large price does not overflow", Money{math.MaxInt64 / 100_000, EUR}, EUR, math.MaxInt64 / 100_000, nil},
		{"result too large", Money{math.MaxInt64, EUR}, MDL, 0, ErrTooLarge},
		{"unknown source", Money{100, "GBP"}, EUR, 0, ErrUnknownCurrency},
		{"unknown target", Money{100, EUR}, "GBP", 0, ErrUnknownCurrency},
	}
	r := bnmRates()
	for _, tt := range tests {
		got, err := r.Convert(tt.in, tt.to)
		if tt.wantErr != nil {
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("%s: error = %v, want %v", tt.name, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got.Amount != tt.want || got.Currency != tt.to {
			t.Errorf("%s: Convert = %v, %v; want %d %s", tt.name, got, err, tt.want, tt.to)
		}
	}
}

func TestConvertMissingRate(t *testing.T) {
	r := ExchangeRates{MDLPer: map[Currency]Rate{EUR: {Num: 201169, Den: 10000}, USD: {Num: 0, Den: 1}}}
	if _, err := r.Convert(Money{100, USD}, EUR); !errors.Is(err, ErrNoRate) {
		t.Errorf("zero USD rate: %v, want ErrNoRate", err)
	}
	delete(r.MDLPer, EUR)
	if _, err := r.Convert(Money{100, MDL}, EUR); !errors.Is(err, ErrNoRate) {
		t.Errorf("missing EUR rate: %v, want ErrNoRate", err)
	}
}

func TestDisplay(t *testing.T) {
	tests := []struct {
		name     string
		in       Money
		wantEUR  int64
		wantLeiR int64 // MDLApprox in bani
	}{
		{"EUR price", Money{1_460_000, EUR}, 1_460_000, 29_370_000},        // 293,706.74 lei → 293,700
		{"rounds up at 50 lei", Money{2_485_000, MDL}, 123_528, 2_490_000}, // 24,850 lei → 24,900
		{"rounds down below 50 lei", Money{2_484_999, MDL}, 123_528, 2_480_000},
		{"USD price", Money{1_000_000, USD}, 919_923, 18_510_000}, // 185,060 lei → 185,100
	}
	r := bnmRates()
	for _, tt := range tests {
		d, err := r.Display(tt.in)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if d.Price != tt.in || d.EUR != (Money{tt.wantEUR, EUR}) || d.MDLApprox != (Money{tt.wantLeiR, MDL}) || !d.RatesDate.Equal(r.Date) {
			t.Errorf("%s: Display = %+v; want EUR %d, MDL ≈ %d", tt.name, d, tt.wantEUR, tt.wantLeiR)
		}
	}
}

// stubProvider returns fixed rates or a fixed error, and counts calls.
type stubProvider struct {
	rates ExchangeRates
	err   error
	calls int
}

func (s *stubProvider) Latest(context.Context) (ExchangeRates, error) {
	s.calls++
	return s.rates, s.err
}

func TestConverter(t *testing.T) {
	c := NewConverter(&stubProvider{rates: bnmRates()})
	eur, err := c.ToEUR(context.Background(), Money{29_370_674, MDL})
	if err != nil || eur != (Money{1_460_000, EUR}) {
		t.Errorf("ToEUR = %v, %v", eur, err)
	}
	d, err := c.Display(context.Background(), Money{1_460_000, EUR})
	if err != nil || d.MDLApprox.Amount != 29_370_000 {
		t.Errorf("Display = %+v, %v", d, err)
	}

	lei, err := c.Convert(context.Background(), Money{5000, EUR}, MDL)
	if err != nil || lei != (Money{100_585, MDL}) { // €50 × 20.1169
		t.Errorf("Convert = %v, %v", lei, err)
	}

	down := errors.New("bnm down")
	c = NewConverter(&stubProvider{err: down})
	if _, err := c.ToEUR(context.Background(), Money{100, USD}); !errors.Is(err, down) {
		t.Errorf("ToEUR with failing provider: %v", err)
	}
}
