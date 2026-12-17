package money

import (
	"context"
	"testing"
)

// TestSnapshotRates: placeholder rates until the first Set, then the rates it was last given.
func TestSnapshotRates(t *testing.T) {
	var s SnapshotRates
	ctx := context.Background()
	lei := Money{Amount: 19_500_00, Currency: MDL}
	if got, err := s.ToEUR(ctx, lei); err != nil || got != (Money{Amount: 1_000_00, Currency: EUR}) {
		t.Errorf("before Set: %v, %v; want 1000.00 EUR (19.50 lei)", got, err)
	}
	for _, leiPerEUR := range []int64{20, 25} {
		s.Set(ExchangeRates{MDLPer: map[Currency]Rate{EUR: {Num: leiPerEUR, Den: 1}}})
		want := Money{Amount: 1_000_00, Currency: EUR}
		if got, err := s.ToEUR(ctx, Money{Amount: leiPerEUR * 1_000_00, Currency: MDL}); err != nil || got != want {
			t.Errorf("at %d lei: %v, %v; want %v", leiPerEUR, got, err, want)
		}
	}
}
