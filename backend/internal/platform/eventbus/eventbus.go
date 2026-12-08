// Package eventbus is the in-process publish/subscribe bus that backend modules use to talk to
// each other without importing each other's internals (Observer pattern).
//
// A module publishes a value that implements Event; every handler subscribed to that event name
// receives it asynchronously on its own goroutine. Delivery is in order per subscriber, at most
// once, and lives only in memory: events still queued when the process crashes are lost.
//
// Modules depend on the small Publisher / Subscriber interfaces, not on InProcessBus, so the bus
// can later be replaced by one backed by NATS without touching them.
package eventbus

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
)

// ErrClosed is returned by Publish and Subscribe after Shutdown has started.
var ErrClosed = errors.New("eventbus: closed")

// DefaultBufferSize is the queue length per subscriber used when New gets a size ≤ 0.
const DefaultBufferSize = 64

// Event is anything that can be published. EventName identifies the event type (for example
// "auction.bid_placed"); subscribers register for that name.
//
// Events are plain value types (structs, not pointers) with a value-receiver EventName that
// returns a constant, so that the typed On helper can read the name from the zero value.
// Handlers share the published value, so they must treat it as read-only.
type Event interface {
	EventName() string
}

// Handler reacts to one event. A returned error is logged by the bus; it does not stop delivery
// to other subscribers or of later events.
type Handler func(ctx context.Context, e Event) error

// Publisher is what a module needs to emit events.
type Publisher interface {
	Publish(ctx context.Context, e Event) error
}

// Subscriber is what a module needs to listen for events. subscriber names the listener
// (e.g. "notification") and is used in logs.
type Subscriber interface {
	Subscribe(eventName, subscriber string, h Handler) error
}

// Bus is the full event bus: publish, subscribe and graceful shutdown. Only main (wiring)
// should need it.
type Bus interface {
	Publisher
	Subscriber
	Shutdown(ctx context.Context) error
}

// InProcessBus implements Bus with one buffered channel and one goroutine per subscription.
type InProcessBus struct {
	logger     *slog.Logger
	bufferSize int

	mu     sync.RWMutex
	subs   map[string][]*subscription // event name → subscriptions
	closed bool

	publishing sync.WaitGroup // Publish calls in flight
	workers    sync.WaitGroup // one per subscription goroutine
	closeOnce  sync.Once      // closes the subscription queues exactly once
}

// Compile-time check that InProcessBus satisfies Bus.
var _ Bus = (*InProcessBus)(nil)

type subscription struct {
	eventName string
	name      string
	handler   Handler
	queue     chan delivery
}

type delivery struct {
	ctx   context.Context
	event Event
}

// New returns an empty bus. bufferSize is the number of events each subscriber can have queued
// before Publish blocks (back-pressure); ≤ 0 means DefaultBufferSize. A nil logger means
// slog.Default().
func New(logger *slog.Logger, bufferSize int) *InProcessBus {
	if logger == nil {
		logger = slog.Default()
	}
	if bufferSize <= 0 {
		bufferSize = DefaultBufferSize
	}
	return &InProcessBus{
		logger:     logger,
		bufferSize: bufferSize,
		subs:       make(map[string][]*subscription),
	}
}

// Subscribe registers h for every event whose EventName is eventName and starts the goroutine
// that delivers to it. Subscriptions are normally made once, at startup.
func (b *InProcessBus) Subscribe(eventName, subscriber string, h Handler) error {
	switch {
	case eventName == "":
		return errors.New("eventbus: subscribe: empty event name")
	case subscriber == "":
		return errors.New("eventbus: subscribe: empty subscriber name")
	case h == nil:
		return errors.New("eventbus: subscribe: nil handler")
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return ErrClosed
	}

	s := &subscription{
		eventName: eventName,
		name:      subscriber,
		handler:   h,
		queue:     make(chan delivery, b.bufferSize),
	}
	b.subs[eventName] = append(b.subs[eventName], s)

	b.workers.Add(1)
	go b.run(s)
	return nil
}

