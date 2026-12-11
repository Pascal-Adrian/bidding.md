// Package eventbus is the in-process publish/subscribe bus that backend modules use to talk to
// each other without importing each other's internals (Observer pattern).
//
// A module publishes a value that implements Event; every handler subscribed to that event name
// receives it asynchronously on its own goroutine. Delivery is in order per subscription, at
// most once, and lives only in memory: events still queued when the process crashes are lost.
// Two subscriptions run independently, so a subscriber that needs several event types in
// publish order subscribes to all of them at once (SubscribeAll, OnAny): one queue, one order.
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
// (e.g. "notification") and is used in logs. SubscribeAll registers one handler for several
// event names with a single queue, so it sees them in the order they were published.
// SubscribeEvery registers a handler for every event, whatever its name, including event
// types added later (the admin event log); a NATS-backed bus would use the ">" wildcard.
type Subscriber interface {
	Subscribe(eventName, subscriber string, h Handler) error
	SubscribeAll(eventNames []string, subscriber string, h Handler) error
	SubscribeEvery(subscriber string, h Handler) error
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
	every  []*subscription            // SubscribeEvery: get every event, whatever its name
	all    []*subscription            // each subscription once, even when it has several names
	closed bool

	publishing sync.WaitGroup // Publish calls in flight
	workers    sync.WaitGroup // one per subscription goroutine
	closeOnce  sync.Once      // closes the subscription queues exactly once
}

// Compile-time check that InProcessBus satisfies Bus.
var _ Bus = (*InProcessBus)(nil)

type subscription struct {
	name    string
	handler Handler
	queue   chan delivery
	// dropWhenFull: Publish never waits for this subscription; an event that finds its queue
	// full is dropped for it (and logged). Set for SubscribeEvery.
	dropWhenFull bool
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
	return b.SubscribeAll([]string{eventName}, subscriber, h)
}

// SubscribeAll registers h for every event whose EventName is one of eventNames, with one
// queue and one goroutine: h gets those events one at a time, in the order they were published.
func (b *InProcessBus) SubscribeAll(eventNames []string, subscriber string, h Handler) error {
	switch {
	case len(eventNames) == 0:
		return errors.New("eventbus: subscribe: no event name")
	case slices.Contains(eventNames, ""):
		return errors.New("eventbus: subscribe: empty event name")
	case subscriber == "":
		return errors.New("eventbus: subscribe: empty subscriber name")
	case h == nil:
		return errors.New("eventbus: subscribe: nil handler")
	}
	// A repeated name would queue each of its events twice.
	names := slices.Compact(slices.Sorted(slices.Values(eventNames)))
	return b.add(subscriber, h, func(s *subscription) {
		for _, name := range names {
			b.subs[name] = append(b.subs[name], s)
		}
	})
}

// SubscribeEvery registers h for every published event, whatever its name, with one queue and
// one goroutine (publish order, as SubscribeAll). Such a subscriber watches the whole app (an
// event log, an audit trail), so it must never hold up the publishers: unlike the other
// subscriptions it gets no back-pressure. An event that finds its queue full is dropped for it,
// with a warning, and Publish goes on.
func (b *InProcessBus) SubscribeEvery(subscriber string, h Handler) error {
	switch {
	case subscriber == "":
		return errors.New("eventbus: subscribe: empty subscriber name")
	case h == nil:
		return errors.New("eventbus: subscribe: nil handler")
	}
	return b.add(subscriber, h, func(s *subscription) {
		s.dropWhenFull = true
		b.every = append(b.every, s)
	})
}

// add creates a subscription, lets register file it (called with b.mu held) and starts its
// goroutine.
func (b *InProcessBus) add(subscriber string, h Handler, register func(s *subscription)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return ErrClosed
	}

	s := &subscription{
		name:    subscriber,
		handler: h,
		queue:   make(chan delivery, b.bufferSize),
	}
	register(s)
	b.all = append(b.all, s)

	b.workers.Add(1)
	go b.run(s)
	return nil
}

// Publish queues e for every subscriber of e.EventName() and every SubscribeEvery subscriber,
// and returns without waiting for the handlers. It blocks only while a subscriber's queue is full, after queuing e for every
// subscriber that has room; if ctx ends first it returns ctx's error (the subscribers already
// queued still get the event). It never waits for a SubscribeEvery subscriber: a full queue
// there drops the event for that subscriber.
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
	subs := slices.Concat(b.subs[name], b.every) // a new slice: safe to use after unlocking
	b.mu.RUnlock()
	defer b.publishing.Done()

	d := delivery{ctx: context.WithoutCancel(ctx), event: e}
	// Every queue with room first, then wait for the full ones: a slow subscriber holds up
	// the publisher, but never the subscribers after it in the list.
	var full []*subscription
	for _, s := range subs {
		select {
		case s.queue <- d:
		default:
			if s.dropWhenFull {
				b.logger.WarnContext(ctx, "event dropped: subscriber queue full",
					"event", name, "subscriber", s.name)
				continue
			}
			full = append(full, s)
		}
	}
	for _, s := range full {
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
		for _, s := range b.all { // b.all, not b.subs: a queue under several names closes once
			close(s.queue)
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
				"event", d.event.EventName(), "subscriber", s.name, "panic", r)
		}
	}()
	if err := s.handler(d.ctx, d.event); err != nil {
		b.logger.ErrorContext(d.ctx, "event handler failed",
			"event", d.event.EventName(), "subscriber", s.name, "err", err)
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

// OnAny subscribes one handler to several event types with a single queue (SubscribeAll), so
// it sees them in publish order. Pass a zero value of each type, and switch on the type in h:
//
//	eventbus.OnAny(bus, "live", h, bidding.BidPlaced{}, auction.AuctionEnded{})
func OnAny(s Subscriber, subscriber string, h Handler, events ...Event) error {
	names := make([]string, len(events))
	for i, e := range events {
		names[i] = e.EventName()
	}
	return s.SubscribeAll(names, subscriber, h)
}
