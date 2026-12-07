package catalog

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

func TestFeeStrategies(t *testing.T) {
	cars := PercentFee{BasisPoints: 300, Min: 5000, Max: 50000} // 3 %, €50–€500
	const maxFor300 = (math.MaxInt64 - 5000) / 300              // price × 300 + 5000 still fits in an int64
	tests := []struct {
		name     string
		strategy FeeStrategy
		price    money.Money
		want     int64
		wantErr  error
	}{
		{"percent", cars, eur(1_000_000), 30_000, nil},                            // €10,000 → €300
		{"percent minimum", cars, eur(100_000), 5000, nil},                        // €1,000 → 3 % is €30, minimum €50
		{"percent cap", cars, eur(5_000_000), 50_000, nil},                        // €50,000 → 3 % is €1,500, cap €500
		{"percent rounds half up", PercentFee{BasisPoints: 300}, eur(50), 2, nil}, // 1.5 cents → 2
		{"percent rounds down", PercentFee{BasisPoints: 300}, eur(49), 1, nil},    // 1.47 cents → 1
		{"percent without cap", PercentFee{BasisPoints: 300}, eur(10_000_000), 300_000, nil},
		{"percent of zero", PercentFee{BasisPoints: 300}, eur(0), 0, nil},
		{"flat", FlatFee{Amount: 2500}, eur(1_000_000), 2500, nil},
		{"flat on a cheap item", FlatFee{Amount: 2500}, eur(100), 2500, nil},
		{"not EUR", cars, money.Money{Amount: 1_000_000, Currency: money.MDL}, 0, money.ErrCurrencyMismatch},
		{"flat not EUR", FlatFee{Amount: 2500}, money.Money{Amount: 1, Currency: money.USD}, 0, money.ErrCurrencyMismatch},
		{"negative", cars, eur(-1), 0, ErrInvalidPrice},
		{"largest price that fits", PercentFee{BasisPoints: 300}, eur(maxFor300), (maxFor300*300 + 5000) / 10_000, nil},
		{"would overflow", cars, eur(maxFor300 + 1), 0, ErrInvalidPrice},
		{"rate over 100 %", PercentFee{BasisPoints: 20_000}, eur(1000), 0, ErrInvalidRate},
		{"negative rate", PercentFee{BasisPoints: -1}, eur(1000), 0, ErrInvalidRate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fee, err := tt.strategy.Fee(tt.price)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil || fee != eur(tt.want) {
				t.Errorf("Fee(%v) = %v, %v; want %v", tt.price, fee, err, eur(tt.want))
			}
		})
	}
}

func TestFeeScheduleFor(t *testing.T) {
	root := carTree() // vehicles(1) → cars(2) → sedan(3), suv(4); boats(5)
	sedanRule := FlatFee{Amount: 1}
	schedule := NewFeeSchedule(FlatFee{Amount: 2500}, map[string]FeeStrategy{
		"cars":  PercentFee{BasisPoints: 300},
		"sedan": sedanRule,
	})
	tests := []struct {
		name string
		id   int32
		want FeeStrategy
	}{
		{"own rule wins", 3, sedanRule},
		{"inherits from Cars", 4, PercentFee{BasisPoints: 300}},
		{"the group itself", 2, PercentFee{BasisPoints: 300}},
		{"no rule up the tree: fallback", 5, FlatFee{Amount: 2500}},
		{"above the rule: fallback", 1, FlatFee{Amount: 2500}},
	}
	for _, tt := range tests {
		got, err := schedule.For(root, tt.id)
		if err != nil || got != tt.want {
			t.Errorf("%s: For(%d) = %#v, %v; want %#v", tt.name, tt.id, got, err, tt.want)
		}
	}
	if _, err := schedule.For(root, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("For(unknown) error = %v, want ErrNotFound", err)
	}
}

func TestNewFeeScheduleCopiesMap(t *testing.T) {
	rules := map[string]FeeStrategy{"cars": FlatFee{Amount: 1}}
	schedule := NewFeeSchedule(FlatFee{Amount: 2}, rules)
	rules["cars"] = FlatFee{Amount: 3}
	if got, _ := schedule.For(carTree(), 2); got != (FlatFee{Amount: 1}) {
		t.Errorf("changing the caller's map changed the schedule: %#v", got)
	}
}

// TestSaleFee runs the default schedule through the service, on the seeded category shape.
func TestSaleFee(t *testing.T) {
	repo := fakeRepo{records: []CategoryRecord{
		{ID: 1, Slug: "vehicles", Name: "Vehicles"},
		{ID: 2, ParentID: 1, Slug: "cars", Name: "Cars"},
		{ID: 3, ParentID: 2, Slug: "sedan", Name: "Sedan"},
		{ID: 4, ParentID: 1, Slug: "trucks", Name: "Trucks"},
	}}
	svc := NewService(repo, nil, nil, nil)
	ctx := context.Background()

	if fee, err := svc.SaleFee(ctx, 3, eur(1_200_000)); err != nil || fee != eur(36_000) {
		t.Errorf("sedan at €12,000: fee %v, %v; want €360 (3 %%)", fee, err)
	}
	if fee, err := svc.SaleFee(ctx, 4, eur(1_200_000)); err != nil || fee != eur(2500) {
		t.Errorf("truck: fee %v, %v; want the €25 flat fallback", fee, err)
	}
	if _, err := svc.SaleFee(ctx, 42, eur(1)); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown category: %v, want ErrNotFound", err)
	}
}
