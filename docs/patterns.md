# bidding.md — design patterns

Source of truth for the **TPSS report** (design patterns, `docs/report-tpss/`, chapters 04–06).
The architecture around these patterns is in [`architecture.md`](architecture.md).

The project uses **14 GoF patterns** (Singleton does not count). Each one is added here, with its
diagram in `diagrams/patterns/<pattern>.puml`, **in the same commit as the code** that implements
it. A pattern is only described once it exists in the code.

## Patterns

| Category | Pattern | Where | Status |
|---|---|---|---|
| Creational | Factory Method | `catalog`: listing types (EnglishAuction, BuyItNow, ReserveAuction) | planned |
| Creational | Abstract Factory | `payment`: provider families (MAIB, Paynet, MIA) → Processor, Refunder, WebhookVerifier | planned |
| Creational | Builder | `catalog`/`vehicle`: `CarListingBuilder`, validation in `Build()` | planned |
| Creational | Prototype | `catalog`: `Listing.Clone()` to relist unsold cars / seller templates | planned |
| Structural | Adapter | `vehicle` (VIN decoder), `shipping`, `payment` gateways, BNM exchange-rate XML | planned |
| Structural | Decorator | `catalog`: listing promotions (Featured, Highlighted, Urgent); HTTP middleware | planned |
| Structural | Facade | `checkout`: `CheckoutFacade` (order + payment + shipping) | planned |
| Structural | Composite | `catalog`: category tree (Vehicles → Cars → Sedan …) | planned |
| Structural | Proxy | caching proxy in front of the exchange-rate service | planned |
| Behavioral | Observer | `platform/eventbus` + subscribers (notification, ws hub, search, audit) | implemented (bus); subscribers planned |
| Behavioral | State | `auction`: lifecycle, one type per state | planned |
| Behavioral | Strategy | `bidding`: bid increment rules; `catalog`: fee per category | planned |
| Behavioral | Command | `bidding`: `PlaceBid`, `RetractBid` — executed, logged to `bid_commands`, replayable | planned |
| Behavioral | Chain of Responsibility | `bidding`: validation chain (verified user → not own auction → auction active → min increment → new-account bid limit) | planned |

Not used: Template Method (awkward in Go). shadcn/ui compound components and variant maps are
React idioms, not GoF patterns, and are not counted.

## Pattern section template

Copy this block for each pattern, under the category heading, once the code exists:

```markdown
## <Pattern name> — <Category>
**Problem:** what in bidding.md needed it.
**Where:** file paths (e.g. backend/internal/auction/state.go).
**How:** role → Go type mapping (Context, State, ConcreteState…), short code excerpt.
**Diagram:** docs/diagrams/patterns/<pattern>.puml
**Test:** test name + file that proves it.
**Why this pattern:** alternatives considered and why they were rejected.
```

## Go → UML mapping

Go has no classes or inheritance, so diagrams follow one fixed mapping:

