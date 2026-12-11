package eventbus

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Test events. Real ones live in each module's events.go.
type bidPlaced struct {
	AuctionID string
	Amount    int64
}

func (bidPlaced) EventName() string { return "test.bid_placed" }

type auctionEnded struct{ AuctionID string }

func (auctionEnded) EventName() string { return "test.auction_ended" }

// testTimeout bounds every wait so a broken bus fails the test instead of hanging it.
const testTimeout = 2 * time.Second

func newTestBus(t *testing.T, bufferSize int) *InProcessBus {
	t.Helper()
	b := New(slog.New(slog.NewTextHandler(io.Discard, nil)), bufferSize)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
		defer cancel()
		if err := b.Shutdown(ctx); err != nil {
			t.Errorf("cleanup shutdown: %v", err)
		}
	})
	return b
}

func shutdown(t *testing.T, b *InProcessBus) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	if err := b.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

// recorder is a handler that remembers the names of the events it received.
type recorder struct {
	mu   sync.Mutex
	seen []string
}

func (r *recorder) handle(_ context.Context, e Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, e.EventName())
	return nil
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.seen)
}

// TestPublishRoutesByEventName checks the Observer core: each event reaches exactly the
// subscribers registered for its name.
func TestPublishRoutesByEventName(t *testing.T) {
	tests := []struct {
		name       string
		publish    []Event
		wantBids   int // events seen by each of the two bid subscribers
		wantEnded  int
		wantOthers int
	}{
		{name: "no events", publish: nil},
		{name: "one bid", publish: []Event{bidPlaced{}}, wantBids: 1},
		{
			name:      "mixed",
			publish:   []Event{bidPlaced{}, auctionEnded{}, bidPlaced{}},
			wantBids:  2,
			wantEnded: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTestBus(t, 0)
			var notification, wsHub, audit, other recorder
			mustSubscribe(t, b, "test.bid_placed", "notification", notification.handle)
			mustSubscribe(t, b, "test.bid_placed", "ws", wsHub.handle)
			mustSubscribe(t, b, "test.auction_ended", "audit", audit.handle)
			mustSubscribe(t, b, "test.unused", "other", other.handle)

			for _, e := range tt.publish {
				if err := b.Publish(context.Background(), e); err != nil {
					t.Fatalf("Publish: %v", err)
				}
			}
			shutdown(t, b) // drains, so all counts are final

			for _, c := range []struct {
				name string
				got  int
				want int
			}{
				{"notification", notification.count(), tt.wantBids},
				{"ws", wsHub.count(), tt.wantBids},
				{"audit", audit.count(), tt.wantEnded},
				{"other", other.count(), tt.wantOthers},
			} {
				if c.got != c.want {
					t.Errorf("%s received %d events, want %d", c.name, c.got, c.want)
				}
			}
		})
	}
}

func mustSubscribe(t *testing.T, b *InProcessBus, event, subscriber string, h Handler) {
	t.Helper()
	if err := b.Subscribe(event, subscriber, h); err != nil {
		t.Fatalf("Subscribe(%q, %q): %v", event, subscriber, err)
	}
}

