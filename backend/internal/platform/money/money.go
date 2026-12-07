// Package money is the shared value type for prices and bids: an integer amount in minor units
// (cents, bani) plus an ISO 4217 currency code. Never a float, so sums and comparisons are exact.
package money

import (
	"errors"
	"fmt"
	"strings"
)

// Currency is an ISO 4217 code. Only the currencies listings may use are valid.
type Currency string

const (
	EUR Currency = "EUR" // the default
	USD Currency = "USD"
	MDL Currency = "MDL"
)

// Default is the currency used when none is given.
const Default = EUR

// minorPerMajor is how many minor units make one unit. It is 100 for all three currencies.
const minorPerMajor = 100

var (
	ErrUnknownCurrency  = errors.New("money: unknown currency")
	ErrCurrencyMismatch = errors.New("money: different currencies")
)

// Valid reports whether c is one of EUR, USD, MDL.
func (c Currency) Valid() bool {
	switch c {
	case EUR, USD, MDL:
		return true
	}
	return false
}

// ParseCurrency accepts a code in any case with surrounding spaces ("eur", " MDL ").
// An empty string gives Default.
func ParseCurrency(s string) (Currency, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Default, nil
	}
	c := Currency(strings.ToUpper(s))
	if !c.Valid() {
		return "", fmt.Errorf("%w %q", ErrUnknownCurrency, s)
	}
	return c, nil
}

// Money is an amount in minor units of Currency: Money{Amount: 1250000, Currency: EUR} is
// €12,500.00. The zero value has no currency and is not valid; build values with New.
type Money struct {
	Amount   int64
	Currency Currency
}

// New returns amount minor units of c, or ErrUnknownCurrency.
func New(amount int64, c Currency) (Money, error) {
	if !c.Valid() {
		return Money{}, fmt.Errorf("%w %q", ErrUnknownCurrency, c)
	}
	return Money{Amount: amount, Currency: c}, nil
}

// Cmp compares two amounts of the same currency: -1 if m < o, 0 if equal, +1 if m > o.
// Amounts in different currencies can't be compared without a rate: ErrCurrencyMismatch.
func (m Money) Cmp(o Money) (int, error) {
	if m.Currency != o.Currency {
		return 0, fmt.Errorf("%w: %s and %s", ErrCurrencyMismatch, m.Currency, o.Currency)
	}
	switch {
	case m.Amount < o.Amount:
		return -1, nil
	case m.Amount > o.Amount:
		return 1, nil
	}
	return 0, nil
}

// String formats for logs and errors, e.g. "12500.00 EUR". Display formatting (€12,500,
// ≈ lei) is the frontend's job (Intl.NumberFormat).
func (m Money) String() string {
	sign, amount := "", m.Amount
	if amount < 0 {
		sign = "-"
		amount = -amount // note: math.MinInt64 stays negative; no price comes near it
	}
	return fmt.Sprintf("%s%d.%02d %s", sign, amount/minorPerMajor, amount%minorPerMajor, m.Currency)
}
