// Package bidding owns bids: how much the next bid must be (bid increments, Strategy pattern),
// and later the validation chain, the PlaceBid / RetractBid commands and the bid history.
package bidding

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Strategy pattern: the bid increment, the smallest step a new bid must add to the high bid.
//
//   - Strategy: IncrementStrategy, one method that turns the current high bid into a step.
//   - ConcreteStrategies: TieredIncrement (the step grows with the price, in tiers) and
//     FixedIncrement (the same step at any price).
//   - Context: IncrementSchedule picks the strategy for a category, and MinimumBid uses it.
//     Neither knows how a step is calculated.
//
// Bids are in the listing's currency, so a strategy keeps its amounts per currency: a step is
// a round amount in that currency (€100, $100, 2 000 lei), not a converted €100.

// IncrementStrategy returns the bid increment at the current high bid, in its currency.
type IncrementStrategy interface {
	Increment(current money.Money) (money.Money, error)
}

var (
	// ErrInvalidAmount: a negative amount, or one so large the next bid would overflow.
	ErrInvalidAmount = errors.New("bidding: invalid amount")
	// ErrNoIncrement: the strategy has no amounts for that currency.
	ErrNoIncrement = errors.New("bidding: no bid increment for this currency")
	// ErrInvalidTiers: a tier table that doesn't start at 0, isn't increasing or has a step ≤ 0.
	ErrInvalidTiers = errors.New("bidding: invalid increment tiers")
)

// Tier is one row of a tier table: from a high bid of From (minor units, inclusive) up to the
// next tier's From, the step is Step.
type Tier struct {
	From int64
	Step int64
}

// TieredIncrement is a step that grows with the price. Build it with NewTieredIncrement,
// which checks the tables.
type TieredIncrement struct {
	tiers map[money.Currency][]Tier // per currency, sorted by From, the first one From 0
}

// NewTieredIncrement checks and copies the tier tables: each one starts at 0, has strictly
// increasing From values (given in any order) and steps above 0.
func NewTieredIncrement(tiers map[money.Currency][]Tier) (TieredIncrement, error) {
	out := make(map[money.Currency][]Tier, len(tiers))
	for cur, table := range tiers {
		if !cur.Valid() {
			return TieredIncrement{}, fmt.Errorf("%w: currency %q", ErrInvalidTiers, cur)
		}
		sorted := slices.SortedFunc(slices.Values(table), func(a, b Tier) int { return cmp.Compare(a.From, b.From) })
		if len(sorted) == 0 || sorted[0].From != 0 {
			return TieredIncrement{}, fmt.Errorf("%w: %s must have a tier from 0", ErrInvalidTiers, cur)
		}
		for i, t := range sorted {
			if t.Step <= 0 || (i > 0 && t.From == sorted[i-1].From) {
				return TieredIncrement{}, fmt.Errorf("%w: %s tier from %d", ErrInvalidTiers, cur, t.From)
			}
		}
		out[cur] = sorted
	}
	return TieredIncrement{tiers: out}, nil
}

// Increment returns the step of the highest tier whose From is at most current: at exactly a
// tier's From, that tier's step applies.
func (s TieredIncrement) Increment(current money.Money) (money.Money, error) {
	if current.Amount < 0 {
		return money.Money{}, fmt.Errorf("%w: %s is negative", ErrInvalidAmount, current)
	}
	table, ok := s.tiers[current.Currency]
	if !ok {
		return money.Money{}, fmt.Errorf("%w: %s", ErrNoIncrement, current.Currency)
	}
	step := table[0].Step // From 0: every non-negative amount is in it
	for _, t := range table[1:] {
		if current.Amount < t.From {
			break
		}
		step = t.Step
	}
	return money.Money{Amount: step, Currency: current.Currency}, nil
}

// FixedIncrement is the same step at any price, per currency (minor units).
type FixedIncrement struct {
	Steps map[money.Currency]int64
}

func (s FixedIncrement) Increment(current money.Money) (money.Money, error) {
	if current.Amount < 0 {
		return money.Money{}, fmt.Errorf("%w: %s is negative", ErrInvalidAmount, current)
	}
	step, ok := s.Steps[current.Currency]
	if !ok || step <= 0 {
		return money.Money{}, fmt.Errorf("%w: %s", ErrNoIncrement, current.Currency)
	}
	return money.Money{Amount: step, Currency: current.Currency}, nil
}

// IncrementSchedule maps category slugs to increment strategies. A category without its own
// entry uses its nearest ancestor's (a Sedan uses the Cars increments), and the fallback above
// that. It takes the category's slug path, so bidding needs no access to catalog's tree.
type IncrementSchedule struct {
	bySlug   map[string]IncrementStrategy
	fallback IncrementStrategy
}

// NewIncrementSchedule returns a schedule. bySlug is copied, so the caller can't change it.
func NewIncrementSchedule(fallback IncrementStrategy, bySlug map[string]IncrementStrategy) *IncrementSchedule {
	return &IncrementSchedule{bySlug: maps.Clone(bySlug), fallback: fallback}
}

// DefaultIncrementSchedule is the platform's increments. Placeholder amounts until the business
// sets them; at today's car prices (under €50 000) a bid step is €100, as in docs/design.md.
func DefaultIncrementSchedule() *IncrementSchedule {
	cars, err := NewTieredIncrement(map[money.Currency][]Tier{
		money.EUR: {{From: 0, Step: 100_00}, {From: 50_000_00, Step: 250_00}, {From: 100_000_00, Step: 500_00}},
		money.USD: {{From: 0, Step: 100_00}, {From: 50_000_00, Step: 250_00}, {From: 100_000_00, Step: 500_00}},
		// About 19.5 lei to the euro, rounded to amounts a bidder would type.
		money.MDL: {{From: 0, Step: 2_000_00}, {From: 1_000_000_00, Step: 5_000_00}, {From: 2_000_000_00, Step: 10_000_00}},
	})
	if err != nil {
		panic(err) // the tables above are constants; a mistake is a programming error
	}
	return NewIncrementSchedule(
		// Anything without its own rule (the general marketplace, later): €10 / $10 / 200 lei.
		FixedIncrement{Steps: map[money.Currency]int64{money.EUR: 10_00, money.USD: 10_00, money.MDL: 200_00}},
		map[string]IncrementStrategy{"cars": cars},
	)
}

// For returns the strategy for a category, given its slug path from the root ("vehicles",
// "cars", "sedan"): the deepest slug with its own entry, else the fallback.
func (s *IncrementSchedule) For(categoryPath []string) IncrementStrategy {
	for _, slug := range slices.Backward(categoryPath) { // the category itself first, then up
		if strategy, ok := s.bySlug[slug]; ok {
			return strategy
		}
	}
	return s.fallback
}

// MinimumBid is the smallest bid the auction accepts now: the start price before the first bid,
// then the high bid plus the strategy's increment. start and high are in the listing's
// currency; high is ignored while hasBids is false.
func MinimumBid(s IncrementStrategy, start, high money.Money, hasBids bool) (money.Money, error) {
	if !hasBids {
		if start.Amount <= 0 {
			return money.Money{}, fmt.Errorf("%w: start price %s", ErrInvalidAmount, start)
		}
		return start, nil
	}
	step, err := s.Increment(high)
	if err != nil {
		return money.Money{}, err
	}
	if high.Amount > math.MaxInt64-step.Amount {
		return money.Money{}, fmt.Errorf("%w: %s is too large", ErrInvalidAmount, high)
	}
	return money.Money{Amount: high.Amount + step.Amount, Currency: high.Currency}, nil
}