// Publish queues e for every subscriber of e.EventName() and returns without waiting for the
// handlers. It blocks only while a subscriber's queue is full; if ctx ends first it returns
// ctx's error (subscribers queued before that still get the event).
//
// Handlers receive a context that keeps ctx's values (request ID, user) but not its
// cancellation, because they usually run after the HTTP request that published has finished.
func (b *InProcessBus) Publish(ctx context.Context, e Event) error {
	if e == nil {
		return errors.New("eventbus: publish: nil event")
	}
	name := e.EventName()

	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return ErrClosed
	}
	// Registered under the lock, so Shutdown (which sets closed under the same lock) waits
	// for this call before it closes the queues we are about to send on.
	b.publishing.Add(1)
	subs := slices.Clone(b.subs[name])
	b.mu.RUnlock()
	defer b.publishing.Done()

	d := delivery{ctx: context.WithoutCancel(ctx), event: e}
	for _, s := range subs {
		select {
		case s.queue <- d:
		case <-ctx.Done():
			return fmt.Errorf("eventbus: publish %s to %s: %w", name, s.name, ctx.Err())
		}
	}
	return nil
}

// Shutdown stops accepting events, lets in-flight Publish calls finish, then waits until every
// subscriber has handled everything already queued (drain). If ctx ends first it returns ctx's
// error and leaves the remaining work running. It is safe to call more than once.
func (b *InProcessBus) Shutdown(ctx context.Context) error {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()

	// 1. No new Publish can start now. Wait for the ones already running; the workers are
	//    still consuming, so a publisher blocked on a full queue gets unblocked.
	if err := wait(ctx, &b.publishing); err != nil {
		return fmt.Errorf("eventbus: shutdown: waiting for publishers: %w", err)
	}

	// 2. Nobody can send any more, so closing the queues is safe. Each worker's range loop
	//    handles what is left in its queue and then exits.
	b.closeOnce.Do(func() {
		b.mu.RLock()
		defer b.mu.RUnlock()
		for _, subs := range b.subs {
			for _, s := range subs {
				close(s.queue)
			}
		}
	})

	// 3. Wait for the drain.
	if err := wait(ctx, &b.workers); err != nil {
		return fmt.Errorf("eventbus: shutdown: draining subscribers: %w", err)
	}
	return nil
}

// run is the goroutine of one subscription: it handles queued events in order until the queue
// is closed and empty.
func (b *InProcessBus) run(s *subscription) {
	defer b.workers.Done()
	for d := range s.queue {
		b.deliver(s, d)
	}
}

// deliver calls the handler for one event. A panicking handler is logged and recovered so that
// it cannot kill the subscription's goroutine (or the whole process).
func (b *InProcessBus) deliver(s *subscription, d delivery) {
	defer func() {
		if r := recover(); r != nil {
			b.logger.ErrorContext(d.ctx, "event handler panicked",
				"event", s.eventName, "subscriber", s.name, "panic", r)
		}
	}()
	if err := s.handler(d.ctx, d.event); err != nil {
		b.logger.ErrorContext(d.ctx, "event handler failed",
			"event", s.eventName, "subscriber", s.name, "err", err)
	}
}

// wait blocks until wg's counter is zero or ctx ends, whichever comes first.
func wait(ctx context.Context, wg *sync.WaitGroup) error {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// On subscribes a handler that takes the concrete event type E instead of the Event interface,
// so subscribers don't write type assertions:
//
//	eventbus.On(bus, "notification", func(ctx context.Context, e bidding.BidPlaced) error { … })
//
// The event name is read from E's zero value, so E must be a value type whose EventName
// returns a constant (see Event).
func On[E Event](s Subscriber, subscriber string, h func(ctx context.Context, e E) error) error {
	var zero E
	name := zero.EventName()
	return s.Subscribe(name, subscriber, func(ctx context.Context, e Event) error {
		typed, ok := e.(E)
		if !ok {
			return fmt.Errorf("eventbus: %s: got %T, want %T", name, e, zero)
		}
		return h(ctx, typed)
	})
}
