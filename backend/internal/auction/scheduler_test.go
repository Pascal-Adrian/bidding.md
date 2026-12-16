package auction

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// The scheduler tests run inside synctest.Test: time.Now, time.Sleep, time.Ticker and
// time.AfterFunc use the bubble's fake clock, which only moves when every goroutine of the
// bubble is blocked. So time.Sleep(7 * 24 * time.Hour) returns at once, timers fire at their
// exact deadline, and synctest.Wait() lets the timer goroutines finish before we look.

// memLifecycle is a Lifecycle over auctions kept in memory. It runs the real states and the
// same advance function as Service, so only storage and locking are faked.
type memLifecycle struct {
	mu            sync.Mutex
	auctions      map[string]*Auction
	bids          map[string]Outcome // the high bid per auction
	events        []eventbus.Event
	createMissing func() error
	failNext      int // the next failNext Advance calls fail, like a database that is down
}

func newMemLifecycle() *memLifecycle {
	return &memLifecycle{auctions: map[string]*Auction{}, bids: map[string]Outcome{}}
}

// add creates a scheduled auction starting after startsIn and lasting lasts (reserve in
// minor units of EUR, 0 = none).
func (m *memLifecycle) add(t *testing.T, id string, startsIn, lasts time.Duration, reserve int64) {
	t.Helper()
	start := time.Now().Add(startsIn)
	a, err := NewScheduled(Details{
		ListingID: "listing-" + id, SellerID: seller, Currency: money.EUR, StartsAt: start, EndsAt: start.Add(lasts),
		Terms: termsOf(money.EUR, reserve, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	a.details.ID = id
	m.mu.Lock()
	defer m.mu.Unlock()
	m.auctions[id] = a
}

// CreateMissing runs the test's hook, if it set one.
func (m *memLifecycle) CreateMissing(context.Context) error {
	if m.createMissing == nil {
		return nil
	}
	return m.createMissing()
}

func (m *memLifecycle) Due(_ context.Context, before time.Time) ([]Due, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var due []Due
	for id, a := range m.auctions {
		var at time.Time
		switch a.State() {
		case StateScheduled:
			at = a.details.StartsAt
		case StateActive, StateExtended:
			at = a.details.EndsAt
		default:
			continue
		}
		if !at.After(before) {
			due = append(due, Due{AuctionID: id, At: at})
		}
	}
	return due, nil
}

func (m *memLifecycle) Advance(_ context.Context, id string) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failNext > 0 {
		m.failNext--
		return time.Time{}, errors.New("database is down")
	}
	a := m.auctions[id]
	next, err := advance(a, time.Now(), func() (Outcome, error) { return m.bids[id], nil })
	m.events = append(m.events, a.TakeEvents()...)
	return next, err
}

// bid places a bid now, as AcceptBid would: the anti-sniping rule, then the bid is stored.
func (m *memLifecycle) bid(t *testing.T, id string, amount int64) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.auctions[id]
	if err := a.OnBid(time.Now()); err != nil {
		t.Fatalf("bid on %s: %v", id, err)
	}
	m.bids[id] = Outcome{HighBidderID: highBidder, HighBid: money.Money{Amount: amount, Currency: money.EUR}}
	m.events = append(m.events, a.TakeEvents()...)
}

// buyNow buys the auction now, as Service.BuyNow would: BuyNow, then Settle.
func (m *memLifecycle) buyNow(t *testing.T, id string) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.auctions[id]
	if err := a.BuyNow(highBidder, time.Now()); err != nil {
		t.Fatalf("buy now %s: %v", id, err)
	}
	if err := a.Settle(time.Now()); err != nil {
		t.Fatal(err)
	}
	m.events = append(m.events, a.TakeEvents()...)
}

func (m *memLifecycle) state(id string) StateName {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.auctions[id].State()
}

// event returns the first recorded event with this name, or nil.
func (m *memLifecycle) event(name string) eventbus.Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.events {
		if e.EventName() == name {
			return e
		}
	}
	return nil
}

func (m *memLifecycle) eventNames() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return eventNames(m.events)
}

