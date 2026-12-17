package money

import (
	"context"
	"errors"
	"fmt"
	"math"
)

// Rates converts an amount to EUR, the currency everything is displayed and compared in.
// Converter implements it by asking for the live BNM rates (exchange.go), SnapshotRates with the
// last ones it was given (snapshot.go), FixedRates with rates that never change (tests, seed).
type Rates interface {
	ToEUR(ctx context.Context, m Money) (Money, error)
}

// Rate is the value of one unit of a currency in another, as the fraction Num/Den, so
// conversion stays in integers. In FixedRates the other currency is EUR; in ExchangeRates it is
// MDL (BNM quotes everything in lei).
type Rate struct {
	Num, Den int64
}

// FixedRates converts with rates that never change.
type FixedRates map[Currency]Rate

// ErrTooLarge is returned when an amount is too large to convert.
var ErrTooLarge = errors.New("money: amount too large to convert")

// PlaceholderRates are rough fixed rates for development and tests:
// 1 USD = 0.92 EUR, 1 EUR = 19.50 MDL.
func PlaceholderRates() FixedRates {
	return FixedRates{
		EUR: {Num: 1, Den: 1},
		USD: {Num: 92, Den: 100},
		MDL: {Num: 10, Den: 195},
	}
}

// ToEUR converts m to EUR, rounded half up to the cent. Negative amounts are rounded the same
// way as positive ones (away from zero at exactly half).
func (r FixedRates) ToEUR(_ context.Context, m Money) (Money, error) {
	rate, ok := r[m.Currency]
	if !ok || rate.Den <= 0 {
		return Money{}, fmt.Errorf("%w %q", ErrUnknownCurrency, m.Currency)
	}
	amount := m.Amount
	negative := amount < 0
	if negative {
		amount = -amount
	}
	if rate.Num != 0 && amount > (math.MaxInt64-rate.Den/2)/rate.Num {
		return Money{}, fmt.Errorf("%w: %s", ErrTooLarge, m)
	}
	eur := (amount*rate.Num + rate.Den/2) / rate.Den
	if negative {
		eur = -eur
	}
	return Money{Amount: eur, Currency: EUR}, nil
}
