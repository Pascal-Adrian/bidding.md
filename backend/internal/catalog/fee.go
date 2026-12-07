package catalog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Strategy pattern: how the platform's sale fee is calculated, per category.
//
//   - Strategy: FeeStrategy, one method that turns a sale price into a fee.
//   - ConcreteStrategies: PercentFee (a share of the price, with a minimum and a cap) and
//     FlatFee (the same amount whatever the price).
//   - Context: FeeSchedule picks the strategy for a category, and Service.SaleFee uses it.
//     Neither knows how any fee is calculated.
//
// Categories get a strategy in the schedule, not in code: changing the cars fee or adding a
// category with a different rule is a new schedule entry, not a new branch in a switch.

// FeeStrategy calculates the platform's fee on a sale price. Fees are charged in EUR, so
// price must be in EUR: USD and MDL listings are converted first (exchange-rate service,
// planned). The fee is in EUR minor units too.
type FeeStrategy interface {
	Fee(price money.Money) (money.Money, error)
}

// ErrInvalidPrice is returned for a negative price or one too large to calculate with.
var ErrInvalidPrice = errors.New("catalog: invalid price for a fee")

// ErrInvalidRate is returned by a PercentFee whose rate isn't between 0 and 100 %.
var ErrInvalidRate = errors.New("catalog: fee rate must be 0 to 10000 basis points")

// basisPoints is 100 %: a rate of 300 basis points is 3 %.
const basisPoints = 10_000

// PercentFee is a share of the price, at least Min and at most Max (EUR minor units;
// Max 0 = no cap). Rates are in basis points so the maths stays in integers.
type PercentFee struct {
	BasisPoints int64
	Min, Max    int64
}

func (f PercentFee) Fee(price money.Money) (money.Money, error) {
	if err := checkFeePrice(price); err != nil {
		return money.Money{}, err
	}
	if f.BasisPoints < 0 || f.BasisPoints > basisPoints {
		return money.Money{}, fmt.Errorf("%w: %d basis points", ErrInvalidRate, f.BasisPoints)
	}
	// price × rate + rounding must fit in an int64.
	if f.BasisPoints > 0 && price.Amount > (math.MaxInt64-basisPoints/2)/f.BasisPoints {
		return money.Money{}, fmt.Errorf("%w: %s is too large", ErrInvalidPrice, price)
	}
	fee := (price.Amount*f.BasisPoints + basisPoints/2) / basisPoints // rounded half up, to the cent
	fee = max(fee, f.Min)
	if f.Max > 0 {
		fee = min(fee, f.Max)
	}
	return money.Money{Amount: fee, Currency: money.EUR}, nil
}

// FlatFee is the same fee whatever the price (EUR minor units).
type FlatFee struct {
	Amount int64
}

func (f FlatFee) Fee(price money.Money) (money.Money, error) {
	if err := checkFeePrice(price); err != nil {
		return money.Money{}, err
	}
	return money.Money{Amount: f.Amount, Currency: money.EUR}, nil
}

func checkFeePrice(price money.Money) error {
	if price.Currency != money.EUR {
		return fmt.Errorf("%w: fees are calculated on EUR prices, got %s", money.ErrCurrencyMismatch, price.Currency)
	}
	if price.Amount < 0 {
		return fmt.Errorf("%w: %s is negative", ErrInvalidPrice, price)
	}
	return nil
}

// FeeSchedule maps category slugs to fee strategies. A category without its own entry uses
// its nearest ancestor's (a Sedan uses the Cars fee), and the fallback above that.
type FeeSchedule struct {
	bySlug   map[string]FeeStrategy
	fallback FeeStrategy
}

// NewFeeSchedule returns a schedule. bySlug is copied, so the caller can't change it later.
func NewFeeSchedule(fallback FeeStrategy, bySlug map[string]FeeStrategy) *FeeSchedule {
	return &FeeSchedule{bySlug: maps.Clone(bySlug), fallback: fallback}
}

// DefaultFeeSchedule is the platform's fee schedule. Placeholder amounts until the business
// sets them.
func DefaultFeeSchedule() *FeeSchedule {
	return NewFeeSchedule(
		FlatFee{Amount: 2500}, // €25, anything without its own rule
		map[string]FeeStrategy{
			"cars": PercentFee{BasisPoints: 300, Min: 5000, Max: 50000}, // 3 %, at least €50, at most €500
		},
	)
}

// For returns the strategy for the category with the given id in the tree under root. It
// fails with ErrNotFound if the tree has no such category.
func (s *FeeSchedule) For(root Category, categoryID int32) (FeeStrategy, error) {
	path := pathTo(root, categoryID)
	if path == nil {
		return nil, fmt.Errorf("%w: category %d", ErrNotFound, categoryID)
	}
	for i := len(path) - 1; i >= 0; i-- { // the category itself first, then up to the root
		if strategy, ok := s.bySlug[path[i].Slug()]; ok {
			return strategy, nil
		}
	}
	return s.fallback, nil
}

// pathTo returns the categories from c down to the one with the given id, or nil if it isn't
// under c. Categories don't know their parent, so the path is found from the top.
func pathTo(c Category, id int32) []Category {
	if c.ID() == id {
		return []Category{c}
	}
	for _, child := range c.Children() {
		if rest := pathTo(child, id); rest != nil {
			return append([]Category{c}, rest...)
		}
	}
	return nil
}

// SaleFee returns the platform's fee for selling a listing of the category at priceEUR.
func (s *Service) SaleFee(ctx context.Context, categoryID int32, priceEUR money.Money) (money.Money, error) {
	root, err := s.Categories(ctx)
	if err != nil {
		return money.Money{}, err
	}
	strategy, err := s.fees.For(root, categoryID)
	if err != nil {
		return money.Money{}, err
	}
	return strategy.Fee(priceEUR)
}