func TestSubscribeValidation(t *testing.T) {
	noop := func(context.Context, Event) error { return nil }
	tests := []struct {
		name       string
		event, sub string
		handler    Handler
		wantErr    bool
	}{
		{name: "valid", event: "e", sub: "s", handler: noop},
		{name: "empty event", event: "", sub: "s", handler: noop, wantErr: true},
		{name: "empty subscriber", event: "e", sub: "", handler: noop, wantErr: true},
		{name: "nil handler", event: "e", sub: "s", handler: nil, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTestBus(t, 0)
			err := b.Subscribe(tt.event, tt.sub, tt.handler)
			if (err != nil) != tt.wantErr {
				t.Errorf("Subscribe error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestOnTypedHandler checks that On delivers the concrete event type with its payload.
func TestOnTypedHandler(t *testing.T) {
	b := newTestBus(t, 0)
	got := make(chan bidPlaced, 1)
	err := On(b, "notification", func(_ context.Context, e bidPlaced) error {
		got <- e
		return nil
	})
	if err != nil {
		t.Fatalf("On: %v", err)
	}

	want := bidPlaced{AuctionID: "a1", Amount: 1_250_000}
	if err := b.Publish(context.Background(), want); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	select {
	case e := <-got:
		if e != want {
			t.Errorf("got %+v, want %+v", e, want)
		}
	case <-time.After(testTimeout):
		t.Fatal("typed handler was not called")
	}
}

// TestPublishIsAsync checks that Publish returns while the handler is still running.
func TestPublishIsAsync(t *testing.T) {
	b := newTestBus(t, 0)
	release := make(chan struct{})
	started := make(chan struct{})
	mustSubscribe(t, b, "test.bid_placed", "slow", func(context.Context, Event) error {
		close(started)
		<-release
		return nil
	})

	if err := b.Publish(context.Background(), bidPlaced{}); err != nil {
		t.Fatalf("Publish: %v", err) // reaching here means Publish did not wait for the handler
	}
	select {
	case <-started:
	case <-time.After(testTimeout):
		t.Fatal("handler never started")
	}
	close(release)
}

// TestDeliveryOrderPerSubscriber checks that one subscriber sees events in publish order.
func TestDeliveryOrderPerSubscriber(t *testing.T) {
	const n = 200
	b := newTestBus(t, 8) // smaller than n, so Publish also exercises back-pressure
	var got []int64
	err := On(b, "ordered", func(_ context.Context, e bidPlaced) error {
		got = append(got, e.Amount) // only this subscription's goroutine touches got
		return nil
	})
	if err != nil {
		t.Fatalf("On: %v", err)
	}

	for i := range n {
		if err := b.Publish(context.Background(), bidPlaced{Amount: int64(i)}); err != nil {
			t.Fatalf("Publish %d: %v", i, err)
		}
	}
	shutdown(t, b) // after the drain, reading got is race-free

	if len(got) != n {
		t.Fatalf("received %d events, want %d", len(got), n)
	}
	for i, amount := range got {
		if amount != int64(i) {
			t.Fatalf("event %d has amount %d: out of order", i, amount)
		}
	}
}

// TestShutdownDrainsQueuedEvents checks graceful shutdown: everything published before
// Shutdown is handled before it returns, and nothing is accepted afterwards.
func TestShutdownDrainsQueuedEvents(t *testing.T) {
	const n = 50
	b := newTestBus(t, n)
	var handled atomic.Int64
	release := make(chan struct{})
	mustSubscribe(t, b, "test.bid_placed", "slow", func(context.Context, Event) error {
		<-release // hold every event until Shutdown has started
		handled.Add(1)
		return nil
	})
	for range n {
		if err := b.Publish(context.Background(), bidPlaced{}); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}

	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
		defer cancel()
		done <- b.Shutdown(ctx)
	}()
	close(release)

	if err := <-done; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if got := handled.Load(); got != n {
		t.Errorf("handled %d events before Shutdown returned, want %d", got, n)
	}

	if err := b.Publish(context.Background(), bidPlaced{}); !errors.Is(err, ErrClosed) {
		t.Errorf("Publish after Shutdown: err = %v, want ErrClosed", err)
	}
	if err := b.Subscribe("e", "s", func(context.Context, Event) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Errorf("Subscribe after Shutdown: err = %v, want ErrClosed", err)
	}
	shutdown(t, b) // a second Shutdown is a no-op
}

// TestShutdownTimeout checks that a stuck handler makes Shutdown give up at the deadline
// instead of hanging the process.
func TestShutdownTimeout(t *testing.T) {
	b := newTestBus(t, 0)
	release := make(chan struct{})
	started := make(chan struct{})
	mustSubscribe(t, b, "test.bid_placed", "stuck", func(context.Context, Event) error {
		close(started)
		<-release
		return nil
	})
	if err := b.Publish(context.Background(), bidPlaced{}); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := b.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown err = %v, want context.DeadlineExceeded", err)
	}
	close(release) // let the worker finish so the cleanup Shutdown succeeds
}

// TestHandlerFailuresAreIsolated checks that an error or a panic in one handler doesn't stop
// later events or other subscribers.
func TestHandlerFailuresAreIsolated(t *testing.T) {
	tests := []struct {
		name    string
		handler Handler
	}{
		{"error", func(context.Context, Event) error { return errors.New("boom") }},
		{"panic", func(context.Context, Event) error { panic("boom") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTestBus(t, 0)
			var calls atomic.Int64
			mustSubscribe(t, b, "test.bid_placed", "faulty", func(ctx context.Context, e Event) error {
				calls.Add(1)
				return tt.handler(ctx, e)
			})
			var healthy recorder
			mustSubscribe(t, b, "test.bid_placed", "healthy", healthy.handle)

			for range 3 {
				if err := b.Publish(context.Background(), bidPlaced{}); err != nil {
					t.Fatalf("Publish: %v", err)
				}
			}
			shutdown(t, b)

			if got := calls.Load(); got != 3 {
				t.Errorf("faulty handler called %d times, want 3", got)
			}
			if got := healthy.count(); got != 3 {
				t.Errorf("healthy handler got %d events, want 3", got)
			}
		})
	}
}

// TestPublishContext checks the two context rules: a cancelled publisher stops waiting on a
// full queue, and handlers keep the publisher's values but not its cancellation.
func TestPublishContext(t *testing.T) {
	t.Run("full queue respects cancellation", func(t *testing.T) {
		b := newTestBus(t, 1)
		release := make(chan struct{})
		started := make(chan struct{}, 1)
		mustSubscribe(t, b, "test.bid_placed", "stuck", func(context.Context, Event) error {
			started <- struct{}{}
			<-release
			return nil
		})
		defer close(release)

		// First event is taken by the worker, second fills the 1-slot queue.
		if err := b.Publish(context.Background(), bidPlaced{}); err != nil {
			t.Fatalf("Publish 1: %v", err)
		}
		<-started
		if err := b.Publish(context.Background(), bidPlaced{}); err != nil {
			t.Fatalf("Publish 2: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		if err := b.Publish(ctx, bidPlaced{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Publish on full queue: err = %v, want context.DeadlineExceeded", err)
		}
	})

	t.Run("full queue doesn't delay the other subscribers", func(t *testing.T) {
		b := newTestBus(t, 1)
		release := make(chan struct{})
		started := make(chan struct{}, 1)
		// Subscribed first, so a bus that sent in list order would block here.
		mustSubscribe(t, b, "test.bid_placed", "stuck", func(context.Context, Event) error {
			started <- struct{}{}
			<-release
			return nil
		})
		defer close(release)
		fast := make(chan struct{}, 3)
		mustSubscribe(t, b, "test.bid_placed", "fast", func(context.Context, Event) error {
			fast <- struct{}{}
			return nil
		})

		// The stuck worker takes event 1 and its queue holds event 2: now it is full.
		for i := range 2 {
			if err := b.Publish(context.Background(), bidPlaced{}); err != nil {
				t.Fatalf("Publish %d: %v", i+1, err)
			}
			if i == 0 {
				<-started
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		if err := b.Publish(ctx, bidPlaced{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Publish on full queue: err = %v, want context.DeadlineExceeded", err)
		}
		for i := range 3 {
			select {
			case <-fast:
			case <-time.After(testTimeout):
				t.Fatalf("fast subscriber got %d of 3 events", i)
			}
		}
	})

	t.Run("handler context outlives publisher", func(t *testing.T) {
		type ctxKey struct{}
		b := newTestBus(t, 0)
		type result struct {
			value any
			err   error
		}
		got := make(chan result, 1)
		mustSubscribe(t, b, "test.bid_placed", "ctx", func(ctx context.Context, _ Event) error {
			got <- result{value: ctx.Value(ctxKey{}), err: ctx.Err()}
			return nil
		})

		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "req-42"))
		if err := b.Publish(ctx, bidPlaced{}); err != nil {
			t.Fatalf("Publish: %v", err)
		}
		cancel() // like an HTTP request finishing right after publishing

		r := <-got
		if r.value != "req-42" {
			t.Errorf("handler ctx value = %v, want req-42", r.value)
		}
		if r.err != nil {
			t.Errorf("handler ctx err = %v, want nil (not cancelled with the publisher)", r.err)
		}
	})
}

// TestConcurrentPublishAndShutdown runs many publishers while the bus shuts down. Under -race
// it proves there are no data races and no send on a closed channel; every Publish that
// succeeded must have been handled.
func TestConcurrentPublishAndShutdown(t *testing.T) {
	b := newTestBus(t, 4)
	var handled atomic.Int64
	mustSubscribe(t, b, "test.bid_placed", "counter", func(context.Context, Event) error {
		handled.Add(1)
		return nil
	})

	var accepted atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				err := b.Publish(context.Background(), bidPlaced{})
				switch {
				case err == nil:
					accepted.Add(1)
				case errors.Is(err, ErrClosed):
					return
				default:
					t.Errorf("Publish: %v", err)
					return
				}
			}
		})
	}
	shutdown(t, b)
	wg.Wait()

	if handled.Load() != accepted.Load() {
		t.Errorf("handled %d events, but Publish accepted %d", handled.Load(), accepted.Load())
	}
}

