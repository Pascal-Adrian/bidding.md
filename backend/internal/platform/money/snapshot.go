package money

import (
	"context"
	"sync/atomic"
)

// SnapshotRates converts with the last official rates it was given (Set), from memory. Unlike
// Converter it never waits for BNM, so it can be used while a database row is locked (the bid
// limit) and while BNM is down (saving a listing). Until the first Set it uses
// PlaceholderRates. Safe for concurrent use.
type SnapshotRates struct {
	latest atomic.Pointer[ExchangeRates]
}

var _ Rates = (*SnapshotRates)(nil)

// Set replaces the rates. The caller must not change r.MDLPer afterwards.
func (s *SnapshotRates) Set(r ExchangeRates) { s.latest.Store(&r) }

// ToEUR converts m to EUR with the current snapshot.
func (s *SnapshotRates) ToEUR(ctx context.Context, m Money) (Money, error) {
	r := s.latest.Load()
	if r == nil {
		return PlaceholderRates().ToEUR(ctx, m)
	}
	return r.Convert(m, EUR)
}