// runScheduler starts a scheduler on lc and stops it when the test function returns.
func runScheduler(t *testing.T, lc Lifecycle) *Scheduler {
	s := NewScheduler(lc, DefaultSweepInterval, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	synctest.Wait() // the first sweep has run
	return s
}

// sleepUntil moves the fake clock to at and lets every timer due by then finish.
func sleepUntil(at time.Time) {
	time.Sleep(time.Until(at))
	synctest.Wait()
}

// TestSchedulerEndsAuctions: the auction starts at StartsAt, ends at its (possibly extended)
// end, and the hidden reserve decides how it settles.
func TestSchedulerEndsAuctions(t *testing.T) {
	const reserve = 1_000_000 // €10 000
	type bid struct {
		before time.Duration // how long before the original end
		amount int64
	}
	tests := []struct {
		name      string
		reserve   int64
		bids      []bid
		wantEnd   time.Duration // after the original end
		wantState StateName
		wantEvent string // the settle event
		reserveOK bool
	}{
		{"no bids", reserve, nil, 0, StateUnsold, "auction.unsold", false},
		{"early bid below the reserve", reserve, []bid{{time.Hour, 900_000}}, 0, StateNegotiation, "auction.reserve_not_met", false},
		{"early bid at the reserve", reserve, []bid{{time.Hour, reserve}}, 0, StateAwaitingCompletion, "auction.won", true},
		{"no reserve, any bid sells", 0, []bid{{time.Hour, 100}}, 0, StateAwaitingCompletion, "auction.won", true},
		{"late bid extends", reserve, []bid{{time.Minute, 1_200_000}}, 2 * time.Minute, StateAwaitingCompletion, "auction.won", true},
		// The second bid comes 30 s before the extended end (original end + 1.5 min).
		{"late bids extend again", reserve, []bid{{time.Minute, 900_000}, {-90 * time.Second, 950_000}}, 4 * time.Minute, StateNegotiation, "auction.reserve_not_met", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				lc := newMemLifecycle()
				lc.add(t, "a1", time.Hour, 7*24*time.Hour, tt.reserve)
				start := time.Now().Add(time.Hour)
				end := start.Add(7 * 24 * time.Hour)
				runScheduler(t, lc)

				sleepUntil(start.Add(-time.Nanosecond))
				if got := lc.state("a1"); got != StateScheduled {
					t.Fatalf("just before the start: %s, want scheduled", got)
				}
				sleepUntil(start)
				if got := lc.state("a1"); got != StateActive {
					t.Fatalf("at the start: %s, want active", got)
				}
				if e, _ := lc.event("auction.started").(AuctionStarted); !e.StartedAt.Equal(start) {
					t.Errorf("StartedAt = %s, want %s", e.StartedAt, start)
				}

				for _, b := range tt.bids {
					sleepUntil(end.Add(-b.before))
					lc.bid(t, "a1", b.amount)
				}

				wantEnd := end.Add(tt.wantEnd)
				sleepUntil(wantEnd.Add(-time.Nanosecond))
				if got := lc.state("a1"); got != StateActive && got != StateExtended {
					t.Fatalf("just before the end: %s, want still running", got)
				}
				sleepUntil(wantEnd)
				if got := lc.state("a1"); got != tt.wantState {
					t.Fatalf("at the end: %s, want %s (events %v)", got, tt.wantState, lc.eventNames())
				}
				ended, _ := lc.event("auction.ended").(AuctionEnded)
				if !ended.EndedAt.Equal(wantEnd) || ended.ReserveMet != tt.reserveOK {
					t.Errorf("AuctionEnded at %s reserveMet %t, want %s and %t", ended.EndedAt, ended.ReserveMet, wantEnd, tt.reserveOK)
				}
				if got := lc.eventNames(); got[len(got)-1] != tt.wantEvent {
					t.Errorf("events = %v, want %s last", got, tt.wantEvent)
				}
			})
		})
	}
}

// TestSchedulerAfterBuyNow: an auction bought before its end is no longer due; its end timer
// finds nothing to do and the auction ends only once.
func TestSchedulerAfterBuyNow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lc := newMemLifecycle()
		start := time.Now().Add(time.Minute)
		a, err := NewScheduled(Details{ListingID: "l", SellerID: seller, Currency: money.EUR,
			StartsAt: start, EndsAt: start.Add(24 * time.Hour), Terms: termsOf(money.EUR, 0, 2_000_000)})
		if err != nil {
			t.Fatal(err)
		}
		a.details.ID = "a1"
		lc.auctions["a1"] = a
		s := runScheduler(t, lc)

		sleepUntil(start.Add(time.Hour))
		lc.buyNow(t, "a1")
		sleepUntil(start.Add(25 * time.Hour))
		want := []string{"auction.started", "auction.ended", "auction.won"}
		if got := lc.eventNames(); !slices.Equal(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
		if s.armed() != 0 {
			t.Errorf("armed %d timers after the sale, want 0", s.armed())
		}
	})
}

