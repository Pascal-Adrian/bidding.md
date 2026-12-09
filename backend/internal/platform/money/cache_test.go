package money

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// clock is a settable time source for the proxy.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newTestCache(p RateProvider) (*CachedRates, *clock) {
	clk := &clock{t: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	c := NewCachedRates(p, time.Hour)
	c.now = clk.now
	return c, clk
}

// TestCachedRatesTTL: the proxy answers from memory within the TTL and asks again after it.
func TestCachedRatesTTL(t *testing.T) {
	up := &stubProvider{rates: bnmRates()}
	c, clk := newTestCache(up)
	ctx := context.Background()

	for range 3 {
		if _, err := c.Latest(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if up.calls != 1 {
		t.Errorf("calls within TTL = %d, want 1", up.calls)
	}
	clk.advance(59 * time.Minute)
	c.Latest(ctx)
	if up.calls != 1 {
		t.Errorf("calls at 59 min = %d, want 1", up.calls)
	}
	clk.advance(time.Minute)
	c.Latest(ctx)
	if up.calls != 2 {
		t.Errorf("calls at 60 min = %d, want 2", up.calls)
	}
}

// TestCachedRatesStaleOnError: while the provider fails, the last good rates are served (up to
// MaxStale), and the provider is asked at most once per RetryAfter.
func TestCachedRatesStaleOnError(t *testing.T) {
	up := &stubProvider{rates: bnmRates()}
	c, clk := newTestCache(up)
	ctx := context.Background()
	c.Latest(ctx) // cached at 10:00

	up.err = errors.New("bnm down")
	clk.advance(2 * time.Hour)
	got, err := c.Latest(ctx)
	if err != nil || got.MDLPer[EUR] != bnmRates().MDLPer[EUR] {
		t.Fatalf("stale answer = %+v, %v; want the cached rates", got, err)
	}
	if up.calls != 2 {
		t.Fatalf("calls = %d, want 2", up.calls)
	}
	clk.advance(30 * time.Second)
	c.Latest(ctx)
	if up.calls != 2 {
		t.Errorf("asked again within RetryAfter: calls = %d", up.calls)
	}
	clk.advance(31 * time.Second)
	c.Latest(ctx)
	if up.calls != 3 {
		t.Errorf("not asked after RetryAfter: calls = %d", up.calls)
	}

	clk.advance(DefaultMaxStale) // too old now
	if _, err := c.Latest(ctx); !errors.Is(err, up.err) {
		t.Errorf("past MaxStale: %v, want the provider's error", err)
	}

	up.err = nil // provider recovers
	clk.advance(DefaultRetryAfter)
	if _, err := c.Latest(ctx); err != nil {
		t.Errorf("after recovery: %v", err)
	}
}

// TestCachedRatesColdFailure: with nothing cached, a failure is an error, and the next callers
// within RetryAfter get it without calling the provider.
func TestCachedRatesColdFailure(t *testing.T) {
	up := &stubProvider{err: errors.New("bnm down")}
	c, clk := newTestCache(up)
	for range 3 {
		if _, err := c.Latest(context.Background()); !errors.Is(err, up.err) || !errors.Is(err, ErrRatesUnavailable) {
			t.Fatalf("error = %v, want ErrRatesUnavailable wrapping the provider's", err)
		}
	}
	if up.calls != 1 {
		t.Errorf("calls = %d, want 1", up.calls)
	}
	clk.advance(DefaultRetryAfter)
	c.Latest(context.Background())
	if up.calls != 2 {
		t.Errorf("calls after RetryAfter = %d, want 2", up.calls)
	}
}

// TestCachedRatesCallerCancelled: a caller giving up is not a provider failure; the next
// caller asks again at once.
func TestCachedRatesCallerCancelled(t *testing.T) {
	up := &stubProvider{err: context.Canceled}
	c, _ := newTestCache(up)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Latest(ctx)
	up.err, up.rates = nil, bnmRates()
	if _, err := c.Latest(context.Background()); err != nil || up.calls != 2 {
		t.Errorf("after a cancelled caller: err %v, calls %d; want a new fetch", err, up.calls)
	}
}

// TestCachedRatesCopies: changing a returned map doesn't change the cache.
func TestCachedRatesCopies(t *testing.T) {
	c, _ := newTestCache(&stubProvider{rates: bnmRates()})
	got, _ := c.Latest(context.Background())
	got.MDLPer[EUR] = Rate{Num: 1, Den: 1}
	again, _ := c.Latest(context.Background())
	if again.MDLPer[EUR] != bnmRates().MDLPer[EUR] {
		t.Errorf("cache changed through a returned map: %v", again.MDLPer[EUR])
	}
}

// slowProvider blocks until released and counts calls atomically.
type slowProvider struct {
	release chan struct{}
	calls   atomic.Int32
}

func (s *slowProvider) Latest(context.Context) (ExchangeRates, error) {
	s.calls.Add(1)
	<-s.release
	return bnmRates(), nil
}

// TestCachedRatesOneFetchForConcurrentMisses: many callers missing at once cause one fetch.
func TestCachedRatesOneFetchForConcurrentMisses(t *testing.T) {
	up := &slowProvider{release: make(chan struct{})}
	c := NewCachedRates(up, time.Hour)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := c.Latest(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	time.Sleep(20 * time.Millisecond) // let the goroutines queue on the lock
	close(up.release)
	wg.Wait()
	if n := up.calls.Load(); n != 1 {
		t.Errorf("provider calls = %d, want 1", n)
	}
}