// TestSubscribeAllKeepsOrderAcrossEvents checks that one subscription to two event types gets
// them in publish order, and gets each event once even when a name is repeated.
func TestSubscribeAllKeepsOrderAcrossEvents(t *testing.T) {
	const n = 100
	b := newTestBus(t, 4) // small queue: Publish also hits back-pressure
	var got []string
	h := func(_ context.Context, e Event) error {
		got = append(got, e.EventName()) // only this subscription's goroutine touches got
		return nil
	}
	if err := OnAny(b, "live", h, bidPlaced{}, auctionEnded{}, bidPlaced{}); err != nil {
		t.Fatalf("OnAny: %v", err)
	}

	var want []string
	for i := range n {
		var e Event = bidPlaced{Amount: int64(i)}
		if i%3 == 0 {
			e = auctionEnded{}
		}
		want = append(want, e.EventName())
		if err := b.Publish(context.Background(), e); err != nil {
			t.Fatalf("Publish %d: %v", i, err)
		}
	}
	shutdown(t, b) // after the drain, reading got is race-free (and the shared queue closed once)

	if !slices.Equal(got, want) {
		t.Fatalf("received %d events out of order or duplicated:\n got  %v\n want %v", len(got), got, want)
	}
}

func TestSubscribeAllValidation(t *testing.T) {
	b := newTestBus(t, 0)
	noop := func(context.Context, Event) error { return nil }
	for _, names := range [][]string{nil, {"a", ""}} {
		if err := b.SubscribeAll(names, "s", noop); err == nil {
			t.Errorf("SubscribeAll(%q) = nil, want an error", names)
		}
	}
}

