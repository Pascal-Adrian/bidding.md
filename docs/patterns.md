# bidding.md — design patterns

Source of truth for the **TPSS report** (design patterns, `docs/report-tpss/`, chapters 04–06).
The architecture around these patterns is in [`architecture.md`](architecture.md).

The project uses **14 GoF patterns** (Singleton does not count). Each one is added here, with its
diagram in `diagrams/patterns/<pattern>.puml`, **in the same commit as the code** that implements
it. A pattern is only described once it exists in the code.

## Patterns

| Category | Pattern | Where | Status |
|---|---|---|---|
| Creational | Factory Method | `catalog`: listing types (EnglishAuction, BuyItNow, ReserveAuction) | implemented |
| Creational | Abstract Factory | `payment`: provider families (MAIB, Paynet, MIA) → Processor, Refunder, WebhookVerifier | implemented (three families over mock gateway clients; used by the checkout Facade for the buyer fee) |
| Creational | Builder | `catalog`/`vehicle`: `CarListingBuilder`, validation in `Build()` | implemented |
| Creational | Prototype | `catalog`: `Listing.Clone()` to relist unsold cars / seller templates | implemented (`catalog.CloneForRelist`, `vehicle.CarListing.CloneForRelist`; `POST /api/listings/{listingID}/relist`); seller templates planned |
| Structural | Adapter | `vehicle` (VIN decoder), `shipping`, `payment` gateways, BNM exchange-rate XML | implemented (VIN decoder, mock provider; BNM exchange-rate XML; payment: each family's products adapt its mock gateway client, see Abstract Factory); shipping planned |
| Structural | Decorator | `catalog`: listing promotions (Featured, Highlighted, Urgent); HTTP middleware | implemented: the HTTP middleware is the main example and runs on every request. Promotions are a second, tested example in the domain; no request uses them yet (buying one needs a payment flow) |
| Structural | Facade | `checkout`: `CheckoutFacade` (order + buyer fee payment + contacts + checklist; shipping later) | implemented (order on `AuctionWon`, buyer fee through the payment families gates the contacts, both confirmations sell the auction; [ADR 0008](adr/0008-checkout-fee-gates-contacts-both-confirm.md)) |
| Structural | Composite | `catalog`: category tree (Vehicles → Cars → Sedan …) | implemented |
| Structural | Proxy | caching proxy in front of the exchange-rate service | implemented (`money.CachedRates` in front of the BNM adapter: TTL, one fetch for concurrent misses, stale rates on failure) |
| Behavioral | Observer | `platform/eventbus` + subscribers (notification, ws hub, checkout, messaging, admin event log) | implemented (bus; subscribers: verification and reset emails, `live` → ws hub for live bids, `notification` in-app notifications, `checkout` orders, `messaging` deal threads and their WebSocket push, `admin` event log) |
| Behavioral | State | `auction`: lifecycle from Scheduled on, one type per state | implemented (transitions and events in the domain, stored by `PostgresRepository`, driven by `Scheduler` and `Service.AcceptBid`, [ADR 0003](adr/0003-auction-scheduler.md); negotiation offers, back-outs and second-chance offers with deadlines and endpoints, [ADR 0009](adr/0009-deals-after-bidding.md)). Review before approval stays in `catalog` ([ADR 0002](adr/0002-auction-starts-at-scheduled.md)) |
| Behavioral | Strategy | `bidding`: bid increment rules; `catalog`: fee per category | implemented (sale fees per category; bid increments per category, tiered by price) |
| Behavioral | Command | `bidding`: `PlaceBid`, `RetractBid`, `BuyNow` — executed under the auction's row lock, logged to `bid_commands`, replayable | implemented (commands, invoker, log and replay; `POST`/`DELETE /api/auctions/{auctionID}/bids`, `POST …/buy-now`) |
| Behavioral | Chain of Responsibility | `bidding`: bid validation chain (bidder verified → never backed out → not the seller → auction open → minimum increment → new-account bid limit) | implemented (two chains from the same handlers: `DefaultChain` for `PlaceBid`, `BuyNowChain` for `BuyNow`) |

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
| package function with a role in a pattern | class with «func» stereotype | e.g. `NewListing` |
| package | package | one box per Go package |
| exported / unexported name | `+` public / `-` private | |

## Creational

## Factory Method — Creational
**Problem:** a car can be sold three ways, and each way needs different prices and behaves
differently later. An **English auction** (no reserve) needs a start price, and the seller must
sell to the highest bidder. A **reserve auction** also needs a hidden reserve above the start
price, and sells only if the high bid reaches it (otherwise: negotiation). A **Buy-It-Now**
auction has a start price and a public buy-now price above it: until the first bid a buyer can
pay it and end the auction at once. It never has a reserve, because the public buy-now price
would cap the hidden reserve and give it away, so the seller picks one or the other. Whoever creates a listing (the sell
form through the builder, and the repository every time it loads a row) should ask
for "a listing of type X with these prices" and get back an object that already knows its rules,
without a `switch type` in each of those places.

**Where:** `backend/internal/catalog/listing.go` (`Listing`, `ListingFactory`, the three
factories and products, `NewListing`); `backend/internal/catalog/repository.go`
(`CreateListing`, `ListingByID`, `toListing`); `backend/internal/auction/repository.go`
(`toAuction`, a client in another module); `backend/internal/platform/money/money.go`
(`Money`, `Currency`); `backend/db/migrations/00007_listings.sql`;
`backend/db/queries/listings.sql`.

**How:**

| Factory Method role | Go type | Notes |
|---|---|---|
| Product | `Listing` interface | `Type`, `Core`, `Prices`, and the embedded `SaleTerms` (`BuyNowPrice`, `ReserveMet`) |
| ConcreteProduct | `*EnglishAuction`, `*ReserveAuction`, `*BuyItNow` | unexported fields, built only by their factory, so an invalid one can't exist |
| Creator | `ListingFactory` interface | declares the factory method `New(core Core, p Prices) (Listing, error)` |
| ConcreteCreator | `EnglishAuctionFactory`, `ReserveAuctionFactory`, `BuyItNowFactory` | each checks the prices its type needs and returns its product |
| Client | `NewListing`, `catalog.PostgresRepository`, `auction.PostgresRepository` | pick the creator for a `ListingType`; never name a concrete product |

Go has no subclasses to override a method, so each ConcreteCreator is its own (empty) struct
that implements the `ListingFactory` interface. The client keeps one creator per type in a map
and calls the factory method through the interface:

```go
var factories = map[ListingType]ListingFactory{
    TypeEnglishAuction: EnglishAuctionFactory{},
    TypeReserveAuction: ReserveAuctionFactory{},
    TypeBuyItNow:       BuyItNowFactory{},
}

func NewListing(t ListingType, core Core, p Prices) (Listing, error) {
    f, ok := factories[t]
    if !ok {
        // … a ValidationError with "type" and the errors of the fields every type has
    }
    return f.New(core, p)
}
```

A ConcreteCreator owns the rules of its type. The checks every type shares (title, seller,
category, currency) are plain helper functions the factories call (composition, not a base
class):

```go
func (ReserveAuctionFactory) New(core Core, p Prices) (Listing, error) {
    errs := ValidationError{}
    core = checkCore(core, errs)
    cur := checkCurrency(p.Currency, errs)
    checkPrice("startPrice", p.Start, errs)
    checkPrice("reservePrice", p.Reserve, errs)
    if p.Start > 0 && p.Reserve > 0 && p.Reserve <= p.Start {
        errs["reservePrice"] = "must be higher than the start price"
    }
    requireUnset("buyNowPrice", p.BuyNow, TypeReserveAuction, errs)
    checkScheduleShape(core.Schedule, errs)
    if err := errs.orNil(); err != nil {
        return nil, err
    }
    return &ReserveAuction{core: core,
        start:   money.Money{Amount: p.Start, Currency: cur},
        reserve: money.Money{Amount: p.Reserve, Currency: cur}}, nil
}
```

The products then differ in behaviour, not just data. `ReserveMet` compares the high bid with
the reserve for a reserve auction and is always true for the other two (no reserve).
`BuyNowPrice` gives the buy-now price only for Buy-It-Now. The auction module uses exactly these
two methods: when it loads an auction, it makes the listing's product with `catalog.NewListing`
and keeps it as `Details.Terms`, of the small interface `catalog.SaleTerms`. The auction states
then ask `Terms.ReserveMet(highBid)` when bidding ends and `Terms.BuyNowPrice()` when someone
buys. They never look at the type or at a reserve column, so a new listing type with its own
reserve or buy-now rule needs no change in `auction`.

**Storage.** One `listings` table holds the generic core, the `type` (enum `listing_type`) and
three nullable price columns in **minor units** (`start_price_minor`, `reserve_minor`,
`buy_now_minor`) with a `currency` (enum `currency_code`: `EUR` default, `USD`, `MDL`). The
`listings_prices_match_type` CHECK repeats the factories' price rules, so a row can't hold a
combination Go would reject. Going the other way, `toListing` rebuilds every loaded row
**through `NewListing`**: loading is the same code path as creating, and the repository gets
back the right concrete product without a `switch`. Amounts are `money.Money` values
(`internal/platform/money`: `int64` minor units + `Currency`, `Cmp` refuses to compare different
currencies), never floats.

**Diagram:** `docs/diagrams/patterns/factory-method.puml` (class diagram of the module:
`docs/diagrams/class/catalog.puml`)

**Test:** `backend/internal/catalog/listing_test.go`: `TestNewListingPicksTheFactory` (each
type gives its own concrete product, `BuyNowPrice`, list price and prices; empty currency
becomes EUR);
`TestNewListingValidation` (each factory's price rules, buy-now above the start and never with
a reserve, unknown type, core fields); `TestReserveMet` (English and Buy-It-Now always met,
reserve below/at/above, currency mismatch); `TestFactoriesRegistered` (the map and each factory's `Type()` agree).
`backend/internal/catalog/repository_test.go`: `TestPostgresRepositoryListings` (each type
stored and loaded back as the same concrete product with the same prices);
`TestListingsPriceConstraint` (the CHECK rejects bad combinations when Go is bypassed).
`backend/internal/platform/money/money_test.go`: currency parsing, `Cmp`, `String`.

**Why this pattern:**
- *One `Listing` struct with a `Type` field and `switch l.Type` wherever behaviour differs*:
  the simplest start, but the rules for each type end up spread over validation, `ReserveMet`,
  bidding and the UI mapping; a new type would mean finding every switch. (Turning Buy-It-Now
  from a fixed-price listing into an auction with a buy-now price only changed its own factory
  and product.)
- *A single constructor `NewListing` with the switch inside* (Simple Factory): one switch
  instead of many, but every type's rules sit in one function that grows with each type. With
  Factory Method each type's rules are in its own creator, and adding a type adds code instead of
  editing existing code.
- *Abstract Factory*: makes *families* of related objects (it is used for payment providers).
  A listing type produces one object, so a family interface would be empty ceremony.
- *Builder*: for assembling one complex object step by step (`vehicle.CarListingBuilder`, for
  the many car fields). It complements this pattern: the builder collects the fields, the
  factory for the chosen type makes the final listing (see the Builder section).

## Abstract Factory — Creational
**Problem:** Moldovan payments go through a few providers, each with its own API: **MAIB**
e-commerce (a card payment page), **Paynet** (wallet, cards and terminals) and **MIA**, the
national instant-payment system run by BNM (the customer scans a QR code in their bank app).
To take money the platform needs three things from a provider: start a charge, refund it, and
read the provider's callback (webhook) that says whether the customer paid. The three only
work together: a MAIB refund needs a MAIB payment ID, and only MAIB's verifier knows how MAIB
signs its callbacks (Paynet signs differently, with its own secret). Code that pays (checkout,
buying a promotion later) must use the three of **one** provider and never mix them, without a
`switch provider` in each place. Car payments are out of scope (the platform connects buyer
and seller), so every provider is a mock for now; the interfaces are what the rest of the code
depends on.

**Where:** `backend/internal/payment/domain.go` (abstract products, `ProviderFactory`, request
and result types, errors, `Providers`); one package per family, each with a ConcreteFactory and
three ConcreteProducts in `factory.go` and a mock gateway in `client.go`:
`backend/internal/payment/maib/`, `backend/internal/payment/paynet/`,
`backend/internal/payment/mia/`; `backend/internal/payment/internal/sandbox/ledger.go` (the
bookkeeping the three mocks share). Wired in `cmd/api` with a secret made at startup; the
checkout Facade charges the buyer fee through it, and verifies the webhooks with it.

**How:**

| Abstract Factory role | Go type | Notes |
|---|---|---|
| AbstractFactory | `payment.ProviderFactory` interface | `Provider()`, `NewProcessor()`, `NewRefunder()`, `NewWebhookVerifier()` |
| ConcreteFactory | `maib.Factory`, `paynet.Factory`, `mia.Factory` | each holds its family's gateway client and merchant secret and hands them to its products |
| AbstractProduct | `payment.Processor`, `payment.Refunder`, `payment.WebhookVerifier` interfaces | `Charge`, `Refund`, `Verify(header, body)` in the platform's vocabulary (`money.Money`, `Status`) |
| ConcreteProduct | `maib.Processor`, `maib.Refunder`, `maib.WebhookVerifier`; the same three in `paynet` and `mia` | unexported fields, so they can only be made by their factory, already bound to the family's client and secret |
| Client | `checkout.CheckoutFacade` (`PayFee`, `HandleWebhook`), `payment.Providers` | picks a family by name and never names a concrete type |

```go
type ProviderFactory interface {
    Provider() Provider
    NewProcessor() Processor
    NewRefunder() Refunder
    NewWebhookVerifier() WebhookVerifier
}

func (f *Factory) NewProcessor() payment.Processor { return &Processor{client: f.client} }
func (f *Factory) NewRefunder() payment.Refunder   { return &Refunder{client: f.client} }
func (f *Factory) NewWebhookVerifier() payment.WebhookVerifier {
    return &WebhookVerifier{secret: f.secret}
}
```

The families really differ, which is what the products hide. Each mock client answers in its
provider's vocabulary, and each product translates it (so every product is also an Adapter over
its family's client, as in the VIN decoder section):

| | MAIB | Paynet | MIA |
|---|---|---|---|
| Customer pays on | card page (`payUrl`) | Paynet page (`RedirectUrl`) | QR code (`qrAsText`) |
| Amount | decimal string `"125.50"` | minor units + numeric currency `498` | bani, no currency field |
| Currencies | EUR, USD, MDL | MDL only | MDL only |
| Errors | codes like `REFUND_AMOUNT_EXCEEDED` | numeric `Code` | dotted codes like `qr.notFound` |
| Callback signature | in the body: base64 HMAC-SHA256 of the raw `result` object | `X-Paynet-Signature` header: hex HMAC-SHA256 of the body | `X-MIA-Signature` header: base64 HMAC-SHA512 of the body |

All three map to the same `payment` errors (`ErrUnsupportedCurrency`, `ErrUnknownPayment`,
`ErrNotRefundable`, `ErrRefundTooLarge`, `ErrInvalidSignature`, `ErrMalformedWebhook`,
`ErrProvider` for a failing gateway), so the caller handles errors once for every provider.
Verifiers compare signatures with `hmac.Equal` (constant time) and check the signature
**before** parsing the payload. `payment.Providers` holds the configured factories by name
(`NewProviders`, `Get`), so a caller asks for "the MIA family" and gets three products that fit
together. Each mock client also has `Complete(ref, paid)`, which plays the customer and returns
the signed callback the provider would post, for tests and local demos.

**Diagram:** `docs/diagrams/patterns/abstract-factory.puml` (class diagram of the module:
`docs/diagrams/class/payment.puml`)

**Test:** `backend/internal/payment/family_test.go` runs the same client code against every
family: `TestFamilyPaymentFlow` (charge → callback → verified event → partial refund, a refund
over the rest refused, the rest refunded), `TestFamilyFailedPayment` (failed callback, refund
refused, unknown payment), `TestWebhookForgeries` (wrong secret, a changed body and garbage are
refused), `TestFamiliesDoNotMix` (a callback from one provider is refused by every other
provider's verifier, even with the same secret), `TestChargeCurrencies` (MAIB takes all three,
Paynet and MIA only MDL), `TestProviderFailure` (a failing gateway is `ErrProvider` wrapping the
cause), `TestProviders`. `backend/internal/payment/domain_test.go`: request validation.
`backend/internal/payment/maib/client_test.go`: `TestAmountFormat` (decimal strings ↔ minor
units without floats).

**Why this pattern:**
- *One `Gateway` interface with `Charge`, `Refund` and `Verify`, one struct per provider*:
  simpler, and close to what Abstract Factory gives here. It was rejected because the three
  jobs have different users and lifetimes: the checkout charges, an admin action refunds, the
  webhook handler only verifies (it should hold the secret, not a client that can move money).
  Separate products let each caller take only what it needs, and the factory still guarantees
  they come from one family.
- *Factory Method per product* (`NewMAIBProcessor`, `NewPaynetRefunder`…): each object would be
  created correctly, but nothing would stop a caller from pairing a MAIB processor with a Paynet
  verifier. The factory is the one place that decides the family.
- *A `switch provider` in the caller*: every place that pays would repeat it, and adding a
  provider would mean editing all of them. With the factory a new provider is a new package
  with a factory and three products; callers don't change.
- *Builder*: for assembling one complex object step by step; here each product is simple and
  the problem is keeping several of them consistent.

## Builder — Creational
**Problem:** a car listing has about twenty fields (make, model, year, mileage, fuel, gearbox,
drivetrain, body, engine cc and hp, colour, VIN, steering, region and sector, highlights,
description, seller, sale type and prices). They arrive bit by bit: the sell form has four
steps, the VIN autofill fills some of them first, and relisting starts from an existing car.
A constructor with twenty parameters would be unreadable and easy to call with two `int`s
swapped (`year`, `mileage`); a struct literal filled field by field would let an incomplete
or invalid car into the system. The listing must also be finished from what was collected:
its title is derived from the car, its category comes from the body type, and the catalog's
factory for the sale type must make the generic listing. All of that has to happen in one place,
and the seller needs *every* problem reported at once, not the first one.

**Where:** `backend/internal/vehicle/builder.go` (`CarListingBuilder`, `Build`);
`backend/internal/vehicle/domain.go` (`Car`, `Location`, the enums, `CarListing`,
`ValidationError`); `backend/internal/vehicle/regions.go` (`Regions`, `ChisinauSectors`);
`backend/internal/vehicle/service.go` (`build`, `PrefillFromVIN`: the Director) and
`backend/internal/vehicle/requests.go` (`CarListingRequest.apply`).

**How:**

| Builder role | Go type | Notes |
|---|---|---|
| Builder / ConcreteBuilder | `*CarListingBuilder` | one builder for one product, so no separate Builder interface (it would have a single implementation) |
| Product | `CarListing` | `Listing catalog.Listing` (generic core, made by the catalog's factory) + `Car` |
| Director | `vehicle.Service` (`build`, `PrefillFromVIN`) and `CarListingRequest.apply` | they know which steps to call and in which order; the builder knows how each part is made and checked |

There is no type called Director: in the GoF roles the Director is whoever drives the builder, and
here that is the service. It runs two constructions with the same builder. `build` (create and
update) applies every field of the request and finishes the product. `PrefillFromVIN` applies only
what the VIN decoder knows and stops there, so the form can show the values before the listing exists:

```go
func (s *Service) build(ctx context.Context, sellerID string, req CarListingRequest) (CarListing, error) {
    b, err := s.newBuilder(ctx) // a builder on the current Cars category
    if err != nil {
        return CarListing{}, err
    }
    return req.apply(b).Seller(sellerID).Build()
}
```

Each step records one value and returns the builder, so steps can be chained and called in any
order. Nothing is validated yet, so a half-filled builder (step 2 of the form) is fine:

```go
cl, err := vehicle.NewCarListingBuilder(cars). // cars = root.Find("cars"), a Composite node
    Seller(userID).
    Sale(catalog.TypeReserveAuction, catalog.Prices{Start: 1000000, Reserve: 1500000}).
    Make("Volkswagen").Model("Passat B8 Variant").Year(2018).MileageKm(148000).
    Fuel(vehicle.FuelDiesel).Gearbox(vehicle.GearboxAutomatic).Drivetrain(vehicle.DrivetrainFWD).
    Body("wagon").Engine(1968, 150).Color(vehicle.ColorGrey).VIN("WVWZZZ3CZJE123456").
    Steering(vehicle.SteeringLeft).Location("chisinau", "botanica").
    Highlights("2.0 TDI, DSG, full service history, one owner").
    Build()
```

`Build` is where the product is finished, and it is the only way to get one:

```go
func (b *CarListingBuilder) Build() (CarListing, error) {
    errs := ValidationError{}
    car := b.checkCar(errs) // every car field; a cleaned copy, b is not changed

    core := b.core
    core.Title = strings.TrimSpace(fmt.Sprintf("%d %s %s", car.Year, car.Make, car.Model))
    if id, ok := b.bodyCategory(car.Body); ok { // a leaf under Cars (Composite)
        core.CategoryID = id
    } else {
        errs["body"] = "must be a body type under Cars"
    }
    // … catalog.CheckScheduleStart: a proposed window starts in the future …

    listing, err := catalog.NewListing(b.listingType, core, b.prices) // Factory Method
    // … catalog.ValidationError fields are merged into errs …
    if err := errs.orNil(); err != nil {
        return CarListing{}, err
    }
    return CarListing{Listing: listing, Car: car}, nil
}
```

The seller's proposed auction window is one more step, `Schedule(catalog.Schedule)`. `Build`
checks that it starts in the future (`catalog.CheckScheduleStart`, with the builder's clock),
and the catalog factory checks its shape (both times or neither, 1–14 days; the same for
every sale type). The shape check is in the factory because the repository rebuilds stored rows
through it. The future-start check is not: a stored auction's start does pass.

The rules checked in `Build`: make 1–40 and model 1–60 characters; year 1950 to next year
(next year's models go on sale in autumn); mileage 0–2,000,000 km; fuel, gearbox, drivetrain,
colour and steering from fixed lists (one generic `checkEnum[T ~string]` for all of them);
engine 50–10,000 cc, or exactly 0 for an electric car; power 1–2,000 hp; VIN of 17 characters
without I, O or Q (ISO 3779; the check digit is only mandatory in North America, so it isn't
verified); a region from Moldova's list (Chișinău, Bălți, Gagauzia and the 32 raions); in
Chișinău one of its five sectors, elsewhere an optional locality of up to 60 characters;
highlights up to 100 characters. There is deliberately **no customs field**: every car sold is
customs-cleared. All errors come back in one `ValidationError` keyed by JSON field name
(`vin`, `engineCc`, `reservePrice`…), the car's and the catalog's together, so the form marks
every field in one round trip. `Build` doesn't change the builder: the seller fixes one field
and the form calls `Build` again.

Three patterns meet here: the **Builder** collects the fields and finishes the
listing, the **Composite** category tree turns the body slug into a category id, and the
**Factory Method** for the sale type makes the generic listing.

**Diagram:** `docs/diagrams/patterns/builder.puml` (class diagram of the module:
`docs/diagrams/class/vehicle.puml`)

**Test:** `backend/internal/vehicle/builder_test.go`: `TestBuildValidCarListing` (all steps →
title derived, wagon category id, `*catalog.ReserveAuction` from the factory, VIN upper-cased);
`TestBuildCollectsAllErrors` (an empty builder reports all 15 missing fields at once, car and
catalog); `TestBuildValidation` (one rule per case: year range, electric engine, VIN, Chișinău
sector, catalog price rules…); `TestBuildPerListingType` (each sale type gives its own product);
`TestBuildLeavesBuilderUnchanged` (fix and retry; two builds are independent);
`TestBuildWithoutCategories`. `backend/internal/vehicle/regions_test.go`: `TestRegions`.

**Why this pattern:**
- *A constructor `NewCarListing(make, model string, year, mileage, cc, hp int, …)`*: about
  twenty positional parameters, several of the same type, so swapped arguments compile; and the
  form can't hold a half-filled car between steps.
- *A `Car` struct literal plus a `Validate()` method* (the project's usual request style): fine
  for a single HTTP body, but nothing stops code from using the struct without calling
  `Validate`, and the derived parts (title, category, catalog listing) would have to be done by
  every caller. `Build` makes "validated and finished" the only way to get a `CarListing`.
- *Functional options (`NewCarListing(vehicle.WithMake("VW"), vehicle.WithYear(2018), …)`)*:
  idiomatic Go for optional settings with defaults, but here almost every field is required,
  the values arrive over several requests rather than in one call, and there is nothing to
  default.
- *A separate Director type*: the two step sequences need the service's collaborators (the category
  tree, the VIN decoder), so a Director would only wrap `vehicle.Service`. Relisting doesn't use the
  builder at all: it copies a finished product (Prototype).

## Prototype — Creational
**Problem:** an unsold car is usually listed again with the same sale type, prices, car,
description and photos, only a new auction window. Asking the seller to refill the four-step
sell form would be slow and error-prone. The code that relists only holds a `catalog.Listing`
interface: it doesn't know whether the listing is an `EnglishAuction`, a `ReserveAuction` or a
`BuyItNow`, and it shouldn't switch on the type to rebuild it (each new listing type would need
another case). The copy must also be independent: editing the new draft must never change the
unsold listing, whose page and history stay.

**Where:** `backend/internal/catalog/listing.go` (`Listing.Clone`, `CloneForRelist`, the three
concrete `Clone` methods); `backend/internal/vehicle/domain.go` (`CarListing.CloneForRelist`);
`backend/internal/vehicle/service.go` (`Service.Relist`, the client);
`backend/internal/catalog/service.go` (`CopyPhotos`); `backend/internal/auction/service.go`
(`Service.Relist`: Unsold → Relisted); `backend/cmd/api/relist.go` (adapts auction to vehicle).

**How:**

| Prototype role | Go type | Notes |
|---|---|---|
| Prototype | `catalog.Listing` interface, method `Clone() Listing` | declared next to the other methods every listing type has |
| ConcretePrototype | `*EnglishAuction`, `*ReserveAuction`, `*BuyItNow` | each copies itself; every field is a value (`Core`, `money.Money`), so a struct copy is a deep copy |
| Client | `vehicle.Service.Relist` (through `catalog.CloneForRelist`) | asks for a copy without knowing the concrete type. If copying the photos or the auction's answer fails, the new draft is deleted, even when the request was cancelled (`context.WithoutCancel`; `TestRelistInterrupted`) |

```go
func (a *ReserveAuction) Clone() Listing { c := *a; return &c }

// CloneForRelist: a clone as a new draft. The seller's choices stay; what belonged to the
// old listing (ID, review, auction window) goes.
func CloneForRelist(l Listing) Listing {
    c := l.Clone()
    core := c.Core()
    core.ID, core.CreatedAt = "", time.Time{}
    core.Status, core.RejectionReason = StatusDraft, ""
    core.Schedule = Schedule{}
    c.setCore(core) // unexported: only catalog's types are Listings
    return c
}
```

`vehicle.CarListing.CloneForRelist` clones the listing that way and copies the `Car` (a value).
`vehicle.Service.Relist` stores the clone as a new draft, copies each photo file
(`Storage.Copy`, so deleting a photo of the draft never removes the old listing's), and asks
the auction module to move the old auction Unsold → Relisted (State pattern, publishes
`AuctionRelisted`). If the auction refuses (not unsold, a second click), the draft is deleted
again, so a refusal leaves nothing behind. The seller then opens the draft in the sell form
(`/sell/{id}`), proposes a new window and submits it for review as usual.

**Diagram:** `docs/diagrams/patterns/prototype.puml` (class diagram of the module:
`docs/diagrams/class/catalog.puml`)

**Test:** `backend/internal/catalog/prototype_test.go`: `TestCloneForRelist` (for each type:
the clone has the same concrete type and prices, a new draft without ID, date or window, the
seller's choices kept; changing the clone leaves the original unchanged).
`backend/internal/vehicle/relist_test.go`: `TestRelist` (a new draft with the same car and
prices and its photos copied; the draft is deleted again when the auction isn't unsold;
another seller gets not found; a listing never approved can't be relisted).
`backend/internal/platform/storage/storage_test.go`: `TestLocalDiskCopy`.

**Why this pattern:**
- *Rebuild through the factory (`catalog.NewListing(l.Type(), l.Core(), l.Prices())`)*: works
  today because `Prices` is flat, but it couples relisting to the factory's input format and
  runs creation-time validation on data that is already valid; a type with state that isn't in
  `Prices` (a promotion, a template's notes) would be silently dropped. `Clone` lets each type
  copy all of itself.
- *A type switch in the relist code*: every new listing type would need a new case in a
  module that shouldn't know the types.
- *Copying rows in SQL (`INSERT … SELECT`)*: fast, but it moves domain rules (what is kept,
  what is reset) into a query, out of reach of unit tests, and skips the photo files.
- *Reflection-based deep copy*: no type safety, and it would copy what must be reset (ID,
  status) as well.

## Structural

## Adapter (VIN decoder) — Structural
**Problem:** the sell form has an "Autofill" button: the seller types the VIN and the form
fills make, model, year, fuel, gearbox, drivetrain, body, engine and power (design.md: "We
filled in N fields from the VIN"). That data comes from an external VIN decoding service, and
no provider is chosen yet (MVP: mock only). Such services answer in their own format, typically
a JSON list of `{"Variable", "Value"}` pairs where every value is a string in the provider's
vocabulary (`"Gasoline"`, `"Sedan/Saloon"`, `"Dual-Clutch Transmission (DCT)"`, `"1968.0"`),
and "VIN not found" arrives as an error code inside a successful answer. The vehicle module
works with typed values (`vehicle.FuelDiesel`, the `"wagon"` category slug, `1968` cc). It
must not depend on one provider's format, so the mock can be swapped for a real provider later
without touching the module.

**Where:** `backend/internal/vehicle/vin.go` (`VINDecoder`, `DecodedVIN`, `ErrVINNotFound`,
`ErrDecoder`, `NormalizeVIN`); `backend/internal/vehicle/service.go` (`Service.PrefillFromVIN`);
`backend/internal/vehicle/builder.go` (`CarListingBuilder.Prefill`);
`backend/internal/vehicle/vinmock/client.go` (the fake provider);
`backend/internal/vehicle/vinmock/adapter.go` (`Adapter`).

**How:**

| Adapter role | Go type | Notes |
|---|---|---|
| Target | `vehicle.VINDecoder` interface | `Decode(ctx, vin) (DecodedVIN, error)`, defined by the module that needs it (a port) |
| Adaptee | `vinmock.Client` | stand-in for the external provider: `DecodeVINValues(ctx, vin) ([]byte, error)` returns raw JSON in the provider's shape |
| Adapter | `vinmock.Adapter` | object adapter: holds a `*Client` and implements `VINDecoder` |
| Client | `vehicle.Service` | calls `Decode` through the interface; never imports `vinmock` |

The interface belongs to the consumer, not the provider (the Go habit "accept interfaces"):
`vehicle` declares what it needs, and the adapter in its own package implements it. Go
interfaces are satisfied implicitly, so the Adaptee needs no changes to fit. The adapter does the
translating in both directions. A `Decode` call becomes a `DecodeVINValues` call, and the answer
is unmarshalled, turned into a variable → value map and mapped field by field:

```go
func (a *Adapter) Decode(ctx context.Context, vin string) (vehicle.DecodedVIN, error) {
    raw, err := a.client.DecodeVINValues(ctx, vin)          // the Adaptee's own call
    if err != nil {
        return vehicle.DecodedVIN{}, fmt.Errorf("%w: %w", vehicle.ErrDecoder, err)
    }
    var resp response
    if err := json.Unmarshal(raw, &resp); err != nil { /* ErrDecoder */ }
    vars := /* Variable → Value, nulls skipped */
    if vars[varErrorCode] != errorCodeOK {
        return vehicle.DecodedVIN{}, vehicle.ErrVINNotFound // error code → domain error
    }
    return vehicle.DecodedVIN{
        Make:     makeName(vars[varMake]),                   // "VOLKSWAGEN" → "Volkswagen"
        Model:    strings.TrimSpace(vars[varModel] + " " + vars[varTrim]),
        Year:     atoi(vars[varModelYear]),
        Fuel:     fuel(vars[varFuelPrimary], vars[varFuelSecondary], vars[varElectrified]),
        Gearbox:  gearbox(vars[varTransmission]),            // DCT, CVT, AMT → automatic
        Body:     body(vars[varBodyClass]),                  // "Sedan/Saloon" → "sedan"
        EngineCC: round(vars[varDisplacementCC]),            // "1968.0" → 1968
        // …
    }, nil
}
```

Translation rules worth noting: the fuel comes from three provider variables (the electrification
level tells a hybrid from a plug-in hybrid from an electric car; a secondary LPG fuel means
`lpg`); every non-manual transmission is `automatic`, as on the sell form; body classes map to
the platform's body-type **category slugs**, so the prefilled body works with the Composite tree
and `CarListingBuilder.Build`. A value the adapter can't map (a body class with no category, a
fuel it doesn't know, `"1.6 L"` instead of a number) is left **unknown** (zero) instead of
failing: the seller fills one more field, the autofill still works. Errors are translated too:
an unknown VIN is `vehicle.ErrVINNotFound`; a provider failure (timeout, unreadable answer) is
wrapped in `vehicle.ErrDecoder`, so the form can say "fill it in by hand" or "try again".

The module uses the port in `Service.PrefillFromVIN`. It normalizes the VIN (a malformed one is
a `ValidationError` and never reaches the provider), calls `Decode`, and hands the result to
`CarListingBuilder.Prefill`, which sets the known fields and returns their names for the form.
The Builder still validates everything at `Build`. Before a listing exists, the form calls
`POST /api/listings/vin`: `Service.DecodeVIN` runs `PrefillFromVIN` on an empty builder and returns
the filled fields; the handler maps `ErrVINNotFound` to 404 `vin_not_found` and `ErrDecoder` to
502 `vin_decoder_failed` (`TestDecodeVINHandler` in `backend/internal/vehicle/handler_test.go`).

**Diagram:** `docs/diagrams/patterns/adapter.puml`

**Test:** `backend/internal/vehicle/vinmock/adapter_test.go`: `TestAdapterDecode` (five sample
cars: diesel/DCT, electric with no displacement, petrol + LPG, hybrid 4x4, plug-in hybrid with an
unmapped body class); `TestAdapterUnknownVIN` (error code → `ErrVINNotFound`);
`TestAdapterProviderFailure` (cancelled context → `ErrDecoder`);
`TestAdapterUnmappedValuesStayUnknown`; `TestMakeName`, `TestRound`; `TestAutofillThenBuild`
(service → adapter → builder prefill → `Build` succeeds).
`backend/internal/vehicle/service_test.go`: `TestPrefillFromVIN` (normalized VIN sent, known
fields set, the seller's other fields kept), `TestPrefillFromVINErrors` (malformed VIN never
reaches the decoder; not-found and provider errors leave the builder unchanged).

**Why this pattern:**
- *Call the provider directly from the vehicle service*: the provider's variable names and
  string vocabulary would spread into domain code, and replacing the mock with a real provider
  (or switching providers) would mean editing the module and its tests.
- *Make the provider return `DecodedVIN` itself*: impossible for a real third-party API; we only
  control our side, so the translation has to sit on our side, in one place.
- *Class adapter* (the adapter inherits from the Adaptee): Go has no inheritance. Embedding the
  `*Client` would also promote `DecodeVINValues` onto the adapter, leaking the provider's API, so
  the adapter holds it in an unexported field instead (object adapter).
- *Facade*: simplifies a whole subsystem behind a new interface. Here there is one call to make
  fit an interface that already exists (the Target), which is what Adapter is for.

## Adapter (BNM exchange rates) — Structural
**Problem:** prices are shown in EUR with the approximate lei amount next to them, and they
are set in EUR, USD or MDL, so the platform needs the official exchange rates. The National
Bank of Moldova (BNM) publishes them once a day as XML, in its own shape. The document is a
`ValCurs` with a `Date="08.12.2026"` attribute and one `Valute` per currency. In each `Valute`,
`Value` is how many lei `Nominal` units are worth, as a decimal string (`"20.1169"`;
`Nominal` is 10 or 100 for small currencies). The rest of the platform wants something else:
`money.ExchangeRates`, which holds exact fractions per currency (no floats, the money rule) and
a `time.Time`. It should never see XML. BNM has no rates before the day's publication, so
"today" may have to fall back to the previous day.

**Where:** `backend/internal/platform/money/exchange.go` (`RateProvider`, `ExchangeRates`);
`backend/internal/platform/money/bnm/adapter.go` (`Adapter`, the XML types, `translate`,
`parseRate`).

**How:**

| Adapter role | Go type | Notes |
|---|---|---|
| Target | `money.RateProvider` interface | `Latest(ctx) (ExchangeRates, error)`: lei per unit of EUR, USD (and MDL = 1) |
| Adapter | `bnm.Adapter` | holds an `*http.Client` and the endpoint URL; requests the XML, decodes it with `encoding/xml`, translates it |
| Adaptee | BNM's official exchange-rate service | `GET …/official_exchange_rates?get_xml=1&date=DD.MM.YYYY`, external; tests replace it with an `httptest` server that answers the real document shape |
| Client | `money.CachedRates` (the Proxy), and through it `money.Converter` and `GET /api/rates` | only know `RateProvider` |

Unlike the VIN adapter there is no Go client to wrap: the Adaptee is the HTTP service itself,
so the adapter's fields are the HTTP client and the URL. Its XML types mirror BNM's document,
and `translate` maps them to the Target's types:

```go
type valCurs struct {
    XMLName xml.Name `xml:"ValCurs"`
    Date    string   `xml:"Date,attr"`
    Valutes []valute `xml:"Valute"`
}

// parseRate reads "20.1169" lei per nominal "1" as the exact fraction 201169/10000 lei per unit.
func parseRate(value, nominal string) (money.Rate, error)
```

Translation rules worth noting:

- The **day** is today in Europe/Chisinau, not UTC (at 00:30 local time it is still yesterday
  in UTC).
- A day without EUR/USD entries is `money.ErrNoRate`, and the adapter tries up to 3 earlier
  days. A malformed answer (not XML, a bad date, a comma decimal, a zero `Nominal`) is
  `bnm.ErrBadResponse` and is not retried. Network failures and non-200 answers are
  `bnm.ErrUnavailable`.
- `Value` is checked against a strict decimal pattern and becomes `Num/Den` with `Den` =
  10^decimals × `Nominal`, so `"12.0456"` per 100 yen is exactly 120456/1000000 lei per yen.

**Diagram:** `docs/diagrams/patterns/adapter-bnm.puml`

**Test:** `backend/internal/platform/money/bnm/adapter_test.go`:
- `TestLatest`: the real document shape; the day is Chisinau's.
- `TestLatestFallsBack`: an unpublished day falls back to the previous days, at most 3.
- `TestLatestFailures`: malformed answers are `ErrBadResponse` and are not retried.
- `TestLatestUnavailable`: a 502 or a cancelled request is `ErrUnavailable`.
- `TestParseRate`, including `Nominal` 100 and the rejected formats.
- `TestBehindCache`: the adapter behind the Proxy, as `cmd/api` wires them; five conversions,
  one BNM request.

**Why this pattern:**
- *Parse the XML where rates are used*: BNM's element names and number format would spread
  over the code, and a second source (a commercial API, a fixed table for offline work) would
  mean editing every user. Behind `RateProvider` the source is replaceable, and the Proxy
  relies on exactly that.
- *Store the rates as `float64`*: simpler parsing, but money would stop being exact. The
  adapter produces fractions, and conversion runs in integers.

## Adapter (payment gateways) — Structural
**Problem and how:** each payment provider (MAIB, Paynet, MIA) has its own API: amounts as
decimal strings, minor units or bani; numeric or text error codes; different webhook
signatures. Each family's products (`maib.Processor`, `maib.Refunder`, `maib.WebhookVerifier`
and the same in `paynet` and `mia`) are object adapters. Their Targets are `payment.Processor`,
`payment.Refunder` and `payment.WebhookVerifier`, and their Adaptee is the family's gateway
`Client` (a mock for now). They translate requests, answers and error codes both ways, the way
`vinmock.Adapter` does. Because the products come in families that must not be mixed, they are
created by an Abstract Factory. The Abstract Factory section describes them in full, with the
vocabulary table, diagram (`docs/diagrams/patterns/abstract-factory.puml`) and tests
(`backend/internal/payment/family_test.go`). Shipping is planned and will get its own part here.

## Composite — Structural
**Problem:** listings are filed under categories that nest: Vehicles → Cars → Sedan, Hatchback,
SUV… (and later Vehicles → Motorcycles, or other top-level categories for the general
marketplace). Several features need the same questions answered about *any* category, at any
depth: render it with its subcategories (`GET /api/categories`, the filter menu), find a
category by slug (`/cars/suv` in a URL), and turn a chosen category into the set of body types
it covers (searching "Cars" must match every car, searching "SUV" only SUVs). Without a common
interface, every caller would need its own recursive walk with "is this a leaf or a branch?"
checks, and adding a level to the tree would mean changing all of them.

**Where:** `backend/internal/catalog/category.go` (`Category`, `Leaf`, `Group`, `BuildTree`);
`backend/internal/catalog/handler.go` (`toCategoryResponse`, a client);
`backend/internal/catalog/service.go` (`Service.Categories`);
`backend/db/migrations/00006_categories.sql` (the `categories` table and the seed);
`backend/db/queries/categories.sql`.

**How:**

| Composite role | Go type | Notes |
|---|---|---|
| Component | `Category` interface | `ID`, `Slug`, `Name`, `Children`, `Find`, `LeafSlugs` |
| Leaf | `*Leaf` | a category with no subcategories (a body type); `Children()` is `nil` |
| Composite | `*Group` | holds `children []Category`; `Add` appends; operations recurse into the children |
| Client | `catalog.Handler` (`toCategoryResponse`), `vehicle.CarListingBuilder` (body slug → category id), `BuildTree` | use only `Category` |

Shared fields (`id`, `slug`, `name`) live in an unexported `info` struct that both node types
embed, so `ID()`, `Slug()` and `Name()` are written once and promoted (Go has no base class).
The operations that differ are where the pattern happens: a `Group` delegates to its children
through the same interface, without knowing whether each child is a `Leaf` or another `Group`:

```go
func (g *Group) Find(slug string) (Category, bool) {
    if g.slug == slug {
        return g, true
    }
    for _, c := range g.children {
        if found, ok := c.Find(slug); ok { // the child decides how to search itself
            return found, true
        }
    }
    return nil, false
}

func (g *Group) LeafSlugs() []string {
    var slugs []string
    for _, c := range g.children {
        slugs = append(slugs, c.LeafSlugs()...)
    }
    return slugs
}

func (l *Leaf) LeafSlugs() []string { return []string{l.slug} }
```

The database stores the tree as an adjacency list (`categories.parent_id`), read flat with one
query. `BuildTree` assembles it: it sorts the rows by `position` then `id`, groups them by parent,
and recursively makes a `Group` for every row that has children and a `Leaf` for every row that
doesn't. It returns an unnamed root `Group` whose children are the top-level categories, so the
whole catalog is itself one `Category` (`root.Find("suv")` works from the top). Rows that don't
form a tree (missing parent, cycle, duplicate id) are counted as unreachable and rejected with
`ErrBrokenTree`. The HTTP handler is a client that renders any node the same way:

```go
func toCategoryResponse(c Category) categoryResponse {
    children := c.Children()
    resp := categoryResponse{ID: c.ID(), Slug: c.Slug(), Name: c.Name(),
        Children: make([]categoryResponse, len(children))}
    for i, child := range children {
        resp.Children[i] = toCategoryResponse(child)
    }
    return resp
}
```

Seeded tree: Vehicles → Cars → Sedan, Hatchback, Wagon, SUV, Coupe, Convertible, Minivan,
Pickup, Van. Clients refer to categories by `slug` (stable, URL-safe), not by `id`.

**Diagram:** `docs/diagrams/patterns/composite.puml` (class diagram of the module:
`docs/diagrams/class/catalog.puml`)

**Test:** `backend/internal/catalog/category_test.go`: `TestCompositeUniformTreatment` (`Find`
and `LeafSlugs` called the same way on the root, a group, a leaf and an empty group);
`TestBuildTree` (unordered rows → rows with children become `*Group`, others `*Leaf`, siblings
ordered by position then id); `TestBuildTreeBroken` (missing parent, cycle, self-parent,
duplicate and zero id → `ErrBrokenTree`); `TestGroupChildrenIsACopy`, `TestLeafHasNoChildren`.
`backend/internal/catalog/handler_test.go`: `TestCategoriesHandler` (nested JSON, leaves have
`"children": []`), `TestCategoriesHandlerErrors`. `backend/internal/catalog/repository_test.go`:
`TestSeededCategoryTree` (the migration's seed read from Postgres gives Vehicles → Cars → the nine
body types; needs `DATABASE_URL`).

**Why this pattern:**
- *One node struct with a `Children` slice and no interface*: simpler, and enough to render
  JSON, but every operation (`Find`, `LeafSlugs`, later counts per category) becomes a free
  function with its own recursion and `len(children) == 0` checks; the tree can't carry
  behaviour that differs between leaves and branches (listings attach only to leaves).
- *A fixed two-level model* (`Category` + `BodyType` tables and structs): matches today's data
  exactly but breaks as soon as a level is added (Vehicles → Cars → SUV → Compact SUV, or the
  marketplace's own trees), and every caller hard-codes the depth.
- *Recursive SQL (`WITH RECURSIVE`) for every question*: works for "all descendants of X", but
  puts tree logic in many queries and still needs a tree in Go to render the menu. The table is a
  handful of rows, so reading it flat and building the tree in Go is cheaper and testable without
  a database.
- *Storing materialised paths (`vehicles/cars/suv`) or nested sets*: faster subtree queries on
  big trees, but more complex writes; not needed for a small, rarely changing tree.

## Decorator (HTTP middleware) — Structural
**Problem:** every request needs the same cross-cutting work: an ID to match a user's bug report
to the logs, the client IP, one structured log line, protection against a panicking handler
taking down the response, browser security headers, and CORS for extra origins when configured.
Copying that into each handler (auctions, bids, messages…) would mix it with business
code and be easy to forget. It must be added around any handler without changing it, in a
chosen order, and each concern must be switchable on its own (CORS is off unless origins are
configured; the timeout is longer for photo uploads and never applies to `/ws`).

**Where:** `backend/cmd/api/routes.go` (`newRouter`, `corsMiddleware`: the chain);
`backend/internal/platform/httpx/middleware.go` (`SecurityHeaders`, `ExposeRequestID`: our own
decorators). The other concrete decorators are **library code we don't rewrite**: `RequestID`,
`ClientIPFromXFF` and `Timeout` from `github.com/go-chi/chi/v5/middleware`, `RequestLogger` from
`github.com/go-chi/httplog/v3` (logging + panic recovery), and `Handler` from
`github.com/go-chi/cors`. They are still the pattern: what we design is the chain (which
decorators, in which order, with which settings), and every one of them follows the same
`func(http.Handler) http.Handler` contract, so ours and the libraries' stack freely.
This is the project's main Decorator example: it runs on every request. The listing promotions
below show the object form of the pattern.

**How:**

| Decorator role | Go type | Notes |
|---|---|---|
| Component | `http.Handler` (`ServeHTTP(w, r)`) | the standard library interface everything implements |
| ConcreteComponent | a route handler, e.g. `httpx.Health(db, timeout)` (`http.HandlerFunc`) | the chi router itself is also an `http.Handler` |
| Decorator | middleware: `func(next http.Handler) http.Handler` | the returned closure **is** an `http.Handler` and **holds** `next` |
| ConcreteDecorator | `middleware.RequestID`, `middleware.ClientIPFromXFF(cidrs...)`, `httplog.RequestLogger(logger, opts)`, `httpx.ExposeRequestID`, `httpx.SecurityHeaders`, `cors.Handler(opts)`, `middleware.Timeout(d)` | each adds one behaviour before and/or after `next.ServeHTTP` |

Go has no classes to subclass, so a decorator is a function that takes the wrapped object and
returns a new one with the same interface. The closure keeps `next` (the "has-a" link of the
pattern) and is itself an `http.Handler` (the "is-a" link). Our `SecurityHeaders`:

```go
func SecurityHeaders(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        h := w.Header()
        h.Set("X-Content-Type-Options", "nosniff")                  // added behaviour…
        h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
        h.Set("Content-Security-Policy", "frame-ancestors 'none'")
        next.ServeHTTP(w, r)                                        // …then the wrapped handler
    })
}
```

Library decorators that need settings are *factories*: `ClientIPFromXFF(cidrs...)` and
`httplog.RequestLogger(logger, opts)` return the decorator. Stacking, in `newRouter` (chi's
`r.Use` registers them; the first is the outermost):

```go
r.Use(middleware.RequestID)                            // 1. ID into the context
r.Use(middleware.ClientIPFromXFF(cfg.TrustedProxies...)) // 2. client IP; XFF only from Caddy
r.Use(httplog.RequestLogger(logger, &httplog.Options{RecoverPanics: true /* … */}))
                                                       // 3. log line + panic → 500; needs 1, 2
r.Use(httpx.ExposeRequestID)                           // 4. X-Request-Id header + log attribute
r.Use(httpx.SecurityHeaders)                           // 5. on every response
if len(cfg.CORSAllowedOrigins) > 0 {
    r.Use(corsMiddleware(cfg.CORSAllowedOrigins))      // 6. before routing: preflight ≠ 405
}
r.Route("/api", func(r chi.Router) {
    r.Group(func(r chi.Router) {
        r.Use(middleware.Timeout(apiTimeout))          // 7. 10 s; never on /ws
        // routes…
    })
    // photo and avatar uploads: their own group with Timeout(catalog.UploadTimeout)
})
// = RequestID(ClientIP(httplog(ExposeRequestID(SecurityHeaders(CORS(router → Timeout(route)))))))
```

The order is part of the design: httplog must be inside RequestID and ClientIP to log their
values, and outside everything else so a panic anywhere further in is recovered and logged.
`ExposeRequestID` must be inside httplog because it writes to httplog's per-request context
(`httplog.SetAttrs`). Decorators 4 and 5 set headers *before* calling `next`, so the headers
survive even when the handler panics and httplog writes the 500. The same pattern appears one
level down: httplog wraps `http.ResponseWriter` with chi's `middleware.NewWrapResponseWriter` to
record the status and byte count that the plain interface doesn't expose.

**Diagram:** `docs/diagrams/patterns/decorator-middleware.puml`

**Test:** `backend/cmd/api/routes_test.go`: `TestMiddlewareStack` (a panicking route answers
500, the response has `X-Request-Id` and the security headers, and one ERROR log line carries
the same ID, which proves the order); `TestRequestIDFromProxy` (an ID from Caddy is kept);
`TestClientIP` (XFF believed only from a trusted proxy); `TestCORSMiddleware` (allowed origin gets
`Access-Control-Allow-Origin` + credentials; other origins and an empty list get none).
`backend/internal/platform/httpx/middleware_test.go`: `TestSecurityHeaders`,
`TestExposeRequestID`. The library decorators themselves are tested upstream.

**Why this pattern:**
- *Calling helpers inside every handler* (`logRequest(r)`, `defer recoverPanic(w)`): explicit,
  but repeated in every handler and easy to forget, and the handler can't stay pure business code.
- *A base handler struct that every handler embeds* (inheritance-style): Go has no virtual
  methods, so the base can't call back into the handler that embeds it. That would need Template
  Method, which this project rules out.
- *One big middleware doing everything*: fewer layers, but every concern is tied to the others
  and can't be reordered, reused or switched off (CORS only with origins, a longer Timeout for uploads, none on `/ws`).
- *Writing our own request ID / logging / recovery / CORS*: possible with the standard library,
  but chi and go-chi ship tested versions (chi's `RealIP` is a warning: it is deprecated as
  IP-spoofable, so choosing a decorator still takes care). We write our own only where no
  library fits: `SecurityHeaders` (three fixed headers) and `ExposeRequestID` (chi's `RequestID`
  doesn't send the ID back, and httplog doesn't log it).

The second example of this pattern, listing promotions, is in the next section.

## Decorator (promotions) — Structural
**Status:** a domain example, proved by tests. No endpoint or screen uses it yet, because selling
promotions needs a payment flow that is outside the MVP. The Decorator that runs in the
application is the HTTP middleware above.

**Problem:** sellers can pay to make a listing stand out: **Featured** (top of search and the
home page), **Highlighted** (a coloured card) and **Urgent** (an "urgent" badge). Each one
changes a few things about how the card looks and ranks, and adds its own fee, and a seller can
buy any combination. A type per combination (`FeaturedUrgentListing`…) would mean 8 types for
3 promotions and 16 for 4; flags with `if featured { … }` in the card code would spread
promotion rules into every place that shows a card. The card code should see one interface,
whatever was bought.

**Where:** `backend/internal/catalog/promotion.go` (`ListingCard`, `NewListingCard`,
`Featured`, `Highlighted`, `Urgent`, `Promote`).

**How:**

| Decorator role | Go type | Notes |
|---|---|---|
| Component | `ListingCard` interface | `Title`, `Badges`, `Highlighted`, `Boost` (search ranking), `PromotionFee` (EUR) |
| ConcreteComponent | `baseCard` (from `NewListingCard(l Listing)`) | the card of a listing with no promotion: no badges, boost 0, fee €0 |
| Decorator | a struct that **embeds** a `ListingCard` | embedding makes it a `ListingCard` (is-a) and keeps the wrapped card (has-a); methods it doesn't define are promoted from the wrapped card |
| ConcreteDecorator | `Featured`, `Highlighted`, `Urgent` | each overrides only what it changes, and adds its fee and boost to the wrapped card's |
| Client | `Promote(card, promos)` | wraps a card with what the seller bought: each promotion once, always in the same order |

In Go a decorator doesn't need a base class: embedding the interface gives it every method of
the card it wraps, and it redefines only the ones it changes. `Featured` changes the badges,
the boost and the fee; `Title` and `Highlighted` pass through untouched:

```go
type Featured struct {
    ListingCard // the wrapped card
}

func (f Featured) Badges() []Badge {
    return append([]Badge{BadgeFeatured}, f.ListingCard.Badges()...)
}
func (f Featured) Boost() int { return f.ListingCard.Boost() + featuredBoost }
func (f Featured) PromotionFee() money.Money {
    return addFee(f.ListingCard.PromotionFee(), featuredFee)
}
```

Stacking is wrapping: a featured, highlighted, urgent listing is
`Featured{Highlighted{Urgent{base}}}`, and its fee is €20 + €5 + €3 = €28 because each layer
adds its own to what the inner card returns. `Promote` builds that from the seller's choice,
applying each promotion once (a duplicated choice is not charged twice) and in a fixed order (so
the result doesn't depend on the order of the list), and rejects unknown names:

```go
card, err := catalog.Promote(catalog.NewListingCard(listing),
    []catalog.Promotion{catalog.PromoUrgent, catalog.PromoFeatured})
card.Badges()       // [featured urgent]
card.PromotionFee() // 23.00 EUR
```

Badges are keys (`featured`, `urgent`), translated by the frontend. Fees and boosts are
placeholders until the business sets them. **Not wired into the app yet:** only the tests call
`NewListingCard` and `Promote`. Buying a promotion, storing it and showing it on the cards are
planned; the decorators don't change for that.

**Diagram:** `docs/diagrams/patterns/decorator-promotions.puml`

**Test:** `backend/internal/catalog/promotion_test.go`: `TestPromote` (each promotion alone,
all three stacked, the same set in another order, duplicates charged once; the title passes
through every layer), `TestDecoratorsWrapAnyCard` (decorators composed by hand in an order
`Promote` doesn't use: each layer only relies on the card it wraps), `TestPromoteUnknown`.

**Why this pattern:**
- *A type per combination:* grows as 2ⁿ with the number of promotions.
- *Boolean flags on the listing* (`featured`, `highlighted`, `urgent`) read by the card code:
  every place that shows a card or adds up fees needs the same `if`s, and a new promotion
  touches all of them. With decorators, a new promotion is one new type and one line in
  `promotions`.
- *Strategy:* chooses one behaviour among several; promotions are not alternatives, they
  combine, which is what wrapping gives.
- Same pattern as the HTTP middleware above, in its object form: there the decorator is a
  function closing over `next`; here it is a struct embedding the wrapped card.

## Facade — Structural
**Problem:** completing a sale after the auction touches five parts of the system, in a fixed
order:
- **The order** has to exist: one per won auction.
- **The buyer fee** is calculated from the category's fee rule, on the price converted to EUR
  at the official rate.
- **A payment provider** charges the fee, in lei when the provider takes only lei.
- **The provider's signed callback** settles the charge, and only then are the parties'
  contacts revealed.
- **The auction is sold**, once both parties have ticked their checklist and confirmed the
  handover.

Without a single entry point, the HTTP handler and the event subscriber would each need to know
catalog's fees, money's rates, the payment families, the auction's states and the order table,
and to repeat the order of the calls in each place.

**Where:** `backend/internal/checkout/facade.go` (`CheckoutFacade`); its clients are
`backend/internal/checkout/handler.go` (`Handler`) and `backend/internal/checkout/events.go`
(the subscriber for `AuctionWon`, `BuyerBackedOut` and `AuctionUnsold`, one `eventbus.OnAny`
queue so they are handled in publish order). The subsystem ports are in `backend/internal/checkout/domain.go`:
`Repository`, `FeeCalculator`, `Converter` and `Sales`. Storage is
`backend/internal/checkout/repository.go`, `backend/db/migrations/00016_orders.sql` and
`backend/db/queries/orders.sql`. `cmd/api/main.go` wires the facade, and `cmd/api/devpay.go`
holds the development payment simulator. The added auction method is
`backend/internal/auction/service.go` (`Service.Sell`). The decisions are in
[ADR 0008](adr/0008-checkout-fee-gates-contacts-both-confirm.md).

**How:**

| Facade role | Go type | Notes |
|---|---|---|
| Facade | `checkout.CheckoutFacade` | one method per user action: `Start`, `Order`, `PayFee`, `HandleWebhook`, `SetStep`, `Confirm`, `BackOut` |
| Subsystem | `checkout.PostgresRepository` (through `Repository`) | orders, both checklists (bits), contacts read from `users` read-only |
| Subsystem | `catalog.Service` (through `FeeCalculator`) | the fee Strategy per category (Strategy section) |
| Subsystem | `money.Converter` (through `Converter`) | price → EUR, fee → MDL, with BNM rates behind the caching Proxy |
| Subsystem | `payment.Providers` | the family's Processor charges, its WebhookVerifier checks the callback (Abstract Factory section) |
| Subsystem | `auction.Service` (through `Sales`) | `Sell`: AwaitingCompletion → Sold under the row lock, publishes `AuctionSold`; `BuyerBackOut`: → BuyerBackedOut (State section) |
| Client | `checkout.Handler`, the `AuctionWon` subscriber | call the facade only |

The facade owns small interfaces for the subsystems it uses. `cmd/api` plugs the real
services into them, so `checkout` imports neither `catalog`'s service nor `money`'s cache. A
method like `PayFee` shows what the callers no longer need to know:

```go
func (f *CheckoutFacade) PayFee(ctx context.Context, orderID, userID string, provider payment.Provider) (Fee, error) {
    d, role, err := f.load(ctx, orderID, userID)              // order + caller's role
    … // buyer only; paid → ErrFeeAlreadyPaid; a fresh pending charge is returned as is
    factory, err := f.payments.Get(provider)                   // payment family
    fee, err := f.feeEUR(ctx, d)                               // rates → fee Strategy
    charge, err := factory.NewProcessor().Charge(ctx, req)
    if errors.Is(err, payment.ErrUnsupportedCurrency) {        // Paynet, MIA: lei only
        req.Amount, err = f.rates.Convert(ctx, fee, money.MDL)
        charge, err = processor.Charge(ctx, req)
    }
    o, err := f.orders.StartFee(ctx, d.ID, Fee{…charge…}, f.now().UTC())
    return o.Fee, err
}
```

The handler only decodes the request, calls the facade and maps its errors in `writeError`
(the one place where checkout errors become HTTP answers):

```go
func (h *Handler) Confirm(w http.ResponseWriter, r *http.Request) {
    id, ok := identity(w, r)
    if !ok {
        return
    }
    v, err := h.checkout.Confirm(r.Context(), chi.URLParam(r, "orderID"), id.UserID)
    h.respond(w, r, v, err)
}
```

The rules the facade applies across the subsystems:
- **Fee first:** the fee gates the contacts and the checklist (`checkOpen`).
- **Confirming:** needs steps 1–4 done, and only the second confirmation calls
  `auction.Service.Sell`. `Sell` does nothing on an auction that is already sold, so if closing
  fails after the confirmations are stored, `RecoveryJob` finishes it within a minute (ADR 0016).
  The three steps can't be one transaction, because each module commits its own.
- **Webhooks:** checked by the provider's own verifier. A callback for a charge settled
  already, or a different amount, is logged and ignored. A paid charge that a newer one
  replaced (the buyer paid on an old page) becomes the fee if the fee is still unpaid
  (`SettleLateFee`); if it was paid already, the late charge is refunded through the same
  family's `Refunder`, so the buyer never pays twice.
- **Closed deals:** when a moderator closes the deal, the paid fee is marked `refund_due` with the
  cancellation, refunded through the family that took it (`RefundDue`, `refund.go`), and retried by
  `RefundJob` until it is done. A buyer who backs out doesn't get it back (ADR 0018).
- **Pending charges:** returned as they are (a double click starts no second payment), and
  replaced after `ChargeExpiry` (30 min).
- **Second-chance buyer:** `Start` refuses (`ErrConflict`) when the auction's open order
  belongs to another buyer, so the new buyer never inherits the previous one's order.
- **Races:** every write is a conditional `UPDATE`. One that matches no row means the order
  changed between the read and the write, and comes back as `ErrConflict`.
- **Who confirms last:** when both parties confirm at the same moment, the row lock serialises
  the two `UPDATE`s, so exactly one of them sees both confirmations and closes the sale.

**Diagram:** `docs/diagrams/patterns/facade.puml`. Class diagram:
`docs/diagrams/class/checkout.puml`. Sequence: `docs/diagrams/sequence/checkout.puml`.
Activity: `docs/diagrams/activity/checkout.puml`.

**Test:** `backend/internal/checkout/facade_test.go` runs the facade over a fake repository
(it applies the same conditions as the SQL), the real mock payment families and the real cars
fee Strategy:
- `TestStart`: one order per auction.
- `TestContactsAfterFee`: no contacts before the fee is paid; the buyer sees the quote; a
  stranger gets 404.
- `TestPayFeeProviders`: €438 through MAIB in EUR, and 8,811.20 lei through Paynet and MIA.
- `TestPayFeeRules`: the seller and strangers are refused, an unknown provider is a validation
  error, a double click returns the same charge, a new charge replaces it after
  `ChargeExpiry`, paying twice is refused.
- `TestReplacedChargePaid`: a replaced charge that failed changes nothing, one that was paid
  becomes the fee, and a charge paid after that is refunded in full (a resent callback
  doesn't refund twice). `TestStartOtherBuyersOpenOrder`: an `AuctionWon` for another buyer
  while an order is open is `ErrConflict`.
- `TestClosedDealRefundsFee`: the refund stays due while the provider is down, then is made once, in
  full. `TestRefundAlreadyMade`: one that was made but not recorded is only recorded.
- `TestPayFeeRatesUnavailable`.
- `TestWebhookHandling`: a failed payment is retried; callbacks sent to the wrong provider,
  with a mismatching amount, or repeated, change nothing.
- `TestChecklistAndConfirm`: step order, confirming too early, the first confirmation doesn't
  sell, the second does, a failed closing is retried, and completing is idempotent.
- `TestRecoveryJobOpenOrders` (`recovery_test.go`): a sale whose closing failed is completed, an order
  on a deal that ended is cancelled, with the fee refunded or kept.
- `TestBackOut`: only the buyer; the auction is told first (if it refuses, the order stays);
  the order is cancelled with its contacts hidden and the fee kept; a second-chance buyer gets
  a new order. `TestBuyerBackedOutEvent`: a moderator's back-out cancels the order through
  the bus.

`handler_test.go`, `TestHandler`: JSON shape (the seller sees only the fee status), 401, 403,
404, 409 and 422, and a tampered webhook (400) against a genuine one (204).
`repository_test.go`: `TestPostgresRepository` (the conditional updates in Postgres),
`TestPostgresSettleLateFee` and `TestOrdersConstraints`. `backend/internal/auction/service_test.go`, `TestServiceBuyNow`:
`Sell` → Sold + `AuctionSold`, and selling again does nothing. `backend/cmd/api/routes_test.go`:
the checkout routes need a session, the webhook is public, and `TestDevPayments`.

**Why this pattern:**
- *Let the handler call the subsystems itself*: the call order (rates before the fee, the fee
  before the charge, verification before the settlement, `Sell` before completing) would be
  repeated in the handler and the event subscriber, and every caller would depend on five
  packages. The facade is the one place that knows the order.
- *Events between the subsystems* (e.g. a `BuyerFeePaid` event that opens the order): the
  checkout steps are a synchronous conversation with the user (pay, then be sent to the
  provider, then see the contacts), so the answer must come back in the same request.
  Events stay the way other modules react: `AuctionWon` starts checkout, and `AuctionSold`
  (published by the auction) tells notification.
- *Mediator*: coordinates objects that know the mediator and talk through it in both
  directions. Here the subsystems don't know checkout at all; only the facade calls them, in
  one direction.
- *Adapter*: makes one existing interface fit another. The facade defines a new, simpler
  interface over several subsystems.

## Proxy — Structural
**Problem:** every price on the site is converted with the official exchange rates (BNM, see
the Adapter section). BNM sets them once a day, but a search page shows 24 cards, every visitor
loads `GET /api/rates`, and `catalog.RatesJob` asks every 10 minutes. Asking BNM
each time would make every page as slow as BNM and every BNM outage a site outage. Callers
should not have to know any of this: they ask a `RateProvider` for the rates and get them.

**Where:** `backend/internal/platform/money/cache.go` (`CachedRates`); the Subject is in
`backend/internal/platform/money/exchange.go` (`RateProvider`). Wired in
`backend/cmd/api/main.go`:
`money.NewCachedRates(bnm.NewAdapter(cfg.BNMURL, …), cfg.RatesTTL)`, warmed in the background
at startup.

**How:**

| Proxy role | Go type | Notes |
|---|---|---|
| Subject | `money.RateProvider` interface | `Latest(ctx) (ExchangeRates, error)` |
| RealSubject | `bnm.Adapter` | the slow, failure-prone HTTP call to BNM |
| Proxy | `money.CachedRates` | implements `RateProvider` and holds the RealSubject behind the same interface |
| Client | `money.Converter` (`ToEUR`, `Display`), `money.RatesHandler` (`GET /api/rates`), `catalog.RatesJob` (refreshes the stored EUR prices) | given the proxy in `cmd/api`; they can't tell it from the adapter |

It is a **caching proxy** (a kind of smart reference): it controls access to the real subject
and adds behaviour around it without changing its interface:

```go
func (c *CachedRates) Latest(ctx context.Context) (ExchangeRates, error) {
    c.mu.Lock()
    defer c.mu.Unlock()
    now := c.now()
    age := now.Sub(c.fetchedAt)
    if c.have && age < c.ttl {
        return c.copy(), nil                       // fresh: from memory
    }
    if now.Before(c.retryAt) { … }                 // failed a moment ago: don't hammer BNM
    fresh, err := c.upstream.Latest(ctx)           // the real subject
    if err == nil { /* cache it */ return c.copy(), nil }
    if ctx.Err() == nil { c.retryAt, c.lastErr = now.Add(c.retryAfter), err }
    if c.have && age < c.maxStale {
        return c.copy(), nil                       // stale but usable
    }
    return ExchangeRates{}, fmt.Errorf("%w: %w", ErrRatesUnavailable, err)
}
```

What it adds, in order:

- **TTL:** fresh rates are answered from memory (`RATES_TTL`, 1 h by default).
- **One fetch for concurrent misses:** the fetch runs under the mutex, so callers that miss at
  the same time wait for that one request instead of each calling BNM. The adapter's HTTP
  timeout (5 s) bounds the wait.
- **Stale on failure:** while BNM fails, the last good rates are served for up to
  `DefaultMaxStale` (72 h).
- **Back-off:** after a failure, BNM is asked again at most every `DefaultRetryAfter` (1 min),
  even when nothing is cached. A caller cancelling its own request doesn't count as a BNM
  failure.
- **Copies:** each answer gets its own copy of the rate map, so a caller can't change the
  cache.

The clock is a field (`now func() time.Time`), so tests move time instead of sleeping.
[ADR 0007](adr/0007-exchange-rates-bnm-cached-converted-in-browser.md) records why rates are
cached in memory and converted in the browser.

**Diagram:** `docs/diagrams/patterns/proxy.puml`

**Test:** `backend/internal/platform/money/cache_test.go`:
- `TestCachedRatesTTL`: one call within the TTL, a new one at 60 min.
- `TestCachedRatesStaleOnError`: stale rates while BNM fails, no retry within a minute, an
  error past `MaxStale`, recovery.
- `TestCachedRatesColdFailure`: with nothing cached, the error is returned and BNM is not
  called again within a minute.
- `TestCachedRatesCallerCancelled`.
- `TestCachedRatesCopies`.
- `TestCachedRatesOneFetchForConcurrentMisses`: 20 goroutines, 1 provider call.

`backend/internal/platform/money/bnm/adapter_test.go`: `TestBehindCache` (proxy + real adapter
against a fake BNM server).

**Why this pattern:**
- *Cache inside the adapter*: mixes two jobs (translating BNM, deciding when to call it). Each
  would be harder to test, and a second rate source would have to re-implement the caching.
  As a proxy, the caching works in front of any `RateProvider`.
- *Cache in each caller* (the handler, the converter): duplicated logic, and several caches
  that can disagree about today's rate.
- *Decorator*: has the same structure (wraps an object behind its own interface). The intent
  differs: a decorator adds responsibilities the caller asks for (promotions add badges and
  fees), while this proxy controls access to an expensive real subject (when to call it, what
  to answer when it fails). The caller sees the same rates either way.
- *Only a background refresher that polls BNM on a timer*: still needs the stale and back-off
  rules for failures. `catalog.RatesJob` runs on a timer, but it asks through the proxy like any
  other client, so those rules stay in one place.

## Behavioral

## Observer — Behavioral
**Problem:** many parts of bidding.md must react when something happens in another module. When a
bid is placed, the outbid user gets an in-app notification (an email is planned), every browser
watching the auction gets the new price over WebSocket, and the moderators' event log records it. If
`bidding` called each of them directly it would import `notification`, `ws`, `admin`… — the
modular monolith forbids modules importing each other, and every new listener would mean editing
the publisher. The publisher must not know who is listening, and a slow listener (sending email)
must not slow down the HTTP request that placed the bid.

**Where:** `backend/internal/platform/eventbus/eventbus.go` (bus, `On` helper);
wired in `backend/cmd/api/main.go`. First concrete observer:
`backend/internal/user/verification.go` (`Service.SubscribeVerification` emails a verification
code on `user.UserRegistered`); `backend/internal/user/password_reset.go`
(`Service.SubscribePasswordReset` emails a reset code on `user.PasswordResetRequested`);
`backend/internal/live/live.go` (`live.Subscribe` pushes
`auction.AuctionStarted`, `bidding.BidPlaced`, `bidding.BidRetracted`, `auction.AuctionExtended`
and `auction.AuctionEnded` to browsers through the WebSocket hub in
`backend/internal/platform/ws/hub.go`); `backend/internal/notification/events.go`
(`Service.Subscribe` stores an in-app notification per recipient on eight bidding and auction
events); `backend/internal/messaging/events.go` (`Service.Subscribe` opens, closes and flags deal
threads on four auction events and checkout's `DealOverdue`; `Push` forwards `MessageSent` to
the thread's WebSocket topic); `backend/internal/admin/events.go` (`Service.SubscribeEventLog`
stores every event in `event_log` through `SubscribeEvery`). Subscribers whose work must not be lost wrap it in
`eventbus.Retry` (`retry.go`), since the bus delivers each event once; for the events a sale
depends on, sweeps also redo the work of an event lost in a crash
([ADR 0016](adr/0016-recovery-sweeps-for-lost-events.md)). Each
module declares its events in its own `events.go`.

**How:**

| Observer role | Go type | Notes |
|---|---|---|
| Subject (interface) | `eventbus.Bus` = `Publisher` + `Subscriber` + `Shutdown` | modules depend only on `Publisher` or `Subscriber` |
| ConcreteSubject | `*eventbus.InProcessBus` | keeps `subs map[string][]*subscription`; replaceable by a NATS-backed `Bus` |
| Observer | `eventbus.Handler` — `func(ctx context.Context, e Event) error` | a function type instead of a one-method interface (idiomatic Go) |
| ConcreteObserver | a module's handler func, registered with `Subscribe` or the generic `On[E]` (one event type), or `SubscribeAll` / `OnAny` (several types, one queue) | `user.verification` (on `UserRegistered`), `user.reset_code` (on `PasswordResetRequested`), `live` (on `AuctionStarted`, `BidPlaced`, `BidRetracted`, `AuctionExtended`, `AuctionEnded` → `ws.Hub.Broadcast`), `notification` (on `BidPlaced`, `AuctionWon`, `AuctionSold`, `ReserveNotMet`, `NegotiationOfferMade`, `SecondChanceOffered`, `SecondChanceAccepted`, `AuctionUnsold` → in-app notifications), `checkout` (on `AuctionWon`, `BuyerBackedOut`, `AuctionUnsold` → orders), `messaging` (on `ReserveNotMet`, `AuctionWon`, `BuyerBackedOut`, `AuctionUnsold`, `DealOverdue` → threads; on `MessageSent` → `ws.Hub.Broadcast`), `admin.event_log` (every event, via `SubscribeEvery` → `event_log`), `auction` (on `ListingApproved` → creates the auction) |
| attach / notify | `Subscribe(eventName, subscriber, h)`, `SubscribeAll(eventNames, subscriber, h)`, `SubscribeEvery(subscriber, h)` (all events, whatever the name) / `Publish(ctx, e)` | detach is not needed: subscriptions live as long as the process |
| state passed to observers | an `Event` value (`EventName() string`) | push model: the event carries its payload, observers don't call back into the subject |

Two Go-specific choices. **Asynchronous notification:** each subscription has its own buffered
channel and goroutine, so `Publish` returns as soon as the event is queued; one subscriber sees
events in publish order, a slow or panicking subscriber doesn't affect the others. Two
subscriptions are independent, so an observer that needs several event types in publish order
(`live`: bids, extensions and the end of an auction, in the order they were published) attaches
them as one subscription with `SubscribeAll`: one queue under several names. Publish order is
not commit order when two goroutines publish (a bid request and the scheduler), so the browser
treats `auction_ended` as final. **Typed
events:** the generic `On[E Event]` wraps a `func(ctx, E) error` into a `Handler`, so a
subscriber receives its concrete struct with no type assertion, and the event name comes from
`E` itself (so it can't be misspelled):

```go
// Notify (Subject side): queue e for every handler of e.EventName(), don't wait for them.
// First every queue with room, then wait for the full ones, so a slow subscriber never holds
// up the ones after it in the list.
d := delivery{ctx: context.WithoutCancel(ctx), event: e}
var full []*subscription
for _, s := range subs {
    select {
    case s.queue <- d: // buffered channel, drained by the subscription's goroutine
    default:
        if s.dropWhenFull { … continue } // SubscribeEvery: dropped with a warning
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

// Attach (Observer side), with the typed helper:
eventbus.On(bus, "notification", func(ctx context.Context, e bidding.BidPlaced) error { … })
```

**The ws hub: observers outside the process.** `live` is an ordinary ConcreteObserver of the
bus, and its handlers forward each event to `ws.Hub`, which plays the Subject a second time, for
browsers: a WebSocket connection *attaches* by sending `{"type":"subscribe","topic":"auction:<id>"}`
and *detaches* with `unsubscribe` or by closing — here detach matters, because browsers come and
go all the time. `Hub.Broadcast(topic, msg)` is *notify*: it encodes the message once and queues
it on every subscribed connection's own buffered channel, drained by that connection's writer
goroutine. The same rule as the bus applies — a slow observer must not hold up the others — but
a browser can't be waited for, so instead of back-pressure a connection whose queue is full is
disconnected (it reconnects and refetches). The hub knows nothing about auctions: `live` owns the
topic names, decides which topics a browser may join (`live.AllowTopic`) and maps events to
messages without bidder IDs or the reserve.

```go
// live (ConcreteObserver of the bus, one subscription for five events) → hub (Subject for browsers)
eventbus.OnAny(sub, "live", func(_ context.Context, e eventbus.Event) error {
    switch e := e.(type) {
    case bidding.BidPlaced:
        return b.Broadcast(AuctionTopic(e.AuctionID), bidPlacedMessage(e))
    case auction.AuctionStarted, bidding.BidRetracted, auction.AuctionExtended, auction.AuctionEnded: …
    }
}, auction.AuctionStarted{}, bidding.BidPlaced{}, bidding.BidRetracted{},
    auction.AuctionExtended{}, auction.AuctionEnded{})

// ws.Hub.Broadcast: notify every connection subscribed to the topic, never block.
for c := range h.topics[topic] {
    select {
    case c.send <- b:
    default:
        c.kick(websocket.StatusPolicyViolation, "too slow")
    }
}
```

**An observer of everything.** The admin event log must see events that don't exist yet, so it
can't list names. `SubscribeEvery` attaches one subscription to a separate list (`every`), and
`Publish` notifies `slices.Concat(subs[name], every)`: same queue and order as any other
subscriber, but no back-pressure: an observer of the whole app must never hold up a publisher
(a retrying event-log write would otherwise stall bids and the scheduler), so an event that finds
its queue full is dropped for it (`subscription.dropWhenFull`) with a warning. `Subscribe`, `SubscribeAll` and `SubscribeEvery` share one helper, `add`, which
takes the "where to register" step as a closure, so validation and starting the goroutine are
written once.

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
accepted is lost). With a real subscriber: `TestSubscribeVerificationOnRegister`
(`backend/internal/user/verification_test.go`) — registering publishes `UserRegistered` and the
code email is sent asynchronously. Live updates: `TestSubscribe_BroadcastsAuctionEvents`
(`backend/internal/live/live_test.go`) — each published event reaches the auction's topic as the
expected JSON, with no bidder ID; `TestHub_SubscribedClientGetsBroadcasts`, `TestHub_Unsubscribe`,
`TestHub_SlowClientIsKicked`, `TestHub_Shutdown` (`backend/internal/platform/ws/hub_test.go`) —
attach, detach, a slow observer is dropped instead of blocking, and every browser is told
"going away" on shutdown; `TestWebSocketRoute` (`backend/cmd/api/routes_test.go`) — the same
through the real router. Deal threads: `TestSubscribe` (`backend/internal/messaging/events_test.go`)
— one auction's events, published in order on a real bus, open, keep, close and flag the right
threads; `TestPush` and `TestAllowTopic` — new messages reach `thread:<id>`, which only the
thread's parties and moderators may join (`TestHub_AllowTopicSeesRequestValues` in the hub);
`TestRetry` (`eventbus/retry_test.go`). Observer of everything: `TestSubscribeEveryGetsAllEvents`,
`TestSubscribeEveryNeverBlocksPublish` (a stuck subscriber loses events, `Publish` never waits)
and `TestSubscribeEveryValidation` (`eventbus_test.go`); `TestSubscribeEventLog`
(`backend/internal/admin/service_test.go`) — events published on a real bus reach the event log;
`TestEventLog` — each is stored as JSON, chat messages left out.

**Why this pattern:**
- *Direct calls between modules* — simplest, but couples `bidding` to every listener and breaks
  the "modules don't import each other" rule.
- *Synchronous observer* (call handlers in a loop inside `Publish`) — no goroutines, but an SMTP
  timeout in `notification` would block bid placement and a panic would fail the request.
- *One goroutine per event* (`go h(e)`) — trivial, but loses ordering (a client could see a
  lower bid after a higher one) and has no back-pressure or clean shutdown.
- *External broker (NATS) or a Postgres outbox now* — durable, but extra infrastructure the MVP
  doesn't need. Keeping modules behind `Publisher`/`Subscriber` lets us switch later.
- *The hub subscribing to the bus itself* — one package fewer, but `platform/ws` would import
  `bidding` and `auction` (platform code must not depend on modules) and every new live event
  would edit the hub. With `live` in between, the hub stays a generic topic broadcaster that
  notifications and deal messages can reuse.
- *Observer interface with `Notify(Event)`* instead of a `Handler` func type — same pattern, but
  Go favours function types for one-method observers and they make `On[E]` straightforward.

## State — Behavioral
**Problem:** after a listing is approved its auction goes through twelve states: scheduled, live,
extended by a late bid, ended, then one of several deal outcomes (awaiting completion,
negotiation when the reserve wasn't met, buyer backed out, second-chance offer to the next
bidder, sold, unsold, relisted), or cancelled before it starts. Each operation (start, bid, end,
sell, back out, accept…) is allowed in only a few of them and does something different in each:
a bid in an active auction may extend it, a bid after the end must be refused, `Accept` takes
the other party's offer in a negotiation, but on a second-chance offer the offered bidder's word
(and also the seller's when the offer is below the reserve). Written as `switch auction.Status`
in every operation, the rules end up spread over seventeen functions, and a new state means editing
all of them.

**Where:** `backend/internal/auction/state.go` (`State`, `refuseAll`, the twelve concrete
states), `backend/internal/auction/domain.go` (`Auction`, the Context; `Details`, `Outcome`,
`StateName`), `backend/internal/auction/events.go` (one event per transition),
`backend/db/migrations/00011_auctions.sql` (`auctions.state`) and
`00017_auction_deals.sql` (the deal's offer, deadline and back-outs), `00022_second_chance_seller.sql`
(a second-chance offer may hold the first acceptance). Clients of the context:
`backend/internal/auction/service.go` (`Advance`, `AcceptBid`, `BuyNow`, `Sell`, and the deal
operations `MakeOffer`, `Accept`, `Decline`, `BackOut`, `BuyerBackOut`, `OfferSecondChance`,
`ExtendNegotiation`, `MarkUnsold`), driven by `backend/internal/auction/scheduler.go`,
`handler.go` (the parties' deal endpoints), checkout (the buyer's back-out, the sale) and
messaging (moderators' actions, [ADR 0010](adr/0010-deal-messaging.md), through the
`messaging.Deals` port: the moderator can only ask, the current state decides); `repository.go` stores the state name and rebuilds the state with
`Restore`. The deal decisions are in [ADR 0009](adr/0009-deals-after-bidding.md).

**How:**

| State role | Go type | Notes |
|---|---|---|
| Context | `*Auction` | holds `details Details`, `state State` and the recorded events; its public methods (`Start`, `OnBid`, `End`, `Settle`, `Sell`, `BackOut`, `OfferSecondChance`, `MakeOffer`, `Accept`, `Decline`, `Expire`, `ExtendNegotiation`, `MarkUnsold`, `Relist`, `Cancel`, `BuyNow`, `OnBidsWithdrawn`) hand the call to the current state |
| State | `State` interface | `Name()` plus one unexported method per operation, taking the context: `start(a *Auction, now time.Time) error` |
| ConcreteState | `scheduled`, `active`, `extended`, `ended`, `awaitingCompletion`, `negotiation`, `buyerBackedOut`, `secondChanceOffer`, `unsold`, `sold`, `relisted`, `cancelled` | empty structs; each defines only the operations it allows |
| default behaviour | `refuseAll`, embedded in every state | refuses every operation with `ErrInvalidTransition` |
| transition | `Auction.moveTo(next State, e eventbus.Event)` | called by a state: sets the next state and records the event |

The context only delegates:

```go
func (a *Auction) Start(now time.Time) error { return a.state.start(a, now.UTC()) }
```

Go has no inheritance, so the "abstract state with default methods" is an embedded struct.
`refuseAll` implements every operation as a refusal; a concrete state embeds it and writes the
methods it allows, which shadow the embedded ones (method promotion). The allowed transitions of
a state are then exactly the methods written on it:

```go
type refuseAll struct{}

func (refuseAll) start(a *Auction, _ time.Time) error { return a.refuse("start") }
// … one per operation

type scheduled struct{ refuseAll }

func (scheduled) Name() StateName { return StateScheduled }

func (scheduled) start(a *Auction, now time.Time) error {
    if now.Before(a.details.StartsAt) {
        return fmt.Errorf("%w: starts at %s", ErrTooEarly, a.details.StartsAt.Format(time.RFC3339))
    }
    a.moveTo(active{}, AuctionStarted{Ref: a.ref(), StartedAt: now, EndsAt: a.details.EndsAt})
    return nil
}

func (scheduled) cancel(a *Auction, now time.Time) error {
    a.moveTo(cancelled{}, AuctionCancelled{Ref: a.ref(), At: now})
    return nil
}
```

The State methods are unexported, so no other package can add a state or skip the context.
A state checks its input before it changes anything, so a refused call leaves the auction
as it was. Behaviour shared by several states lives in small functions, not in a base type:
`active` and `extended` both call `extendIfLate` (anti-sniping: a bid with ≤ 2 minutes left
moves `EndsAt` by 2 minutes and the auction to `extended`) and `endBidding`.

Every transition records one domain event (`AuctionStarted`, `AuctionExtended`, `AuctionEnded`,
`AuctionWon`, `ReserveNotMet`, `NegotiationOfferMade`, `NegotiationExtended`, `BuyerBackedOut`,
`SecondChanceOffered`, `SecondChanceAccepted`, `AuctionSold`, `AuctionUnsold` with its `Reason`, `AuctionRelisted`, `AuctionCancelled`). The context keeps them until
`TakeEvents()`, so the service publishes them only after the new state is committed.
The auction doesn't read bids: `End` gets the result as an `Outcome` (high bidder, high bid)
from the caller, and decides itself whether the hidden reserve was met
by asking the listing's product (`Details.Terms.ReserveMet(HighBid)`, see Factory Method). The
reserve amount stays inside that product, and events carry only `ReserveMet`. `Ended` is a state of its own. Bidding stops there, and `Settle`
picks the next state from the stored outcome, so after a crash between the two steps the
auction is still in `ended` and can be settled again.

Lifecycle, as implemented (`docs/diagrams/state/auction-lifecycle.puml`):

```
Scheduled → Active ⇄ Extended (bid in the last 2 min → +2 min; Extended extends again)
Active → Ended (buy-now, before the first bid) → AwaitingCompletion
Active/Extended → Ended → AwaitingCompletion (reserve met or no reserve)
                        → Negotiation         (reserve not met)
                        → Unsold              (no bids)
AwaitingCompletion → Sold (both confirmed in checkout) | BuyerBackedOut (moderator or buyer)
                   | Unsold (a moderator closes the deal)
Negotiation → Negotiation (offer / counter-offer ≥ high bid; a moderator extends the deadline)
            → AwaitingCompletion (the other party accepts; the seller may accept the high bid)
            → Unsold (declined, 72 h passed, or closed by a moderator)
BuyerBackedOut → SecondChanceOffer (moderator; next bidder who hasn't backed out) | Unsold
SecondChanceOffer → AwaitingCompletion (that bidder accepts; below the reserve, the bidder and
                    the seller both accept, the first one → SecondChanceOffer)
                  → Unsold (declined, 48 h, closed)
Unsold → Relisted
Scheduled → Cancelled
```

Draft and pending review aren't here: review stays in `catalog` as `listings.status`, and the
auction is created when the listing is approved
([ADR 0002](adr/0002-auction-starts-at-scheduled.md)). `Ended → Unsold` (no bids) and
`BuyerBackedOut → Unsold` (nobody to offer it to) were added so no auction can get stuck.
An agreed negotiation or an accepted second-chance offer goes back to `AwaitingCompletion`
(not straight to `Sold`, as first planned) and records `AuctionWon` with the new buyer and
price, so the same checkout runs for every deal, and a second-chance buyer can back out too
([ADR 0009](adr/0009-deals-after-bidding.md)).

The deal states show the other half of the pattern: the same operation does something
different in each state. `accept` exists on `negotiation` and on `secondChanceOffer`:

```go
// negotiation: the party who didn't make the standing offer; without one, the seller
// accepts the high bid.
func (negotiation) accept(a *Auction, userID string, now time.Time) error {
    d := a.details
    if err := a.checkParty(userID); err != nil {
        return err
    }
    price := d.Offer
    switch {
    case d.OfferBy == "" && userID != d.SellerID:
        return fmt.Errorf("%w: there is no offer to accept", ErrInvalid)
    case d.OfferBy == "":
        price = d.Price
    case d.OfferBy == userID:
        return fmt.Errorf("%w: you can't accept your own offer", ErrInvalid)
    }
    win(a, price, now)
    return nil
}

// secondChanceOffer: the bidder it went to, at the offered price. Below the hidden reserve the
// seller must accept too: the first acceptance is kept as the standing offer.
func (secondChanceOffer) accept(a *Auction, userID string, now time.Time) error {
    d := a.details
    // … checkSecondChanceParty, checkDeadline …
    if !d.SellerMustAccept() {
        if userID != d.BuyerID {
            return fmt.Errorf("%w: only the bidder accepts this offer", ErrInvalid)
        }
        win(a, d.Price, now)
        return nil
    }
    switch d.OfferBy {
    case "":
        a.details.Offer, a.details.OfferBy = d.Price, userID
        a.moveTo(secondChanceOffer{}, SecondChanceAccepted{ /* … */ })
        return nil
    case userID:
        return fmt.Errorf("%w: you have accepted already; waiting for the other party", ErrInvalid)
    }
    win(a, d.Price, now)
    return nil
}
```

Both deal states have a deadline (`Details.DeadlineAt`: 72 h for a negotiation from the end,
48 h for a second-chance offer from when it was sent). `expire` is refused before it and moves
to `unsold` from it. From the deadline on the parties' moves (`makeOffer`, `accept`,
`decline`) are refused with `ErrDealExpired` (`checkDeadline`), even if the scheduler hasn't
expired the deal yet (after a restart, or between two sweeps). A moderator's `extend` counts
from the later of the deadline and now, so extending a lapsed negotiation gives real time.

A second-chance offer goes at the next bidder's own bid, which can be below the hidden reserve
(the high bid met it, or a negotiation agreed on more). The seller didn't agree to sell that
low, so then (`Details.SellerMustAccept`) both the bidder and the seller must accept, in either
order, and either can decline. At or above the reserve, or without one, the seller is bound
and the bidder alone decides, as in the business rule "no reserve: the seller must sell". The scheduler drives it like the start and the end: `ListAuctionsDue`
also returns deals past their deadline, and `advance` calls `Expire`.

A stored auction comes back through `Restore(details, stateName)`, which maps the name to its
state value (`statesByName`) and records no event. Every change goes through
`Repository.Change`, which locks the row, hands the context to the caller (`Service.Advance`:
`Start`, then `End` + `Settle` once the deadline has come; `Service.AcceptBid`: `OnBid` +
the bid; `Service.BuyNow`: `BuyNow` + `Settle`; the deal operations, each one call), and saves
only if the auction changed (an early bid records no event but sets `HasBids`).
`OfferSecondChance` also reads, under the same lock, who backed out (`auction_backouts`, written
with the back-out) and asks bidding for the best standing bid of anyone else
(`Outcomes.NextBid`).

Buy-now shows why the pattern pays off. It is one new operation, written only on `active`:
`extended` always has a bid, so `refuseAll` already refuses it there, and every later state
refuses it too. In `active` it is refused once `HasBids` is set (`ErrBuyNowClosed`; every bid
sets it in `extendIfLate`). Otherwise it ends the auction with the buyer and the buy-now
price, records `AuctionEnded` with `BoughtNow`, and `Settle` takes it to `AwaitingCompletion`
as usual. No other state changed. (`Service.BuyNow` has no HTTP endpoint yet, and neither has
`Cancel`: both are domain operations covered by tests.)

The `auctions` table mirrors the states with CHECK constraints: nothing is decided before the
end (`buyer_id` and `reserve_met` are NULL in scheduled/active/extended/cancelled), every
state after a deal was agreed has a buyer and a price, an offer exists only in negotiation
and second_chance_offer (the first acceptance, migration 00022), and a deadline exactly in
negotiation and second_chance_offer.

**Diagram:** `docs/diagrams/patterns/state.puml` (roles);
`docs/diagrams/state/auction-lifecycle.puml` (state machine);
`docs/diagrams/class/auction.puml` (package).

**Test:** `backend/internal/auction/state_test.go`: `TestTransitions` tries all 17 operations in
all 12 states (204 cases). The 25 allowed calls must reach the expected state and record
exactly the expected event (`bidsWithdrawn` on active: same state, no event); every other pair must fail with `ErrInvalidTransition` and leave
the state, the details and the events unchanged. `TestNegotiation` (offers both ways, counter-offers,
own offer, below the high bid, another currency, strangers, declines), `TestDealDeadlines`
(72 h / 48 h, refused a second early), `TestDealDeadline` (offer, accept and decline refused
with `ErrDealExpired` from the deadline on), `TestSecondChanceOffer` (at the reserve only that
bidder; accepting leads to checkout and that buyer can back out in turn),
`TestSecondChanceBelowReserve` (bidder and seller both accept, in either order; the seller can
decline), `TestExtendNegotiation` (a moderator's extensions add up from the current deadline;
0, negative and over 7 days refused), `TestExtendAfterDeadline` (from now once lapsed). Also `TestNewScheduled`, `TestNewScheduledHasNoOutcome`, `TestBuyNow`,
`TestBidsWithdrawnReopensBuyNow`, `TestStartTooEarly`,
`TestOnBidAntiSniping` (early bid, exactly 2 minutes, last second, at/after the end, extending
again), `TestEndAndSettle` (bid at / above / below the reserve, no bids, too early, bad bid),
`TestNoReserveAlwaysSells`, `TestRestore`, `TestSellPrice` (only the
agreed price), `TestOfferSecondChance` (not the backed-out buyer, not
the seller). Driven end to end: `scheduler_test.go` (`TestSchedulerEndsAuctions`, a fake
clock via `testing/synctest`: starts at `StartsAt`, ends at the possibly extended end, settles
by the reserve) and `service_test.go` (`TestServiceLifecycle`, `TestServiceDeals`: negotiation
→ accepted → buyer backs out → second chance to the next bidder → lapses through `Advance`;
a moderator's back-out of someone who isn't the buyer refused, then with nobody left → unsold;
`TestBidAndEndAreSerialized`; on Postgres); `handler_test.go` (`TestHandler`: the deal
endpoints over HTTP, then the moderator's operations). The moderator's side through messaging:
`backend/internal/messaging/service_test.go` (`TestAct`, `TestActRefused`: a transition the
state refuses records nothing).

**Why this pattern:**
- *A status field and a `switch` in each operation* (what `catalog` does for its four review
  states): fine for four states and three operations, but with 12 states × 17 operations the
  rules of one state would be spread over seventeen functions.
- *A transition table* (`map[from]map[event]to`): compact, but transitions here are not just
  arrows. They check times and amounts, change data (`EndsAt`, buyer, price) and pick the next
  state from data (`Settle`), so the table would need a function per cell, which is the State
  pattern without the types.
- *One interface method per state, with no default*: each of the 12 types would have to
  implement all 17 operations, about 180 refusal methods. Embedding `refuseAll` keeps each
  state down to the operations it allows.

## Strategy — Behavioral
Strategy is used twice, for two rules that both depend on the category: the platform's sale fee
(`catalog`) and the bid increment (`bidding`). Both have the same shape: an interface with one
method, small value types as concrete strategies, and a schedule that picks one per category,
inherited down the category tree.

### Sale fees (catalog)
**Problem:** the platform takes a fee when a listing sells, and the rule depends on what is
sold. For cars it is a share of the price with a minimum and a cap (3 %, at least €50, at most
€500); the general marketplace, later, will sell cheap items where a flat fee makes more sense.
The code that needs a fee (the checkout's buyer fee today) should
not know which rule applies or how it is calculated, and changing the cars fee or adding a
category with a new rule should not mean editing a `switch` on categories.

**Where:** `backend/internal/catalog/fee.go` (`FeeStrategy`, `PercentFee`, `FlatFee`,
`FeeSchedule`, `DefaultFeeSchedule`, `Service.SaleFee`). The checkout Facade charges it as the
buyer fee (`checkout.FeeCalculator`).

**How:**

| Strategy role | Go type | Notes |
|---|---|---|
| Strategy | `FeeStrategy` interface | `Fee(price money.Money) (money.Money, error)`: price and fee in EUR |
| ConcreteStrategy | `PercentFee{BasisPoints, Min, Max}`, `FlatFee{Amount}` | integer maths in minor units; a rate of 300 basis points = 3 %, rounded half up to the cent; a rate outside 0–10 000 is `ErrInvalidRate`, a price whose product would overflow is `ErrInvalidPrice` |
| Context | `FeeSchedule` (picks the strategy for a category) and `Service.SaleFee` (uses it) | neither knows how a fee is calculated |
| Client | `checkout.CheckoutFacade` (`feeEUR`), through its `FeeCalculator` port | converts the sale price to EUR, asks for the fee, never sees the strategy |

The strategies are small value types; the schedule maps category slugs to them, so the
choice is configuration, not code:

```go
func DefaultFeeSchedule() *FeeSchedule {
    return NewFeeSchedule(
        FlatFee{Amount: 2500}, // €25, anything without its own rule
        map[string]FeeStrategy{
            "cars": PercentFee{BasisPoints: 300, Min: 5000, Max: 50000}, // 3 %, €50–€500
        },
    )
}
```

The schedule works with the category tree (Composite): a category without its own rule uses
its nearest ancestor's, so every body type under Cars gets the cars fee without being listed,
and a new body type needs no change. `For` finds the path from the root to the category and
walks it upwards:

```go
func (s *FeeSchedule) For(root Category, categoryID int32) (FeeStrategy, error) {
    path := pathTo(root, categoryID) // root … category
    if path == nil {
        return nil, fmt.Errorf("%w: category %d", ErrNotFound, categoryID)
    }
    for i := len(path) - 1; i >= 0; i-- {
        if strategy, ok := s.bySlug[path[i].Slug()]; ok {
            return strategy, nil
        }
    }
    return s.fallback, nil
}
```

Fees are charged in EUR, so a strategy takes an EUR price and returns
`money.ErrCurrencyMismatch` for anything else: USD and MDL listings are converted first, by the
exchange-rate service (`money.Converter` over the BNM Adapter and its caching Proxy). Amounts are placeholders until the business
sets them.

**Diagram:** `docs/diagrams/patterns/strategy-fees.puml`

**Test:** `backend/internal/catalog/fee_test.go`: `TestFeeStrategies` (percentage, minimum,
cap, rounding, flat fee, non-EUR price, negative price, overflow), `TestFeeScheduleFor` (own
rule, inherited from Cars, fallback, unknown category), `TestNewFeeScheduleCopiesMap`,
`TestSaleFee` (the default schedule through the service: a sedan pays 3 %, a truck the flat
fallback).

**Why this pattern:**
- *A `switch` on the category* in the fee code: every new category or rule edits that function,
  and the tree's inheritance (sedan → cars) would have to be repeated there.
- *A fee column per category in the database:* fine for one kind of rule (a percentage), but
  percentage-with-cap and flat fee are different calculations, not different numbers. If the
  amounts have to change without a deploy, the schedule can later be loaded from a table; the
  strategies stay the same.
- *Decorator:* fees don't combine per listing; exactly one rule applies to a sale, which is a
  choice between alternatives: Strategy.

### Bid increments (bidding)
**Problem:** a new bid must beat the high bid by at least a step, and a fixed step doesn't fit
every price. €100 is right for a €12,000 car, but it means nothing on a €150,000 one (bidders
would creep up €100 at a time), and it is far too much for a €20 item in the general marketplace
later. Steps also have to be round amounts in the listing's currency, because bids are placed
in EUR, USD or MDL (€100, $100, 2,000 lei, not a converted €100 = 1,950 lei). The code that
needs the minimum next bid (the bid panel's "minimum bid", the validation chain's
`MinimumIncrement` handler) shouldn't know any of this.

**Where:** `backend/internal/bidding/increment.go` (`IncrementStrategy`, `TieredIncrement`,
`NewTieredIncrement`, `Tier`, `FixedIncrement`, `IncrementSchedule`,
`DefaultIncrementSchedule`, `MinimumBid`).

**How:**

| Strategy role | Go type | Notes |
|---|---|---|
| Strategy | `IncrementStrategy` interface | `Increment(current money.Money) (money.Money, error)`: the step at the current high bid, in the same currency |
| ConcreteStrategy | `TieredIncrement` (built by `NewTieredIncrement`), `FixedIncrement{Steps}` | tiered: per currency, a table of `Tier{From, Step}`; the highest tier with `From ≤ current` applies (at exactly a tier's `From`, that tier's step). Fixed: one step per currency. A currency without amounts is `ErrNoIncrement` |
| Context | `IncrementSchedule` (picks the strategy for a category) and `MinimumBid` (uses it) | neither knows how a step is calculated |
| Client | `MinimumIncrement` in the validation chain; `Service.History` (the `minimumBid` of `GET /api/auctions/{auctionID}/bids`, shown by the bid panel) | both call `MinimumBid` |

`NewTieredIncrement` checks the tables once, when the schedule is built. Each table must start
at 0 (so every amount falls in a tier), have strictly increasing `From` values (given in any
order, they are sorted) and steps above 0, otherwise `ErrInvalidTiers`. It copies the tables,
so `Increment` can rely on them and stays a short loop:

```go
func (s TieredIncrement) Increment(current money.Money) (money.Money, error) {
    // … negative amount → ErrInvalidAmount, no table for the currency → ErrNoIncrement
    step := table[0].Step // From 0: every non-negative amount is in it
    for _, t := range table[1:] {
        if current.Amount < t.From {
            break
        }
        step = t.Step
    }
    return money.Money{Amount: step, Currency: current.Currency}, nil
}
```

The default schedule (placeholder amounts until the business sets them) gives €100 at today's
car prices, the step `docs/design.md` shows:

| Category | EUR | USD | MDL |
|---|---|---|---|
| `cars` (and every body type under it): `TieredIncrement` | €100 below €50,000; €250 from €50,000; €500 from €100,000 | the same in dollars | 2,000 lei below 1,000,000 lei; 5,000 from 1,000,000; 10,000 from 2,000,000 |
| anything else (fallback): `FixedIncrement` | €10 | $10 | 200 lei |

`IncrementSchedule.For(categoryPath []string)` walks the slug path from the category up
(`sedan` → `cars` → `vehicles`), and the deepest slug with its own entry wins, as in
`FeeSchedule`. It takes the slug path instead of catalog's tree, so `bidding` doesn't import
`catalog`; its repository reads the path with the bids (`Sheet.CategoryPath`). `MinimumBid` is
the rule the bid panel and the validation chain share: the start price before the first
bid, then the high bid plus the step (with an overflow check).

**Diagram:** `docs/diagrams/patterns/strategy-increments.puml`

**Test:** `backend/internal/bidding/increment_test.go`: `TestIncrementStrategies` (each strategy
alone: zero, just below and exactly at a tier, the top tier, the largest amount, a currency
without amounts, a negative amount), `TestNewTieredIncrementChecksTables` (no tier from 0,
duplicate `From`, step ≤ 0, unknown currency), `TestNewTieredIncrementCopies`,
`TestDefaultIncrements` (the default schedule through `For`: €100 for a sedan at €12,000, the
€50,000 and €100,000 boundaries, USD and MDL, the fallback for other and unknown categories),
`TestIncrementScheduleFor` (deepest own entry wins, the map is copied), `TestMinimumBid` (start
price, high + step, crossing a tier, overflow).

**Why this pattern:**
- *One constant step (€100):* the simplest option, and what the design shows today, but wrong at
  the price extremes and in other currencies.
- *Tiers as data only* (one table type for everything): covers "tiered", but the fallback rule
  (one step at any price) and a later rule such as "a percentage of the high bid, rounded" are
  different calculations. With Strategy each one is its own type behind the same method.
- *Increments inside the bid validation code:* the validation chain (Chain of Responsibility,
  `MinimumIncrement`) only asks `MinimumBid` and doesn't care how the step is chosen. The bid panel shows
  the same number without running the chain.

## Chain of Responsibility — Behavioral
**Problem:** before a bid is placed it must pass several independent rules: the auction is
taking bids, the bidder has verified their email and phone, the bidder isn't the seller (shill
bidding), the amount reaches the minimum (start price, then high bid + increment), and a new
account stays under its bid limit. The rules come from different places (auction state, the
user, the increment Strategy, exchange rates), each rejects with its own message, and the list
grows (the ban for buyers who backed out was added later; a deposit may follow). Written as one function with a row of
`if`s, every new rule edits it and the order is hidden in the code. The checks also have to stop
at the first failure, so a bidder gets the most relevant reason ("the auction has ended", not
"below the minimum").

**Where:** `backend/internal/bidding/chain.go` (`BidHandler`, `link`, `Chain`, `DefaultChain`,
`BuyNowChain`, the handlers `AuctionOpen`, `BidderVerified`, `NotBackedOut`, `NotSeller`, `MinimumIncrement`, `BidLimit`, the
request `BidAttempt` with `Bidder` and `AuctionSnapshot`, the errors `ErrAuctionNotOpen`,
`ErrNotVerified`, `ErrBanned`, `ErrOwnAuction`, `ErrWrongCurrency`, `ErrBelowMinimum`, `ErrOverLimit`).

**How:**

| CoR role | Go type | Notes |
|---|---|---|
| Handler | `BidHandler` interface | `Handle(ctx, b BidAttempt) error` plus unexported `setNext`, so only this package's handlers can be linked |
| successor link | `link` struct, embedded in every handler | holds `next`; `passOn` calls it, and the end of the chain (`next == nil`) accepts the bid |
| ConcreteHandler | `AuctionOpen`, `BidderVerified`, `NotBackedOut`, `NotSeller`, `MinimumIncrement`, `BidLimit` | each checks one rule: reject with its error, or `passOn` |
| building the chain | `Chain(handlers...)`, `DefaultChain(increments, rates)`, `BuyNowChain(rates)` | links the handlers in the order given and returns the first. A purchase uses the same handlers without `MinimumIncrement`: the price is the seller's |
| Client | `PlaceBid.Execute` and `BuyNow.Execute` (Commands), inside the auction's locked transaction | |
| Request | `BidAttempt` (`Bidder`, `AuctionSnapshot`, `Amount`, `At`) | passed by value, so a handler can't change what the next one sees |

Go has no abstract base class, so the shared successor logic is an embedded struct, the same
technique as `refuseAll` in the State pattern. A handler writes only its rule:

```go
type link struct{ next BidHandler }

func (l *link) setNext(next BidHandler) { l.next = next }

func (l *link) passOn(ctx context.Context, b BidAttempt) error {
    if l.next == nil {
        return nil // the end of the chain accepts the bid
    }
    return l.next.Handle(ctx, b)
}

type NotSeller struct{ link }

func (h *NotSeller) Handle(ctx context.Context, b BidAttempt) error {
    if b.Bidder.ID == b.Auction.SellerID {
        return ErrOwnAuction
    }
    return h.passOn(ctx, b)
}
```

The order is decided in one place, where the chain is built: who is bidding, then the
auction, then the amount. A bidder who may not bid at all (unverified, or the seller) is told
so first, whatever the auction's state. In the place-bid flow, `Auction.OnBid` (anti-sniping)
already runs before the chain, so an ended auction answers `auction_not_open` there first.

```go
func DefaultChain(increments *IncrementSchedule, rates money.Rates) BidHandler {
    return Chain(
        &BidderVerified{},                           // email and phone verified
        &NotBackedOut{},                             // never backed out of a won auction
        &NotSeller{},                                // not the seller's own car
        &AuctionOpen{},                              // active or extended, before EndsAt
        &MinimumIncrement{Increments: increments},   // same currency, ≥ MinimumBid (Strategy)
        &BidLimit{Rates: rates, NewAccountMax: DefaultNewAccountLimit}, // new accounts ≤ €100,000
    )
}
```

`NotBackedOut` shows what the pattern is for: the ban
([ADR 0019](adr/0019-buyers-who-back-out-are-banned-from-bidding.md)) was added as one new type and one
line in each chain, and no other handler changed. It reads `Bidder.BackedOut`, which is loaded with the
bidder's account in the bid's own transaction (`Execution.Account`), so it can't be out of date.

`MinimumIncrement` uses the bid increment Strategy (`IncrementSchedule.For` + `MinimumBid`), so
the two patterns meet here: the chain decides *whether* the amount is checked, the strategy
*what* the minimum is. `BidLimit` converts the bid to EUR (`money.Rates`), so the limit is the
same for EUR, USD and MDL listings. It applies until the bidder's first completed purchase.
The bid handler reads `CompletedDeals` from checkout (the `Purchases` port, implemented by
`CheckoutFacade.CompletedPurchases`) before the command takes the auction's lock. There is no balance or deposit check: the platform doesn't take payments, and if it ever
does, that is one more handler. The €100,000 limit is a placeholder until the business sets it.

The chain runs on an `AuctionSnapshot` read while the auction row is locked, so the high bid
and the state can't change between the check and the bid. `AuctionOpen` repeats what
`Auction.OnBid` enforces anyway. It answers early with a clear error, before the amount is
looked at, and the State pattern stays the last word.

**Diagram:** `docs/diagrams/patterns/chain-of-responsibility.puml` (module:
`docs/diagrams/class/bidding.puml`)

**Test:** `backend/internal/bidding/chain_test.go`: `TestHandlersAlone` runs every handler on
its own with a spy as its next handler. A valid bid must reach the spy, and a rejected one must
return that handler's error without calling it. The cases: active / extended / last second /
scheduled / ended / at the end time; verified or not; backed out before or not; seller or not; exactly the minimum, one
cent short, equal to the high bid, first bid at or below the start price, wrong currency;
experienced buyer, new account at / above the limit, new account in MDL.
`TestHandlerAtTheEndAccepts` (no next: accepted). `TestChainOrder` runs the full chain with a
spy at the end: a valid bid reaches it, and with several problems at once the first handler in
the order rejects the bid (unverified before seller before ended auction before too low before
over the limit) and nothing after it runs. `TestDefaultChain` (the service's chain; the
"below the minimum" error names the minimum), `TestChainCanBeReordered` (the order comes from
`Chain`, not from the handlers), `TestChainNeedsHandlers`. `service_test.go`:
`TestBackedOutBuyerIsBanned` (Postgres: neither a bid nor a buy-now on any auction, and no
second-chance offer).

**Why this pattern:**
- *One `Validate` function with a row of `if`s:* shortest today, but every new rule edits it,
  the rules can't be tested one by one, and the order isn't visible anywhere.
- *A slice of check functions in a loop* (`for _, check := range checks`): close, and a valid
  Go alternative. A handler that owns its successor can also decide not to continue, or to do
  something after the next one answers (log, measure), and it maps one to one onto the GoF
  roles, which this lab documents.
- *Decorator:* the same linked structure, but a decorator always calls the wrapped object and
  adds behaviour. Here each link may end the request, which is what a rejection is.
- *Putting the rules in the auction's State pattern:* the auction knows its state and times,
  not who the bidder is, their verification or limits. The chain lives in `bidding` and asks
  each source for its part.

## Command — Behavioral
**Problem:** bids are money promises, and disputes about them come up after the fact: "I bid
€5,300, why did I lose?", "who retracted when?", "was the anti-sniping extension right?". The
platform needs every change to an auction's bids as a record it can show, audit and replay, not
only the current bids table. Every change also has to be run the same way: under the auction's
row lock, checked, saved together with its log entry in one transaction, and announced after
the commit. Placing a bid, retracting one and buying at the buy-now price have different checks and
effects, but the running is the same.

**Where:** `backend/internal/bidding/command.go` (`Command`, `PlaceBid`, `RetractBid`, `BuyNow`,
`Execution`, `Record`, `Kind`, `Book`, `Bid`, `RetractCutoff`), `backend/internal/bidding/service.go`
(`Service.Execute`, `Service.Replay`, the `Auctions` port), `backend/internal/bidding/repository.go`
(`Repository`, `PostgresRepository`), `backend/internal/bidding/events.go` (`BidPlaced`, `BidRetracted`), migration
`backend/db/migrations/00014_bids.sql` (tables `bids` and `bid_commands`) and
`00027_buy_now_command.sql` (the `buy_now` kind).

**How:**

| Command role | Go type | Notes |
|---|---|---|
| Command | `Command` interface | `Execute(ctx, ex *Execution) (Record, eventbus.Event, error)`, `AuctionID()`, and unexported `lock` (which auction operation it runs under) |
| ConcreteCommand | `PlaceBid{Auction, Bidder, Amount}`, `RetractBid{Auction, BidderID, BidID}`, `BuyNow{Auction, Buyer}` | each holds the request's data and knows its own checks and effect |
| Receiver | `Book` (the auction's bids) | `Book.High()` is the standing high bid |
| Invoker | `Service.Execute(ctx, cmd)` | locks, loads, runs `cmd.Execute`, saves bids + log (`Repository`), publishes; the same for every command |
| Client | `bidding.Handler` (`handler.go`): `PlaceBid` for POST and `RetractBid` for DELETE `/api/auctions/{auctionID}/bids`, `BuyNow` for POST `…/buy-now` | builds a command from the request and passes it to `Execute` |
| History | `Record` rows in `bid_commands`, `Service.Replay` | the executed command with its bid ID and time |

The invoker is the same few lines for every command. The command chooses the lock: a placed bid
goes through `auction.Service.AcceptBid`, which also runs the anti-sniping rule (ADR 0003). A
retraction goes through `auction.Service.AcceptRetraction`, which takes the lock and, when no
bid stands afterwards, marks the auction as having no bids again (`Auction.OnBidsWithdrawn`). A
purchase goes through `auction.Service.BuyNow`, which ends the auction after the command's checks.
All three lock the auction row with `SELECT … FOR UPDATE` before the command runs:

```go
func (s *Service) Execute(ctx context.Context, cmd Command) (Record, error) {
    _, err := cmd.lock(s.auctions)(ctx, cmd.AuctionID(), func(ctx context.Context, tx uow.Tx, l auction.Locked) error {
        sheet, err := s.repo.LockedSheet(ctx, tx, l.ID) // the bid book, start price, category
        // …
        ex := &Execution{Auction: l, Sheet: sheet, Chain: s.chain, BuyNowChain: s.buyNowChain, Account: …}
        if rec, event, err = cmd.Execute(ctx, ex); err != nil {
            return err // rolled back: nothing saved, nothing logged
        }
        return s.repo.Save(ctx, tx, rec) // the bid change and its bid_commands row
    })
    // … after the commit: publish the event
}
```

`PlaceBid.Execute` runs the validation chain (Chain of Responsibility) on a snapshot built from
the locked auction and the book. It then creates the bid with a UUIDv7 from the standard
library's `uuid` package, and reports the previous high bidder in `BidPlaced.OutbidBidderID`
when someone else was outbid. `RetractBid.Execute` allows a retraction only for the bidder's own
standing bid, while the auction is open and until `RetractCutoff` (1 h, placeholder) before the
end. The next standing bid becomes the high bid. When no bid stands any more, the buy-now
price comes back. Otherwise anyone could switch buy-now off for good by bidding and retracting.
`BuyNow.Execute` takes the price from the listing's terms, never from the request, runs
`BuyNowChain` and records the purchase as the auction's last bid. The auction's state then decides
whether buy-now is still available (`ErrBuyNowClosed` once someone has bid); if not, the whole
transaction is rolled back. The command returns no event, because the auction announces the sale
itself (`AuctionEnded` with `BoughtNow`, then `AuctionWon`).

**Logged and replayable.** An executed command is stored as a `Record` (kind, auction, issuer,
bid ID, amount, time) with a `seq` that gives the execution order. `Record.apply` is the
command's effect without its checks. `Execute` calls it after the checks pass, and `Replay`
calls it for every logged command, from an empty book:

```go
func (r Record) apply(b *Book) error {
    switch r.Kind {
    case KindPlaceBid, KindBuyNow: // append the bid (refuses an ID that is already there)
    case KindRetractBid:           // set RetractedAt (refuses a missing or already retracted bid)
    }
    …
}
```

Execute and replay share the effect code, so replaying the log rebuilds exactly the `bids`
table. (`Service.Replay` is called only by tests for now: no endpoint or tool runs it.) The log is the history, and `bids` is the view that queries read: the high bid
(`PostgresRepository.HighBid`, which the auction module reads when an auction ends, through
`auction.Outcomes`) and the history. A rejected command isn't logged. It never executed, and
its transaction is rolled back, the anti-sniping extension included.

**Diagram:** `docs/diagrams/patterns/command.puml` (module: `docs/diagrams/class/bidding.puml`)

**Test:**
- `backend/internal/bidding/command_test.go` (no database):
  - `TestPlaceBid`: first bid at the start price, outbidding, raising one's own bid, the minimum
    falling back after a retraction, and rejections that change nothing.
  - `TestRetractBid`: retracting the high bid or a lower one, before and at the cutoff, someone
    else's bid, a missing or already retracted bid, an ended auction.
  - `TestBuyNow`: a purchase at the listing's price, no buy-now price, and each refusal of the
    purchase chain.
  - `TestReplayRebuildsTheBook`: replaying the records of five executed commands gives the same
    bids.
  - `TestReplayRejectsABrokenLog`, `TestBookHigh`.
- `backend/internal/bidding/execute_test.go` (no database): `TestExecuteInMemory` runs the invoker over an
  in-memory `Repository`: an accepted bid is saved, logged and published once; a refused one, or one that
  can't be saved, leaves nothing and publishes nothing.
- `backend/internal/bidding/service_test.go` (Postgres):
  - `TestExecuteLogsAndReplays`: bids, a rejected bid and a retraction through the invoker. It
    checks the log and the events, that `Replay` equals the stored bids, and that the auction's
    high bid comes from the standing bids.
  - `TestExecuteWhenTheAuctionIsClosed`.
  - `TestBuyNowEndpoint` (`handler_test.go`): a purchase ends the auction and replays from the log;
    after a bid it is refused and leaves no bid behind.
  - `TestConcurrentBidsAreSerialized`: two identical opening bids. The first is held inside its
    locked transaction; the second waits, then sees it and is refused. This test fails when
    `FOR UPDATE` is removed from `GetAuctionForUpdate`.

**Why this pattern:**
- *Plain service methods* (`PlaceBid(ctx, …)`, `RetractBid(ctx, …)`): fine for running them, but
  each would repeat the lock, save, log and publish steps, and the log would be a side note
  instead of the commands themselves.
- *Event sourcing* (bids exist only as events, every read replays them): more than the MVP needs.
  Queries read the `bids` table directly; the command log adds the history and the replay.
- *Undo* (GoF's `Unexecute`): a retraction isn't an undo. It is a new decision by the bidder,
  with its own rules and time, and it is logged as its own command. The placed bid stays in the
  history.
