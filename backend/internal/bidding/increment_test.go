package bidding

import (
	"errors"
	"math"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

func eur(amount int64) money.Money { return money.Money{Amount: amount, Currency: money.EUR} }

// TestIncrementStrategies: each concrete strategy on its own, boundaries included.
func TestIncrementStrategies(t *testing.T) {
	tiered, err := NewTieredIncrement(map[money.Currency][]Tier{
		// Given out of order on purpose: NewTieredIncrement sorts them.
		money.EUR: {{From: 1_000_00, Step: 50_00}, {From: 0, Step: 10_00}, {From: 10_000_00, Step: 100_00}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fixed := FixedIncrement{Steps: map[money.Currency]int64{money.EUR: 25_00}}

	tests := []struct {
		name     string
		strategy IncrementStrategy
		current  money.Money
		want     money.Money
		wantErr  error
	}{
		{"tiered: zero", tiered, eur(0), eur(10_00), nil},
		{"tiered: just below a tier", tiered, eur(999_99), eur(10_00), nil},
		{"tiered: exactly at a tier", tiered, eur(1_000_00), eur(50_00), nil},
		{"tiered: inside the middle tier", tiered, eur(5_000_00), eur(50_00), nil},
		{"tiered: top tier", tiered, eur(10_000_00), eur(100_00), nil},
		{"tiered: largest amount", tiered, eur(math.MaxInt64), eur(100_00), nil},
		{"tiered: no table for the currency", tiered, money.Money{Amount: 100, Currency: money.MDL}, money.Money{}, ErrNoIncrement},
		{"tiered: negative", tiered, eur(-1), money.Money{}, ErrInvalidAmount},
		{"fixed: any price", fixed, eur(123_456_00), eur(25_00), nil},
		{"fixed: no step for the currency", fixed, money.Money{Amount: 100, Currency: money.USD}, money.Money{}, ErrNoIncrement},
		{"fixed: negative", fixed, eur(-1), money.Money{}, ErrInvalidAmount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.strategy.Increment(tt.current)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Increment(%s) = %s, want %s", tt.current, got, tt.want)
			}
		})
	}
}

func TestNewTieredIncrementChecksTables(t *testing.T) {
	tests := []struct {
		name  string
		tiers map[money.Currency][]Tier
	}{
		{"empty table", map[money.Currency][]Tier{money.EUR: {}}},
		{"no tier from 0", map[money.Currency][]Tier{money.EUR: {{From: 100, Step: 10}}}},
		{"two tiers from the same amount", map[money.Currency][]Tier{money.EUR: {{0, 10}, {500, 20}, {500, 30}}}},
		{"zero step", map[money.Currency][]Tier{money.EUR: {{0, 0}}}},
		{"negative step", map[money.Currency][]Tier{money.EUR: {{0, 10}, {500, -5}}}},
		{"unknown currency", map[money.Currency][]Tier{"GBP": {{0, 10}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewTieredIncrement(tt.tiers); !errors.Is(err, ErrInvalidTiers) {
				t.Errorf("err = %v, want ErrInvalidTiers", err)
			}
		})
	}
}

// TestNewTieredIncrementCopies: changing the caller's table afterwards changes nothing.
func TestNewTieredIncrementCopies(t *testing.T) {
	table := []Tier{{0, 10}, {1000, 20}}
	s, err := NewTieredIncrement(map[money.Currency][]Tier{money.EUR: table})
	if err != nil {
		t.Fatal(err)
	}
	table[1].Step = 999
	if got, _ := s.Increment(eur(1000)); got != eur(20) {
		t.Errorf("Increment = %s after the caller changed its table, want 0.20 EUR", got)
	}
}

// TestDefaultIncrements: the platform's schedule through For, as the bidding service will use
// it: cars and every body type under it get the tiers (€100 at today's prices), in each
// currency; other categories the fixed fallback.
func TestDefaultIncrements(t *testing.T) {
	schedule := DefaultIncrementSchedule()
	sedan := []string{"vehicles", "cars", "sedan"}
	tests := []struct {
		name    string
		path    []string
		current money.Money
		want    money.Money
	}{
		{"sedan at €12 000", sedan, eur(12_000_00), eur(100_00)},
		{"sedan just below €50 000", sedan, eur(49_999_99), eur(100_00)},
		{"sedan at €50 000", sedan, eur(50_000_00), eur(250_00)},
		{"sedan at €150 000", sedan, eur(150_000_00), eur(500_00)},
		{"cars itself", []string{"vehicles", "cars"}, eur(8_000_00), eur(100_00)},
		{"sedan in USD", sedan, money.Money{Amount: 20_000_00, Currency: money.USD}, money.Money{Amount: 100_00, Currency: money.USD}},
		{"sedan in MDL", sedan, money.Money{Amount: 200_000_00, Currency: money.MDL}, money.Money{Amount: 2_000_00, Currency: money.MDL}},
		{"sedan at 1 000 000 lei", sedan, money.Money{Amount: 1_000_000_00, Currency: money.MDL}, money.Money{Amount: 5_000_00, Currency: money.MDL}},
		{"vehicles: fallback", []string{"vehicles"}, eur(12_000_00), eur(10_00)},
		{"unknown path: fallback", []string{"furniture", "chairs"}, eur(12_000_00), eur(10_00)},
		{"no path: fallback", nil, money.Money{Amount: 500_00, Currency: money.MDL}, money.Money{Amount: 200_00, Currency: money.MDL}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := schedule.For(tt.path).Increment(tt.current)
			if err != nil || got != tt.want {
				t.Errorf("increment = %s, %v; want %s", got, err, tt.want)
			}
		})
	}
}

// TestIncrementScheduleFor: the deepest slug with its own entry wins; the map is copied.
func TestIncrementScheduleFor(t *testing.T) {
	cars := FixedIncrement{Steps: map[money.Currency]int64{money.EUR: 100}}
	suv := FixedIncrement{Steps: map[money.Currency]int64{money.EUR: 200}}
	fallback := FixedIncrement{Steps: map[money.Currency]int64{money.EUR: 1}}
	bySlug := map[string]IncrementStrategy{"cars": cars, "suv": suv}
	s := NewIncrementSchedule(fallback, bySlug)
	delete(bySlug, "cars") // the schedule keeps its own copy

	tests := []struct {
		path []string
		want int64
	}{
		{[]string{"vehicles", "cars", "suv"}, 200},
		{[]string{"vehicles", "cars", "sedan"}, 100},
		{[]string{"vehicles"}, 1},
	}
	for _, tt := range tests {
		if got, _ := s.For(tt.path).Increment(eur(0)); got.Amount != tt.want {
			t.Errorf("For(%v) step = %d, want %d", tt.path, got.Amount, tt.want)
		}
	}
}

func TestMinimumBid(t *testing.T) {
	cars := DefaultIncrementSchedule().For([]string{"vehicles", "cars"})
	tests := []struct {
		name    string
		start   money.Money
		high    money.Money
		hasBids bool
		want    money.Money
		wantErr error
	}{
		{"first bid: the start price", eur(5_000_00), money.Money{}, false, eur(5_000_00), nil},
		{"after a bid: high + €100", eur(5_000_00), eur(12_000_00), true, eur(12_100_00), nil},
		{"crossing into the next tier", eur(5_000_00), eur(50_000_00), true, eur(50_250_00), nil},
		{"no start price", money.Money{Currency: money.EUR}, money.Money{}, false, money.Money{}, ErrInvalidAmount},
		{"overflow", eur(1), eur(math.MaxInt64 - 1), true, money.Money{}, ErrInvalidAmount},
		{"currency without increments", eur(1), money.Money{Amount: 1, Currency: "GBP"}, true, money.Money{}, ErrNoIncrement},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MinimumBid(cars, tt.start, tt.high, tt.hasBids)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("MinimumBid = %s, want %s", got, tt.want)
			}
		})
	}
}
