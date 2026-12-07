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
| Behavioral | Observer | `platform/eventbus` + subscribers (notification, ws hub, search, audit) | planned |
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

_No patterns implemented yet._
