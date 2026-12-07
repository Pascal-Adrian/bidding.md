package money

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestFixedRatesToEUR(t *testing.T) {
	rates := PlaceholderRates()
	tests := []struct {
		name    string
		in      Money
		want    int64
		wantErr error
	}{
		{"EUR unchanged", Money{1_460_000, EUR}, 1_460_000, nil},
		{"USD", Money{1_000_000, USD}, 920_000, nil},    // $10,000 → €9,200
		{"MDL", Money{28_470_000, MDL}, 1_460_000, nil}, // 284,700 lei → €14,600
		{"MDL rounds up", Money{30, MDL}, 2, nil},       // 0.30 lei = 1.54 cents → 2
		{"MDL rounds down", Money{29, MDL}, 1, nil},     // 0.29 lei = 1.49 cents → 1
		{"zero", Money{0, USD}, 0, nil},
		{"negative", Money{-1_000_000, USD}, -920_000, nil},
		{"unknown currency", Money{100, "GBP"}, 0, ErrUnknownCurrency},
		{"too large", Money{math.MaxInt64 / 10, USD}, 0, ErrTooLarge},
	}
	for _, tt := range tests {
		got, err := rates.ToEUR(context.Background(), tt.in)
		if tt.wantErr != nil {
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("%s: error = %v, want %v", tt.name, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got != (Money{tt.want, EUR}) {
			t.Errorf("%s: ToEUR(%v) = %v, %v; want %d EUR minor", tt.name, tt.in, got, err, tt.want)
		}
	}
}