// TestSchedulerCatchesUp: an auction whose start and end both passed while the server was
// down is started and ended by the first sweep.
func TestSchedulerCatchesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lc := newMemLifecycle()
		lc.add(t, "a1", -48*time.Hour, 24*time.Hour, 0)
		runScheduler(t, lc)
		want := []string{"auction.started", "auction.ended", "auction.unsold"}
		if got := lc.eventNames(); !slices.Equal(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
	})
}

// TestSchedulerPicksUpNewAuctions: an auction created while the scheduler runs is armed by a
// later sweep and starts on time.
func TestSchedulerPicksUpNewAuctions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lc := newMemLifecycle()
		s := runScheduler(t, lc)
		lc.add(t, "a1", 10*time.Minute, 24*time.Hour, 0)
		start := time.Now().Add(10 * time.Minute)

		sleepUntil(start.Add(-DefaultSweepInterval - time.Second))
		if s.armed() != 0 {
			t.Errorf("armed %d timers more than one sweep before the start, want 0", s.armed())
		}
		sleepUntil(start)
		if got := lc.state("a1"); got != StateActive {
			t.Errorf("at the start: %s, want active", got)
		}
		if s.armed() != 1 {
			t.Errorf("armed %d timers after the start, want 1 (the end)", s.armed())
		}
	})
}

// TestSchedulerCreatesMissing: an auction that a sweep has to create first is started by that
// same sweep.
func TestSchedulerCreatesMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lc := newMemLifecycle()
		sweeps := 0
		lc.createMissing = func() error {
			if sweeps++; sweeps == 2 {
				lc.add(t, "lost", 0, 24*time.Hour, 0)
			}
			return nil
		}
		second := time.Now().Add(DefaultSweepInterval)
		runScheduler(t, lc)
		sleepUntil(second.Add(time.Second))
		if got := lc.state("lost"); got != StateActive {
			t.Errorf("after the sweep that created it: %s, want active", got)
		}
	})
}

// TestSchedulerRetriesAfterError: a failed Advance isn't lost; the next sweep tries again.
func TestSchedulerRetriesAfterError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lc := newMemLifecycle()
		// 45 s: not on a sweep tick (every 30 s), so the failing timer and the retrying sweep
		// don't fire at the same fake instant in an unspecified order.
		lc.add(t, "a1", 45*time.Second, 24*time.Hour, 0)
		lc.failNext = 1
		lc.createMissing = func() error { return errors.New("database is down") } // must not stop the sweep
		start := time.Now().Add(45 * time.Second)
		runScheduler(t, lc)

		sleepUntil(start)
		if got := lc.state("a1"); got != StateScheduled {
			t.Fatalf("after the failed start: %s, want scheduled", got)
		}
		sleepUntil(start.Add(DefaultSweepInterval)) // the sweep at 60 s has re-armed it
		if got := lc.state("a1"); got != StateActive {
			t.Errorf("one sweep later: %s, want active", got)
		}
	})
}

// TestSchedulerStops: after Run returns no timer is left and nothing advances any more.
func TestSchedulerStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lc := newMemLifecycle()
		lc.add(t, "a1", 10*time.Second, 24*time.Hour, 0)
		s := NewScheduler(lc, DefaultSweepInterval, slog.New(slog.NewTextHandler(io.Discard, nil)))
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.Run(ctx)
		}()
		synctest.Wait()
		if s.armed() != 1 {
			t.Fatalf("armed %d timers, want 1", s.armed())
		}
		cancel()
		<-done
		if s.armed() != 0 {
			t.Errorf("armed %d timers after Run returned, want 0", s.armed())
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := lc.state("a1"); got != StateScheduled {
			t.Errorf("after stopping: %s, want still scheduled", got)
		}
	})
}
