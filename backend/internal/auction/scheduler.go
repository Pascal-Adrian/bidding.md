package auction

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// DefaultSweepInterval is how often the Scheduler asks the database for auctions coming due.
const DefaultSweepInterval = 30 * time.Second

// Lifecycle is what the Scheduler drives. *Service implements it.
type Lifecycle interface {
	// CreateMissing creates the auctions whose ListingApproved was lost.
	CreateMissing(ctx context.Context) error
	// Due returns the auctions whose next deadline is at or before before.
	Due(ctx context.Context, before time.Time) ([]Due, error)
	// Advance handles a deadline that has come and returns the next one (zero: none left).
	Advance(ctx context.Context, auctionID string) (time.Time, error)
}

// Scheduler starts and ends auctions on time.
//
//   - A time.Ticker sweeps the database every interval for auctions due before the next sweep
//     (also the ones missed while the server was down) and arms one time.AfterFunc timer per
//     auction, at its deadline to the nanosecond.
//   - When a timer fires, Lifecycle.Advance does the transition under the auction's row lock
//     and returns the next deadline, which is armed at once: the end after the start, the new
//     end when an anti-sniping extension moved it after the timer was armed.
//   - If Advance fails (database down), the timer isn't re-armed; the auction is still due, so
//     the next sweep arms it again.
//
// The timers are only an optimisation over the database: losing them (a restart) loses
// nothing, and Advance is safe to call early or twice, so a stale timer does no harm.
type Scheduler struct {
	lc       Lifecycle
	interval time.Duration
	logger   *slog.Logger

	mu      sync.Mutex
	timers  map[string]armedTimer // auction ID → its pending timer
	stopped bool
	running sync.WaitGroup // Advance calls in flight
}

type armedTimer struct {
	at    time.Time
	timer *time.Timer
}

// NewScheduler returns a scheduler that sweeps every interval (≤ 0 means
// DefaultSweepInterval). A nil logger means slog.Default().
func NewScheduler(lc Lifecycle, interval time.Duration, logger *slog.Logger) *Scheduler {
	if interval <= 0 {
		interval = DefaultSweepInterval
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{lc: lc, interval: interval, logger: logger, timers: make(map[string]armedTimer)}
}

// Run sweeps at once and then every interval until ctx is cancelled. Then it stops every timer
// and waits for the Advance calls in flight, so it returns only when the scheduler has
// stopped touching the database. A Scheduler runs once.
func (s *Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	s.sweep(ctx)
	for {
		select {
		case <-ctx.Done():
			s.stop()
			return
		case <-ticker.C:
			s.sweep(ctx)
		}
	}
}

// sweep creates the auctions that are missing, then arms a timer for every auction due before
// the next sweep. If the first part fails, the existing auctions still run on time.
func (s *Scheduler) sweep(ctx context.Context) {
	if err := s.lc.CreateMissing(ctx); err != nil {
		s.logger.ErrorContext(ctx, "auction scheduler: create missing auctions", "err", err)
	}
	due, err := s.lc.Due(ctx, time.Now().Add(s.interval))
	if err != nil {
		s.logger.ErrorContext(ctx, "auction scheduler: sweep", "err", err)
		return
	}
	for _, d := range due {
		s.arm(ctx, d.AuctionID, d.At)
	}
}

// arm sets the auction's timer to fire at at (at once if at has passed), replacing a timer
// for another time. Arming the same time again (every sweep does) changes nothing.
func (s *Scheduler) arm(ctx context.Context, id string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	if cur, ok := s.timers[id]; ok {
		if cur.at.Equal(at) {
			return
		}
		cur.timer.Stop()
	}
	t := time.AfterFunc(time.Until(at), func() { s.fire(ctx, id, at) })
	s.timers[id] = armedTimer{at: at, timer: t}
}

// fire runs on the timer's own goroutine.
func (s *Scheduler) fire(ctx context.Context, id string, at time.Time) {
	s.mu.Lock()
	cur, ok := s.timers[id]
	// A timer that was replaced or stopped may still fire if it was already due: skip it.
	if s.stopped || !ok || !cur.at.Equal(at) {
		s.mu.Unlock()
		return
	}
	delete(s.timers, id)
	s.running.Add(1) // under mu, so stop can't be waiting already
	s.mu.Unlock()
	defer s.running.Done()

	// A transition that has started finishes even if shutdown begins meanwhile.
	next, err := s.lc.Advance(context.WithoutCancel(ctx), id)
	if err != nil {
		s.logger.ErrorContext(ctx, "auction scheduler: advance", "auction", id, "err", err)
		return
	}
	if !next.IsZero() {
		s.arm(ctx, id, next)
	}
}

// stop stops every timer and waits for the Advance calls in flight.
func (s *Scheduler) stop() {
	s.mu.Lock()
	s.stopped = true
	for id, t := range s.timers {
		t.timer.Stop()
		delete(s.timers, id)
	}
	s.mu.Unlock()
	s.running.Wait()
}

// armed returns the number of pending timers (for tests).
func (s *Scheduler) armed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.timers)
}