| Go | UML | Notes |
|---|---|---|
| `struct` | class | fields → attributes, methods → operations |
| `interface` | class with «interface» stereotype | implemented implicitly; drawn as realization (dashed arrow, hollow head) |
| embedding (`type A struct { B }`) | composition | A is drawn as owning B (filled diamond on A's side) |
| function-typed field (`Validate func(Bid) error`) | operation | listed with the operations, not the attributes |
| field of another struct type | association | pointer field → navigable association |
| package | package | one box per Go package |
| exported / unexported name | `+` public / `-` private | |

## Creational

_No patterns implemented yet._

## Structural

_No patterns implemented yet._

## Behavioral

## Observer — Behavioral
**Problem:** many parts of bidding.md must react when something happens in another module. When a
bid is placed, the outbid user gets an email and an in-app notification, every browser watching
the auction gets the new price over WebSocket, and later search and audit update too. If
`bidding` called each of them directly it would import `notification`, `ws`, `audit`… — the
modular monolith forbids modules importing each other, and every new listener would mean editing
the publisher. The publisher must not know who is listening, and a slow listener (sending email)
must not slow down the HTTP request that placed the bid.

**Where:** `backend/internal/platform/eventbus/eventbus.go` (bus, `On` helper);
wired in `backend/cmd/api/main.go`. Concrete observers (`notification`, `ws` hub, `audit`) are
planned; each module will declare its events in its own `events.go`.

**How:**

| Observer role | Go type | Notes |
|---|---|---|
| Subject (interface) | `eventbus.Bus` = `Publisher` + `Subscriber` + `Shutdown` | modules depend only on `Publisher` or `Subscriber` |
| ConcreteSubject | `*eventbus.InProcessBus` | keeps `subs map[string][]*subscription`; replaceable by a NATS-backed `Bus` |
| Observer | `eventbus.Handler` — `func(ctx context.Context, e Event) error` | a function type instead of a one-method interface (idiomatic Go) |
| ConcreteObserver | a module's handler func, registered with `Subscribe` or the generic `On[E]` | planned: `notification`, `ws` hub, `audit` |
| attach / notify | `Subscribe(eventName, subscriber, h)` / `Publish(ctx, e)` | detach is not needed: subscriptions live as long as the process |
| state passed to observers | an `Event` value (`EventName() string`) | push model: the event carries its payload, observers don't call back into the subject |

Two Go-specific choices. **Asynchronous notification:** each subscription has its own buffered
channel and goroutine, so `Publish` returns as soon as the event is queued; one subscriber sees
events in publish order, a slow or panicking subscriber doesn't affect the others. **Typed
events:** the generic `On[E Event]` wraps a `func(ctx, E) error` into a `Handler`, so a
subscriber receives its concrete struct with no type assertion, and the event name comes from
`E` itself (so it can't be misspelled):

```go
// Notify (Subject side): queue e for every handler of e.EventName(), don't wait for them.
d := delivery{ctx: context.WithoutCancel(ctx), event: e}
for _, s := range subs {
    select {
    case s.queue <- d: // buffered channel, drained by the subscription's goroutine
    case <-ctx.Done():
        return fmt.Errorf("eventbus: publish %s to %s: %w", name, s.name, ctx.Err())
    }
}

// Attach (Observer side), with the typed helper:
eventbus.On(bus, "notification", func(ctx context.Context, e auction.BidPlaced) error { … })
```

`Shutdown(ctx)` is the graceful drain: it refuses new events (`ErrClosed`), waits for in-flight
`Publish` calls, closes the queues, then waits until every subscriber has handled what was
already queued — or gives up when `ctx` expires. `main` calls it after the HTTP server has
stopped and before the database pool closes.

**Diagram:** `docs/diagrams/patterns/observer.puml` (pattern roles);
`docs/diagrams/class/eventbus.puml` (full package).

**Test:** `backend/internal/platform/eventbus/eventbus_test.go`, run with `go test -race`:
`TestPublishRoutesByEventName` (each event reaches exactly its subscribers),
`TestOnTypedHandler` (typed payload), `TestPublishIsAsync`, `TestDeliveryOrderPerSubscriber`,
`TestShutdownDrainsQueuedEvents`, `TestShutdownTimeout`, `TestHandlerFailuresAreIsolated`
(error and panic), `TestPublishContext`, `TestConcurrentPublishAndShutdown` (no races, nothing
accepted is lost).

**Why this pattern:**
- *Direct calls between modules* — simplest, but couples `bidding` to every listener and breaks
  the "modules don't import each other" rule.
- *Synchronous observer* (call handlers in a loop inside `Publish`) — no goroutines, but an SMTP
  timeout in `notification` would block bid placement and a panic would fail the request.
- *One goroutine per event* (`go h(e)`) — trivial, but loses ordering (a client could see a
  lower bid after a higher one) and has no back-pressure or clean shutdown.
- *External broker (NATS) or a Postgres outbox now* — durable, but extra infrastructure the MVP
  doesn't need. Keeping modules behind `Publisher`/`Subscriber` lets us switch later.
- *Observer interface with `Notify(Event)`* instead of a `Handler` func type — same pattern, but
  Go favours function types for one-method observers and they make `On[E]` straightforward.
