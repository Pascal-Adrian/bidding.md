package money

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"
)

// ExchangeRates are official rates for one day, quoted the way BNM quotes them: how many lei
// one unit of each currency is worth. MDL itself is always present as 1/1.
type ExchangeRates struct {
	Date   time.Time         // the day the rates are for (midnight UTC of that calendar date)
	MDLPer map[Currency]Rate // EUR, USD, MDL
}

// RateProvider gives the current official exchange rates (the Adapter pattern's Target for the
// BNM service, and the Subject of the caching Proxy).
type RateProvider interface {
	Latest(ctx context.Context) (ExchangeRates, error)
}

// ErrNoRate means the rates have no entry (or an unusable one) for a currency.
var ErrNoRate = errors.New("money: no exchange rate for currency")

// mdlRound is what approximate lei amounts are rounded to: 100 lei, in bani.
const mdlRound = 100 * minorPerMajor

// rate returns the rate for c, checked.
func (r ExchangeRates) rate(c Currency) (Rate, error) {
	if c == MDL {
		return Rate{Num: 1, Den: 1}, nil
	}
	rt, ok := r.MDLPer[c]
	if !ok || rt.Num <= 0 || rt.Den <= 0 {
		return Rate{}, fmt.Errorf("%w %q", ErrNoRate, c)
	}
	return rt, nil
}

// Convert converts m into currency to through MDL, exactly, rounded half away from zero to the
// minor unit: amount × (lei per unit of from) ÷ (lei per unit of to). The maths runs in big
// integers, because amount × rate numerators can pass the int64 range for large prices.
func (r ExchangeRates) Convert(m Money, to Currency) (Money, error) {
	if !m.Currency.Valid() {
		return Money{}, fmt.Errorf("%w %q", ErrUnknownCurrency, m.Currency)
	}
	if !to.Valid() {
		return Money{}, fmt.Errorf("%w %q", ErrUnknownCurrency, to)
	}
	from, err := r.rate(m.Currency)
	if err != nil {
		return Money{}, err
	}
	target, err := r.rate(to)
	if err != nil {
		return Money{}, err
	}
	// m.Amount × from.Num × target.Den / (from.Den × target.Num)
	num := new(big.Int).SetInt64(m.Amount)
	num.Mul(num, big.NewInt(from.Num)).Mul(num, big.NewInt(target.Den))
	den := new(big.Int).Mul(big.NewInt(from.Den), big.NewInt(target.Num))
	out, ok := divRound(num, den, 1)
	if !ok {
		return Money{}, fmt.Errorf("%w: %s", ErrTooLarge, m)
	}
	return Money{Amount: out, Currency: to}, nil
}

// divRound returns num/den rounded half away from zero to a multiple of step, and whether
// the result fits in an int64. den and step are positive.
func divRound(num, den *big.Int, step int64) (int64, bool) {
	d := new(big.Int).Mul(den, big.NewInt(step))
	neg := num.Sign() < 0
	abs := new(big.Int).Abs(num)
	// (2·|num| + d) / (2·d) is |num|/d rounded half up.
	q := new(big.Int).Lsh(abs, 1)
	q.Add(q, d).Quo(q, new(big.Int).Lsh(d, 1))
	q.Mul(q, big.NewInt(step))
	if neg {
		q.Neg(q)
	}
	if !q.IsInt64() {
		return 0, false
	}
	return q.Int64(), true
}

// Display is a price as the web app shows it: in EUR, with the approximate lei amount next to
// it ("€14,600 ≈ 293,700 lei").
type Display struct {
	Price     Money     // as the seller set it
	EUR       Money     // exact to the cent
	MDLApprox Money     // rounded to 100 lei
	RatesDate time.Time // which day's official rates were used
}

// Display converts m for showing: exact EUR and lei rounded half up to 100 lei.
func (r ExchangeRates) Display(m Money) (Display, error) {
	eur, err := r.Convert(m, EUR)
	if err != nil {
		return Display{}, err
	}
	lei, err := r.Convert(m, MDL)
	if err != nil {
		return Display{}, err
	}
	approx, ok := divRound(big.NewInt(lei.Amount), big.NewInt(1), mdlRound)
	if !ok {
		return Display{}, fmt.Errorf("%w: %s", ErrTooLarge, m)
	}
	return Display{Price: m, EUR: eur, MDLApprox: Money{Amount: approx, Currency: MDL}, RatesDate: r.Date}, nil
}

// Converter is the conversion helper over a RateProvider (in production the caching proxy in
// front of BNM). It implements Rates, so it can replace FixedRates where EUR amounts are needed.
type Converter struct {
	rates RateProvider
}

// NewConverter returns a converter that asks rates for each conversion.
func NewConverter(rates RateProvider) *Converter {
	return &Converter{rates: rates}
}

var _ Rates = (*Converter)(nil)

// ToEUR converts m to EUR with the current official rates.
func (c *Converter) ToEUR(ctx context.Context, m Money) (Money, error) {
	r, err := c.rates.Latest(ctx)
	if err != nil {
		return Money{}, err
	}
	return r.Convert(m, EUR)
}

// Convert converts m into currency to with the current official rates.
func (c *Converter) Convert(ctx context.Context, m Money, to Currency) (Money, error) {
	r, err := c.rates.Latest(ctx)
	if err != nil {
		return Money{}, err
	}
	return r.Convert(m, to)
}

// Display converts m for showing (EUR + approximate lei) with the current official rates.
func (c *Converter) Display(ctx context.Context, m Money) (Display, error) {
	r, err := c.rates.Latest(ctx)
	if err != nil {
		return Display{}, err
	}
	return r.Display(m)
}
