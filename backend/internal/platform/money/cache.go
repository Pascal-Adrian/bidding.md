package money

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"
)

// Defaults for CachedRates.
const (
	DefaultRatesTTL = time.Hour // BNM sets one rate per day; an hour notices the new one soon enough
	// DefaultMaxStale is how long old rates are still served while the provider fails: long
	// enough to ride out a BNM outage over a weekend, short enough that prices don't drift far.
	DefaultMaxStale = 72 * time.Hour
	// DefaultRetryAfter is the pause between attempts while the provider fails, so an outage
	// costs one slow request a minute instead of one per page view.
	DefaultRetryAfter = time.Minute
)

// ErrRatesUnavailable wraps the provider's error when CachedRates has nothing usable to answer.
var ErrRatesUnavailable = errors.New("money: exchange rates unavailable")

// CachedRates is a caching Proxy in front of a RateProvider (the Real Subject, in production
// the BNM adapter). It implements RateProvider too, so callers can't tell it from the real one.
// It answers from memory for TTL after a successful fetch, fetches once for any number of
// callers that miss at the same time, and while the provider fails keeps serving the last good
// rates for up to MaxStale, trying again at most every RetryAfter.
//
// It is safe for concurrent use. A fetch holds the lock, so callers that miss wait for it
// instead of each calling the provider; the provider's own timeout bounds that wait.
type CachedRates struct {
	upstream   RateProvider
	ttl        time.Duration
	maxStale   time.Duration
	retryAfter time.Duration
	now        func() time.Time // time.Now; tests replace it

	mu        sync.Mutex
	cached    ExchangeRates
	have      bool
	fetchedAt time.Time // of cached
	retryAt   time.Time // after a failed fetch: don't call upstream again before this
	lastErr   error     // of that failed fetch, returned until retryAt when nothing is cached
}

// NewCachedRates puts a cache with the given TTL in front of upstream, with DefaultMaxStale
// and DefaultRetryAfter.
func NewCachedRates(upstream RateProvider, ttl time.Duration) *CachedRates {
	return &CachedRates{upstream: upstream, ttl: ttl, maxStale: DefaultMaxStale,
		retryAfter: DefaultRetryAfter, now: time.Now}
}

var _ RateProvider = (*CachedRates)(nil)

// Latest returns cached rates while they are fresh, otherwise asks the provider.
func (c *CachedRates) Latest(ctx context.Context) (ExchangeRates, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	age := now.Sub(c.fetchedAt)
	if c.have && age < c.ttl {
		return c.copy(), nil
	}
	if now.Before(c.retryAt) { // provider failed a moment ago: don't hammer it
		if c.have && age < c.maxStale {
			return c.copy(), nil
		}
		return ExchangeRates{}, fmt.Errorf("%w: %w", ErrRatesUnavailable, c.lastErr)
	}

	fresh, err := c.upstream.Latest(ctx)
	if err == nil {
		c.cached, c.have, c.fetchedAt, c.retryAt, c.lastErr = fresh, true, now, time.Time{}, nil
		return c.copy(), nil
	}
	if ctx.Err() == nil { // the provider failed, not this caller giving up: pause before retrying
		c.retryAt, c.lastErr = now.Add(c.retryAfter), err
	}
	if c.have && age < c.maxStale {
		return c.copy(), nil // stale but usable: better than no prices at all
	}
	return ExchangeRates{}, fmt.Errorf("%w: %w", ErrRatesUnavailable, err)
}

// copy returns the cached rates with their own map, so a caller can't change the cache.
func (c *CachedRates) copy() ExchangeRates {
	return ExchangeRates{Date: c.cached.Date, MDLPer: maps.Clone(c.cached.MDLPer)}
}