// TestSubscribeEveryGetsAllEvents checks the wildcard subscription: every event, in publish
// order, alongside the named subscribers, and drained on shutdown.
func TestSubscribeEveryGetsAllEvents(t *testing.T) {
	b := newTestBus(t, 8) // room for every event: a full queue would drop them (next test)
	var every, named recorder
	if err := b.SubscribeEvery("log", every.handle); err != nil {
		t.Fatalf("SubscribeEvery: %v", err)
	}
	mustSubscribe(t, b, bidPlaced{}.EventName(), "live", named.handle)

	want := []string{"test.bid_placed", "test.auction_ended", "test.bid_placed", "test.auction_ended"}
	for _, name := range want {
		var e Event = bidPlaced{}
		if name == "test.auction_ended" {
			e = auctionEnded{}
		}
		if err := b.Publish(context.Background(), e); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}
	shutdown(t, b)

	if !slices.Equal(every.seen, want) {
		t.Errorf("SubscribeEvery got %v, want %v", every.seen, want)
	}
	if named.count() != 2 {
		t.Errorf("named subscriber got %v, want only the two bid_placed", named.seen)
	}
}

// TestSubscribeEveryNeverBlocksPublish: a stuck SubscribeEvery subscriber (a failing event-log
// write retrying) loses the events its queue can't hold, but Publish never waits for it, and
// the named subscribers still get every event.
func TestSubscribeEveryNeverBlocksPublish(t *testing.T) {
	const bufferSize, n = 2, 10
	b := newTestBus(t, bufferSize)
	release := make(chan struct{})
	var every, named recorder
	stuck := func(ctx context.Context, e Event) error {
		<-release
		return every.handle(ctx, e)
	}
	if err := b.SubscribeEvery("log", stuck); err != nil {
		t.Fatalf("SubscribeEvery: %v", err)
	}
	mustSubscribe(t, b, bidPlaced{}.EventName(), "live", named.handle)

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	for range n {
		if err := b.Publish(ctx, bidPlaced{}); err != nil {
			t.Fatalf("Publish waited for the stuck subscriber: %v", err)
		}
	}
	close(release)
	shutdown(t, b)

	if named.count() != n {
		t.Errorf("named subscriber got %d events, want %d", named.count(), n)
	}
	// At most one event in the handler plus a full queue; the rest were dropped.
	if got := every.count(); got < 1 || got > bufferSize+1 {
		t.Errorf("stuck SubscribeEvery subscriber got %d events, want 1 to %d", got, bufferSize+1)
	}
}

func TestSubscribeEveryValidation(t *testing.T) {
	b := newTestBus(t, 0)
	if err := b.SubscribeEvery("", func(context.Context, Event) error { return nil }); err == nil {
		t.Error(`SubscribeEvery("") = nil, want an error`)
	}
	if err := b.SubscribeEvery("s", nil); err == nil {
		t.Error("SubscribeEvery(nil handler) = nil, want an error")
	}
	shutdown(t, b)
	if err := b.SubscribeEvery("s", func(context.Context, Event) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Errorf("SubscribeEvery after Shutdown = %v, want ErrClosed", err)
	}
}
