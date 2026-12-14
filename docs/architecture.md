# bidding.md — architecture

Source of truth for the **ASS report** (software architecture, `docs/report-ass/`). Decisions are
recorded in [`adr/`](adr/) (template: [`adr/template.md`](adr/template.md)); design patterns are
in [`patterns.md`](patterns.md); the UI spec is in [`design.md`](design.md).

Rule: this file describes code that exists. Anything not built yet is marked **planned**.
Every new module, event or external integration updates this file in the same commit.

## 1. Overview

Online auction platform for the Moldovan market, cars first (`auto.bidding.md`), a general
marketplace later (`bidding.md`).

- **Style:** event-driven modular monolith ([ADR 0021](adr/0021-event-driven-modular-monolith.md)). One Go backend; modules never import each other's
  internals. They react to each other through an in-process event bus
  (`internal/platform/eventbus`, behind an interface, so it can later be replaced by NATS) and call
  each other directly only through exported APIs and small interfaces (ports). They share one
  database, and a few transactions: each table is written only by its owner ([ADR 0017](adr/0017-shared-database-and-transactions.md)).
- **Frontend:** one React 19 SPA (`web/apps/auto`) in a pnpm workspace, served by the Go backend,
  which writes each auction's title, description and Open Graph tags into the page
  ([§7.6](#76-serving-routing-on-the-server-and-seo), [ADR 0013](adr/0013-spa-served-by-go-with-meta.md)).
- **API contract:** `api/openapi.yaml` documents the HTTP API; no code generation on either side.
- **Real time:** live bids, countdowns and auction ends pushed over a WebSocket (`GET /ws`,
  [§4.1](#41-real-time-updates-websocket), [ADR 0006](adr/0006-websocket-for-live-updates.md));
  deal messages use the same socket. Notifications are polled once a minute (pushing them is **planned**).

Diagrams (`diagrams/architecture/`, rendered by `make diagrams` into `figures/architecture/`):
[`c4-context.puml`](diagrams/architecture/c4-context.puml) (users and external systems),
[`c4-container.puml`](diagrams/architecture/c4-container.puml) (what runs where),
[`component.puml`](diagrams/architecture/component.puml) (backend modules and their calls, §3),
[`component-events.puml`](diagrams/architecture/component-events.puml) (who publishes and who subscribes, §4),
[`deployment.puml`](diagrams/architecture/deployment.puml) (§9) and
[`frontend-architecture.puml`](diagrams/architecture/frontend-architecture.puml) (§7).

## 2. Quality attributes

Attributes in priority order, each with one scenario. "Evidence" names what shows it today; a
measure without a test or a run behind it is a **target**.

| Attribute | Why it matters here |
|---|---|
| Consistency under concurrency | Two bids on one auction at the same moment must not both win |
| Performance / latency | Live bids and countdowns must feel instant |
| Availability | Auctions end at fixed times; downtime near the end is costly |
| Security | Accounts, sessions, contact details shared after a sale |
| Modifiability | Market app, NATS, S3 and real payment providers are planned later |
| Usability | Mobile first (390 px), tablet and desktop |

| Attribute | Source · stimulus | Artifact · environment | Response | Measure | Evidence |
|---|---|---|---|---|---|
| Consistency | 50 bids at once on one auction | `bidding` + `auction`, normal operation | Bids run one after another under the auction's row lock; a stale one is refused | Every accepted bid beats the previous one by the increment; bids, command log and replay agree | `TestFiftyConcurrentBidsStayConsistent` ([ADR 0005](adr/0005-bid-concurrency-row-lock.md)) |
| Consistency | A bid in the last second, while the end timer fires | `auction`, normal operation | Whichever takes the lock first decides; a bid that got in moves the end by 2 minutes | Never a valid bid lost or accepted after the end | `TestBidAndEndAreSerialized` ([ADR 0003](adr/0003-auction-scheduler.md)) |
| Performance | A bid is placed while others watch the page | `live`, `ws.Hub` | The new price is pushed to every subscribed browser | Target: visible in under 1 s; a slow browser never delays the others | `TestHub_SlowClientIsKicked`; no load test yet ([ADR 0006](adr/0006-websocket-for-live-updates.md)) |
| Availability | The process restarts while auctions are running | `auction.Scheduler` | Deadlines are read again from Postgres; overdue starts and ends run at the first sweep | A missed deadline is handled at startup, not lost | `scheduler_test.go` (catch-up after downtime) |
| Availability | BNM doesn't answer | `money.CachedRates` | Prices keep their conversion from the last good rates | Up to 72 h; then 503 and the price without conversion | [ADR 0007](adr/0007-exchange-rates-bnm-cached-converted-in-browser.md) |
| Security | A stranger asks for a deal's thread or contacts | `messaging`, `checkout` | Refused; contacts appear only to the two parties, after the fee is paid | 403 for anyone else; an open socket loses the topic within one ping (30 s) | `TestAllowTopic`, [ADR 0008](adr/0008-checkout-fee-gates-contacts-both-confirm.md), [ADR 0010](adr/0010-deal-messaging.md) |
| Modifiability | A new module must react to bids | `eventbus` | It subscribes to `BidPlaced`; the publisher doesn't change | No edit in `bidding` | the admin event log was added this way ([ADR 0014](adr/0014-admin-read-side-and-event-log.md)) |
| Modifiability | A real payment provider replaces a mock | `payment` | A new client (or family package) behind the same interfaces | No edit in `checkout` | `family_test.go` runs one client against every family |
| Modifiability | The general marketplace needs listings that aren't cars | `catalog`, `bidding`, `auction` | A new module adds the category's own fields, as `vehicle` does; a category without its own bid increment or fee uses the fallback | No edit in `auction` or `bidding`; `search` and the sell form do need their own version | `catalog` and `auction` don't import `vehicle`; design review only, no second category exists ([ADR 0011](adr/0011-market-app-postponed.md)) |
| Usability | A buyer bids from a phone | `apps/auto` at 390 px | BidBar and BidSheet, touch targets of at least 44 px | The whole sell → bid → win flow works on a phone and a desktop | `make test-e2e-stack` (both viewports) |

## 3. Module map

Backend: `backend/` (Go). A business module has `domain.go`, `service.go`, `handler.go`,
`repository.go`, `events.go` and tests, as far as it needs them (`live` and `payment` have no tables).
Diagram of the modules and their calls:
[`diagrams/architecture/component.puml`](diagrams/architecture/component.puml); one class diagram
per module in `diagrams/class/`.

| Module | Responsibility | Status |
|---|---|---|
| `cmd/api` | Entry point and wiring; chi router with `GET /api/health`, `/api/auth/*`, `/api/me/*` (account, sessions, my bids and cars, watchlist), `GET /api/categories`, `GET /api/rates`, `GET /api/search`, `GET /api/auctions/{id}`, bids (`/api/auctions/{id}/bids`), listings (`/api/listings/…`), `/api/notifications/…`, moderation (`/api/admin/listings/…`, `review-queue`, `deals`, `users`, `events`), deals (`/api/auctions/{id}/deal/…`), deal messaging (`/api/threads/…`, `/api/admin/threads/…`), checkout (`GET /api/auctions/{id}/order`, `/api/orders/{id}/…`, `POST /api/payments/{provider}/webhook`; outside production also `POST /api/dev/payments/{provider}/{ref}/complete`, `devpay.go`, and the test hooks in `dev.go`), `GET /ws` (live updates and deal messages, no timeout; `user.Handler.OptionalAuth` so private topics know the caller), `/media/*`, and with `WEB_DIR` set the SPA, `/sitemap.xml` and `/robots.txt` (`seo.go`); runs the auction scheduler and checkout's overdue job | implemented |
| `cmd/migrate`, `cmd/seed` | `migrate`: applies the embedded goose migrations and exits (the production stack's one-shot container, [ADR 0015](adr/0015-production-setup-run-locally.md)); `seed`: demo accounts, listings and auctions for development (`make seed`), refuses to run in production | implemented |
| `internal/platform/config` | `Config` from environment variables (`Load`, `LoadFrom`, `Validate`) | implemented |
| `internal/platform/db` | pgx connection pool (`NewPool`); goose migrations from Go (`Migrate`, used by tests); sqlc code in `db/dbgen`; `Tx` and `Queries`, which wrap an open transaction as a `uow.Tx` and unwrap it | implemented |
| `internal/platform/uow` | `Tx`: an open transaction as services see it, opaque, passed from one module's repository to another's ([ADR 0020](adr/0020-services-pass-an-opaque-unit-of-work.md)) | implemented |
| `internal/platform/httpx` | JSON helpers (`WriteJSON`, `DecodeJSON`, `WriteError` + `Error` body), `SecurityHeaders`, `ExposeRequestID` and `LimitByClientIP` (httprate) middleware, `Health` handler | implemented |
| `internal/platform/auth` | Caller identity in the request context (`Identity`: user ID, role, `Verified` = email and phone verified; `NewContext`, `FromContext`) and `RequireRole`; lets any module know who is calling without importing `user` | implemented |
| `internal/platform/eventbus` | In-process publish/subscribe (Observer): typed events, async delivery per subscriber, graceful drain on shutdown; `Retry` for subscribers whose work must not be lost to a passing error (delivery is at most once); `SubscribeEvery` for a subscriber that gets every event, whatever its name (the admin event log; never makes `Publish` wait: a full queue drops the event for it) | implemented |
| `internal/platform/sms` | Text messages: `Sender` interface; `LogSender` mock (logs the message instead of sending it) until a provider is chosen; `Outbox` (development only) wraps a `Sender` and keeps the last message per number for `GET /api/dev/sms/latest` | implemented (mock only) |
| `internal/platform/spa` | Serves the built SPA from this binary (`WEB_DIR`): its files (hashed `/assets/*` cached for a year), 404 for a missing file, and `index.html` for every page URL with the page's `<title>`, description, canonical link and Open Graph tags written into `<head>` (`html/template` escaping) from a `MetaFunc`; `ErrNotFound` → 404 + `noindex`. `WriteSitemap` (`encoding/xml`). `cmd/api/seo.go` adapts the search read side to it (auction pages, `/sitemap.xml`, `/robots.txt`); [ADR 0013](adr/0013-spa-served-by-go-with-meta.md) | implemented |
| `internal/platform/mail` | Plain-text email: `Sender` interface, `SMTPSender` (`net/smtp`, STARTTLS when offered, context deadline, header-injection guard) | implemented |
| `internal/platform/money` | `Money` value type: `int64` minor units + `Currency` (`EUR` default, `USD`, `MDL`); `ParseCurrency`, `Cmp` (refuses mixed currencies), `String`. Shared by catalog, bidding, auction, checkout, payment and notification; `Rates` interface (`ToEUR`) with `FixedRates` / `PlaceholderRates` (1 USD = 0.92 EUR, 1 EUR = 19.50 MDL; seed, tests and the fallback of the snapshot) and `SnapshotRates` (`snapshot.go`: the last official rates, read from memory; used by catalog and bidding, set by `catalog.RatesJob`). Exchange rates (`exchange.go`, `cache.go`, `handler.go`): `RateProvider` port (`Latest` → `ExchangeRates`: BNM's date + lei per unit of EUR, USD, MDL as exact fractions); `ExchangeRates.Convert` (any currency to any, through MDL, `math/big`, half away from zero) and `Display` (EUR to the cent + lei rounded half up to 100 lei); `Converter` (the helper over a `RateProvider`, implements `Rates`; `Convert` used by checkout); `CachedRates`, the caching Proxy (TTL from `RATES_TTL`, one fetch for concurrent misses, `ErrRatesUnavailable` when nothing usable, stale rates up to 72 h while the provider fails, retry at most once a minute); `RatesHandler` serves `GET /api/rates` (public, decimal strings, `Cache-Control: public, max-age=300`, 503 `rates_unavailable` when nothing usable is cached). `money/bnm`: the BNM Adapter ([ADR 0007](adr/0007-exchange-rates-bnm-cached-converted-in-browser.md)) | implemented |
| `internal/platform/storage` | Uploaded files behind the `Storage` interface (`Put`, `Delete`, `URL`); `LocalDisk` writes under `MEDIA_DIR` (temp file + rename, keys can't leave the root) and serves files at `/media/*` (no directory listings, cached for a year). S3 later, same interface | implemented |
| `internal/platform/imageproc` | Cleans uploaded photos (listing and profile photos): checks format and size before decoding (`check.go`), then decodes, turns upright and re-encodes, so no EXIF/GPS survives (`clean.go`); `CleanLimited` runs at most `MaxConcurrent` (2) at once (`limit.go`). See "Photo privacy" in §8 | implemented |
| `internal/platform/ws` | WebSocket hub (`coder/websocket`): `Hub` serves `GET /ws` (outside `/api` and its timeouts; same-origin, plus `CORS_ALLOWED_ORIGINS`), browsers subscribe to topics with JSON messages, `Broadcast(topic, msg)` fans out through one queue per connection (a full queue disconnects the slow browser), ping every 30 s, `Shutdown` closes every socket with "going away". Knows nothing about auctions: the topic rule comes from `Options.AllowTopic` ; `Options.AllowTopic(ctx, topic)` gets the upgrade request's values (the caller's `auth.Identity`) and runs outside the hub's lock, so a module can check private topics against the database; `Options.KeepOpen(ctx)` is asked at every ping and closes a connection it refuses (1008 "session ended"): `cmd/api` closes logged-in sockets whose session ended (logout, suspension, expiry) through `auth.Recheck`; at every ping the hub also asks `AllowTopic` again for each subscribed topic (in its own goroutine, one recheck per connection at a time) and drops the ones now refused, telling the browser (`unsubscribed`, "access revoked"): a moderator whose admin role is revoked stops getting other users' thread messages | implemented |
| `live` | Live auction updates (Observer subscriber, `live.go`): on `AuctionStarted`, `BidPlaced`, `BidRetracted`, `AuctionExtended`, `AuctionEnded` broadcasts a JSON message to `auction:<id>` through the `Broadcaster` port (`*ws.Hub`); one subscription for the five (`eventbus.OnAny`), so a socket gets them in publish order (not always commit order: a last-second `bid_placed` can follow `auction_ended`, whose `highBid` already includes it, so the client treats `auction_ended` as final and ignores a later `bid_placed` or `auction_extended` for that auction); `AllowTopic` lets anyone watch any auction (canonical lower-case UUID only, the form broadcasts use); messages carry no bidder IDs and never the reserve. Imports the event types of `bidding` and `auction` only | implemented |
| `user` | Accounts, roles (`user`, `admin`), sessions, email and phone verification, account settings. Done: `users`/`sessions` tables, `Repository` + `PostgresRepository`, `Service` (register, login, logout, authenticate), `Handler` (`/api/auth/register`, `login`, `logout`, `me`) and `RequireAuth`, `UserRegistered`; email verification (`verification_codes` table, `SubscribeVerification` emails a code on `UserRegistered`, `/api/auth/verify-email/send`, `/api/auth/verify-email`); phone verification (Moldovan mobile numbers normalized to E.164, `/api/auth/verify-phone/send`, `/api/auth/verify-phone`, one verified number per account). password reset service (`password_reset` code channel, `ResetPassword` deletes the code, sets the password and every session in one statement; the code is emailed by `SubscribePasswordReset` on `PasswordResetRequested`). Password reset endpoints `/api/auth/password-reset/send` and `/api/auth/password-reset`, limited per IP and per email (`httpx.NewKeyLimiter`). Suspensions (migration 00019, `users.suspended_until`): `Service.Suspend` (called by messaging's moderator action and by admin) refuses admins (`ErrAdminAccount`) and deleted accounts, sets the end and deletes every session; `Login` answers `account_suspended` (403) after the password check, and `GetUserBySession` ignores a suspended user's sessions. `OptionalAuth` (for `GET /ws`) puts the identity in the context when there is a valid session, with an `auth.RecheckFunc` that checks the same session again later (`auth.Recheck`: messaging's `AllowTopic` on every subscribe, the hub's `KeepOpen` on every ping), and lets the request through anonymous otherwise. A suspension never shortens a longer one that is still running (`GREATEST` in `SuspendUser`). My account (migration 00024, `account.go`, `account_handler.go`, `account_repository.go`): `AccountService` + `AccountHandler` under `/api/me` (`RequireAuth`): profile (display name, city), profile photo (re-encoded without metadata by `platform/imageproc`, the same code as listing photos and sharing its process-wide limit of `imageproc.MaxConcurrent` (2) decodes at once; 5 MB, ≥ 200 px; 20 per hour), notification switches (`outbid`, `watched`, `results`, `news`; the notification module reads them), password change (signs out every other device; 5 per 15 min with deletion), signed-in devices (each session stores user agent, client IP and `last_seen_at`, updated at most every 5 min by `Authenticate`; names from `github.com/mileusna/useragent`), sign out one or all others, delete account (password; refused with 409 `account_has_obligations` while a listing, leading bid or deal is running, checked in the deletion's own transaction after locking the users row, which bids (`LockBidder`) and listing submits (`LockSeller`) read-lock, so neither can slip in; anonymizes the row, keeps finished listings, bids and deals; a deleted account is never found by email) and watchlist writes (`PUT`/`DELETE /api/me/watchlist/{listingID}`, approved listings only). Next: expired-session cleanup | in progress |
| `catalog` | **Generic core**, nothing car-specific: listings, categories, promotions, fees. Done: `categories` table seeded with Vehicles → Cars → body types, category tree (Composite: `Category`, `Leaf`, `Group`, `BuildTree`), `Repository` + `PostgresRepository`, `Service.Categories`, `Handler` (`GET /api/categories`, public). Listings, generic core: `listings` table, listing types (Factory Method: `Listing`, `ListingFactory`, `EnglishAuction`, `ReserveAuction`, `BuyItNow`, `NewListing`; all three are auctions with a start price: no reserve, a hidden reserve, or a public buy-now price available until the first bid, never both a reserve and a buy-now price, migration 00013), `CreateListing` / `ListingByID` (loaded rows are rebuilt through the factories). Review and photos: `listings.status` (draft → pending_review → approved / rejected; a plain column that stays in catalog, the auction lifecycle starts after approval: [ADR 0002](adr/0002-auction-starts-at-scheduled.md)), `listing_photos`; auction window (`schedule.go`, migration 00012): `Core.Schedule` (`StartsAt`, `EndsAt`), proposed by the seller (the factories check its shape: both or neither, 1–14 days; the builder checks the start is in the future, ≤ 30 days ahead), confirmed on approval (admin's window, else the seller's, else `DefaultSchedule`: 18:00 Chisinau time the next day, 7 days; `time/tzdata` embedded); `Service` (delete, submit: verified seller and ≥ 5 photos; photos: upload with image checks, delete, reorder; admin review queue, approve with the window, reject) publishing `ListingApproved` / `ListingRejected`; `Handler`: `DELETE /api/listings/{id}`, `POST …/submit`, `…/photos` (upload, delete, reorder), `/api/admin/listings` (queue, approve, reject). Promotions (Decorator, `promotion.go`): `ListingCard` wrapped by `Featured` / `Highlighted` / `Urgent`, each adding badges, ranking boost and its fee; buying and storing them comes with payments. Sale fee (Strategy, `fee.go`): `FeeSchedule` picks `PercentFee` (cars: 3 %, €50–€500) or `FlatFee` (fallback €25) by category, inherited down the tree; `Service.SaleFee`. Amounts are placeholders | in progress |
| `vehicle` | What makes a listing a car, on top of catalog's generic core. Done: `Car` (make, model, year, mileage, fuel, gearbox, drivetrain, body, engine cc + hp, colour, VIN, steering, location = region + sector, highlights; **no customs field**), the enums, Moldova's regions and Chișinău's sectors (`regions.go`), `CarListingBuilder` (Builder: validation in `Build()`, title derived from the car, body → Cars category leaf, listing made by catalog's Factory Method). Storage: `cars` table, `Repository` + `PostgresRepository` (`CreateCarListing` writes the `listings` row through the `ListingStore` port and the `cars` row in one transaction; `CarListingByID`). VIN autofill: `VINDecoder` port (Adapter Target), `vinmock` adapter around a fake provider, `Service.PrefillFromVIN` → `CarListingBuilder.Prefill`. Seller endpoints: `Service` (create, update, get, list mine; owner or admin only) and `Handler` (`POST /api/listings`, `GET /api/listings/mine`, `GET`/`PUT /api/listings/{id}`, `POST /api/listings/vin`: the sell form's Autofill through `Service.DecodeVIN` → `PrefillFromVIN`, nothing stored, 30 lookups per hour per user), built with `CarListingBuilder`; photos come from catalog through the `vehicle.Catalog` interface (one query for all of a seller's listings, `PhotosByListings`); `CarListingRequest.Validate` runs the builder's checks without the category tree before the service. `vinmock` is wired in `cmd/api`. Relist (Prototype): `POST /api/listings/{id}/relist` clones an unsold car listing into a new draft (`CarListing.CloneForRelist` → `catalog.CloneForRelist`), copies its photos (catalog `CopyPhotos`, `Storage.Copy`) and moves the old auction Unsold → Relisted through the `vehicle.Auctions` port (`cmd/api/relist.go` adapts `auction.Service.Relist`); the draft is deleted again if the auction refuses | in progress |
| `search` | **Read side** for browsing ([ADR 0001](adr/0001-search-read-side.md)): read-only sqlc queries over catalog's `listings` + `listing_photos`, vehicle's `cars`, auction's `auctions`, bidding's `bids` and user's `users` (verification only); writes nothing, imports no module. `ParseFilters` (query string → `Filters`, all problems at once), `Service.Search`: each card's tab from its auction (`upcoming` scheduled or not created yet · `live` · `ending_today` live and ending before midnight in Chișinău · `results` after the end; cancelled ones never listed), the card price is the standing high bid (scaled to EUR by the listing's stored rate) else the start price, `auctionId` for the link; `Service.Auction`: the public auction page (`AuctionView`: car, photos, seller verification, phase, times, high bid, bid/bidder counts, `reserveMet` without ever sending the reserve; VIN masked by `MaskVIN`). `Handler`: `GET /api/search` (public): the search box `q` (every word in make, model, title or VIN), filters make, model prefix, year, price in EUR, mileage, fuel, gearbox, drivetrain, region + sector, no reserve (English and buy-it-now), status tab; sorts ending soonest (default: running by end, then upcoming by start, then results), newest, price, year, mileage; page / pageSize, total. `GET /api/auctions/{auctionID}` (public; 404 `auction_not_found` for unknown or cancelled). `/api/search` runs behind `OptionalAuth`: a logged-in caller's cards carry `watched` (user's `watchlist` table). My activity (`activity_handler.go`, `RequireAuth`): `GET /api/me/bids` (auctions with the caller's standing bids: winning / outbid / won (only while the deal is open or sold; `buyer_id` stays set when a deal falls through) / lost), `GET /api/me/cars` (the caller's listings with a status from review + auction: draft, in review, needs changes, scheduled, live, deal, sold, unsold, relisted, cancelled), `GET /api/me/watchlist` (search cards filtered to the watchlist) | implemented |
| `auction` | Selling lifecycle of an approved listing (review stays in catalog, [ADR 0002](adr/0002-auction-starts-at-scheduled.md)). Done: `auctions` table (migration 00011, one per listing); State pattern (`state.go`): `Auction` (Context) delegates `Start`, `OnBid` (anti-sniping: a bid with ≤ 2 min left adds 2 min), `End` (with the `Outcome` from bidding; asks the listing's product whether the hidden reserve is met, `Details.Terms`, a `catalog.SaleTerms` made by `catalog.NewListing` when the auction is loaded), `Settle`, `Sell`, `BackOut`, `OfferSecondChance`, `MakeOffer`, `Accept`, `Decline`, `Expire`, `MarkUnsold`, `Relist`, `Cancel` to one type per state (12, Scheduled → … → Sold / Unsold / Relisted / Cancelled); every transition records an event (`events.go`), taken with `TakeEvents`. `Repository` + `PostgresRepository` (`Change`: every change under the auction's row lock, `SELECT … FOR UPDATE`; `Restore` rebuilds the state); `Service`: `SubscribeListingApproved` (creates the scheduled auction with the confirmed window), `Advance` (start at `StartsAt`, end + settle at `EndsAt`; returns the next deadline), `AcceptBid` (the entry point for bidding: anti-sniping and the bid in one locked transaction; every bid sets `HasBids`), `AcceptRetraction` (bid retractions: the row lock, then `OnBidsWithdrawn` when no bid stands, so buy-now reopens); `FastForward` (development hook `POST /api/dev/auctions/{id}/fast-forward` only: moves the next deadline to now and advances, the same transitions and events as on time); the three hand a `Locked` view (details, state, time after the lock) to the caller's `PlaceFunc`; `BuyNow` (called by bidding's `BuyNow` command, before the first bid: Active → Ended → AwaitingCompletion at the buy-now price, under the same lock), publishing events after commit; `Scheduler` (`scheduler.go`): `time.Ticker` sweep every 30 s + one `time.AfterFunc` per due auction ([ADR 0003](adr/0003-auction-scheduler.md)); it also lapses deals past their deadline, and each sweep first creates the auctions whose `ListingApproved` was lost (`recovery.go`, `CreateMissing`; [ADR 0016](adr/0016-recovery-sweeps-for-lost-events.md)). `Won` and `AnnounceWon` let checkout find won auctions without an order and have `AuctionWon` published again; `OpenDeals` and `EndedDeals` tell messaging and checkout what their threads and orders should look like. Deals after bidding ([ADR 0009](adr/0009-deals-after-bidding.md), migration 00017): a negotiation (reserve not met, 72 h) with one standing offer that the seller or the high bidder can replace, accept or decline; accepting a negotiation or a second-chance offer goes to AwaitingCompletion with `AuctionWon`, so checkout runs for it; `BackOut` by a moderator or `BuyerBackOut` by the buyer through checkout (recorded in `auction_backouts`); `OfferSecondChance` by a moderator to the best standing bid of someone who hasn't backed out (48 h; below the hidden reserve the seller must accept it too, migration 00022, `SecondChanceAccepted` for the first acceptance); from a deal's deadline on the parties' moves are refused (`ErrDealExpired`, 409 `deal_expired`) even before the scheduler lapses it; `ExtendNegotiation` (a moderator moves the deadline later, from the later of the deadline and now, ≤ 7 days at a time, `NegotiationExtended`); `MarkUnsold` by a moderator, also from AwaitingCompletion (a sale that fell through; `ErrNotParty` from a previous buyer's thread). The moderator's operations return only an error and are called by messaging's moderator actions (the `messaging.Deals` port). HTTP (`handler.go`): `GET /api/auctions/{id}/deal` (seller or current buyer; the reserve is never sent), `POST …/deal/offer`, `…/deal/accept`, `…/deal/decline`. `Outcomes` port for the high bid and the next bid: implemented by `bidding.PostgresRepository` (standing bids; `NoBids` remains for tests) | implemented |
| `bidding` | Bids. Done: bid increments (Strategy, `increment.go`): `IncrementStrategy` with `TieredIncrement` (per-currency tier tables) and `FixedIncrement`, `IncrementSchedule` per category slug path (cars €100 below €50,000, €250 from €50,000, €500 from €100,000; fallback €10; placeholders), `MinimumBid`. Bid validation (Chain of Responsibility, `chain.go`): `DefaultChain` = `BidderVerified` → `NotBackedOut` (banned after a back-out, [ADR 0019](adr/0019-buyers-who-back-out-are-banned-from-bidding.md)) → `NotSeller` → `AuctionOpen` → `MinimumIncrement` → `BidLimit` (new accounts ≤ €100,000 until the first completed purchase; placeholder amount; the handler counts completed purchases through the `Purchases` port, implemented by `checkout.CheckoutFacade`); `BuyNowChain` = the same without `MinimumIncrement`. Bid commands (Command, `command.go`, `service.go`): `PlaceBid`, `RetractBid` (own standing bid, until `RetractCutoff` = 1 h before the end), `BuyNow` (at the listing's buy-now price, stored as the auction's last bid, migration 00027), run by `Service.Execute` under the auction's row lock (`auction.Service.AcceptBid` / `AcceptRetraction` / `BuyNow` through the `Auctions` port), bids and the `bid_commands` log written in one transaction, `BidPlaced` / `BidRetracted` published after commit; `Service.Replay` rebuilds the bids from the log. The service depends on the `Repository` interface; `PostgresRepository` implements it and `auction.Outcomes` (the high bid when an auction ends). HTTP (`handler.go`): `GET /api/auctions/{auctionID}/bids` (public, `OptionalAuth`: history newest first, bidders by number, `mine` only for a logged-in caller, high bid, `minimumBid` via `Service.History`), `POST` (place; 20 per minute per user, `auth.LimitByUser`; amount ≤ 100,000,000.00), `DELETE …/bids/{bidID}` (retract; 5 per minute per user; the bid ID is normalised to lower case), `POST /api/auctions/{auctionID}/buy-now` (no body; 5 per minute per user; 409 `no_buy_now` / `buy_now_closed`); errors mapped in `Handler.writeError`. Imports `auction` | implemented |
| `notification` | Tells users what happened in their auctions (Observer subscriber, `events.go`): on `BidPlaced` (outbid), `AuctionWon`, `AuctionSold`, `ReserveNotMet`, `NegotiationOfferMade`, `SecondChanceOffered`, `SecondChanceAccepted`, `AuctionUnsold` stores one in-app notification per recipient (`notifications` table, migration 00015: kind + role + listing title + amount, not rendered text, so the web app translates it). Pure mappings event → `[]Notification`; `Service.notify` stores them (one failing doesn't stop the others; off the bus goroutine: the handler hands each event to a background goroutine, at most 32 at once, and returns, so a slow database never fills the bus queue and holds up `Publish`; `Service.Wait` lets them finish on shutdown, after the bus drains; a failed insert is retried after 0.2 s, 1 s and 3 s with the same ID, within a 10 s timeout per recipient, except when the listing is gone — the bus delivers once, so this is what covers a short database outage; a duplicate ID on retry means an earlier attempt was stored, `ErrAlreadyStored`, and counts as success); `Repository` + `PostgresRepository` (create, list newest first with a cursor, count unread, mark read / all read). Reads `listings.title` read-only, like search ([ADR 0001](adr/0001-search-read-side.md)), and the recipient's switches from `users` (`Prefs.Wants`: `outbid` gates outbid, `results` gates a seller's results; what a buyer must act on is always stored; nothing for a deleted account). HTTP (`handler.go`, the caller's own only): `GET /api/notifications` (`before` cursor = a UUIDv7 id, `limit` ≤ 50, `unreadCount`, `nextBefore`), `POST /api/notifications/{id}/read` (idempotent), `POST /api/notifications/read-all`. Next: email | in progress |
| `messaging` | Buyer–seller deal threads ([ADR 0010](adr/0010-deal-messaging.md), migration 00021): one thread per auction and buyer, opened from `ReserveNotMet` and `AuctionWon` (an accepted negotiation keeps it; a second-chance buyer gets their own), closed (read-only for the parties) on `BuyerBackedOut` for that buyer and on `AuctionUnsold`, flagged on checkout's `DealOverdue`; all five on one subscription (`eventbus.OnAny`) with `eventbus.Retry` (`events.go`). `RecoveryJob` (`recovery.go`, every minute) opens the threads and sets the overdue flags whose events were lost (ports `OpenDeals` and `OverdueDeals`, ADR 0016). `Service` (`service.go`): read and post for the buyer, the seller and moderators (admins), 403 for anyone else; a party reports the other side's message once; moderator actions (`Act`): warn, suspend (the `Accounts` port, `*user.Service`), back out, second chance, extend negotiation, close (the `Deals` port, `*auction.Service`: the State machine decides), each recorded in `moderator_actions`, posted as a Moderator note and published as `ModeratorActionTaken`; an admin who is the thread's buyer or seller can't act on it (422 `request_refused`). `Push` sends `MessageSent` to the WebSocket topic `thread:<id>`; `AllowTopic` allows it to the same people who may read the thread, with the caller's session checked again (`auth.Recheck`). A thread shows its newest 500 messages. HTTP (`handler.go`): `GET /api/threads`, `GET /api/threads/{id}`, `POST /api/threads/{id}/messages` (30 per minute per user), `POST /api/threads/{id}/messages/{messageID}/report`, `GET /api/admin/threads`, `POST /api/admin/threads/{id}/actions`. Not yet: notifications for new messages | implemented |
| `admin` | Moderators' read side (ADR 0014): the review queue with automated checks (VIN, photos, mileage, price), the finished-auction deal list with a status per deal, the users list with suspend/reactivate (through `user`, which ends the sessions), and the event log (a `SubscribeEvery` subscriber writing every event to `event_log`). Reads the other modules' tables with its own sqlc queries and never writes them; approving, rejecting and deal actions stay in `catalog` and `messaging` | implemented |
| `payment` | Payment providers behind one set of interfaces (Abstract Factory, `domain.go`): `ProviderFactory` makes the three products of one family, `Processor` (`Charge`, returns a pending charge and the URL where the customer pays), `Refunder` (full or partial `Refund`), `WebhookVerifier` (`Verify(header, body)`: checks the signature first, then reads the callback into a `WebhookEvent`); `Providers` picks a family by name. Families `maib`, `paynet`, `mia`, each a `Factory` + three products that translate its gateway's API, over a **mock** gateway `Client` (no network; shared bookkeeping in `payment/internal/sandbox`, with random references (`maib-<uuid>`) so a restart never repeats one stored in `orders`; `Client.Complete` plays the customer and returns the signed callback). Amounts are `money.Money`; one set of errors for every provider. Car payments stay out of scope (the platform connects buyer and seller); used for the buyer fee by `checkout` (and promotions later). Wired in `cmd/api` with a merchant secret generated at startup; no tables or events of its own | implemented (mock gateways only) |
| `checkout` | The sale after the auction behind one Facade (`CheckoutFacade`, `facade.go`, [ADR 0008](adr/0008-checkout-fee-gates-contacts-both-confirm.md)): on `AuctionWon` (`events.go`; `AuctionWon`, `BuyerBackedOut` and `AuctionUnsold` on one `eventbus.OnAny` queue, so they are handled in publish order, each with `eventbus.Retry`) creates the order (an open order of another buyer is refused, so a second-chance buyer never inherits it) (`orders` table, migration 00016, one per auction, deadline win + 7 days); the buyer fee (catalog's fee Strategy on the price in EUR, through `money.Converter`) is charged with the provider the buyer picks (`payment.Providers`; lei for Paynet and MIA) and settled by its verified webhook (a paid charge that a newer one replaced becomes the fee if it is still unpaid, `SettleLateFee`, or is refunded through the family's `Refunder` if the fee was paid already; a charge paid after the order was cancelled is refunded too, and the fee recorded as `refunded`, migration 00023); once paid, each side sees the other's email and phone (read live from `users`, read-only) and ticks a 4-step checklist; when both have confirmed, `auction.Service.Sell` with the order's buyer and price (AwaitingCompletion → Sold, `AuctionSold`; a stale order of a buyer who backed out is refused with `auction.ErrNotParty`, 409) and the order is completed. Ports it owns: `Repository`, `FeeCalculator`, `Converter`, `Sales`. HTTP (`handler.go`): `GET /api/auctions/{id}/order`, `POST /api/orders/{id}/fee`, `PUT /api/orders/{id}/steps/{n}`, `POST /api/orders/{id}/confirm` (buyer or seller only), `POST /api/orders/{id}/back-out` (the buyer withdraws: `auction.Service.BuyerBackOut`, then the order is cancelled), `POST /api/payments/{provider}/webhook` (public, signed). On `BuyerBackedOut` (a moderator's back-out too) the buyer's order is cancelled (contacts hidden, fee kept); a later `AuctionWon` for the same auction (second chance) starts a new order. On `AuctionUnsold` (a moderator closed the deal) an open order is cancelled and its paid fee marked `refund_due` in the same UPDATE; `RefundDue` (`refund.go`) gives it back through the family's `Refunder`, and `RefundJob` (at startup and every 10 minutes) retries what failed ([ADR 0018](adr/0018-refund-the-fee-when-a-moderator-closes-a-deal.md)). `OverdueJob` (`overdue.go`, every minute, migration 00020) flags open orders past their deadline once (`orders.overdue_at`, set by the same UPDATE that finds them) and publishes `DealOverdue`. `RecoveryJob` (`recovery.go`, every minute) opens the order of a won auction whose `AuctionWon` was lost, cancels (and refunds, if due) an order whose deal ended, and closes a sale that both sides confirmed, through its `DealAuctions` port ([ADR 0016](adr/0016-recovery-sweeps-for-lost-events.md)). | implemented |
| `shipping` | Out of MVP scope | planned |

**Generic core vs vehicle.** `catalog` holds what every listing has, whatever is sold (seller,
category, title, description, sale type, prices) and knows nothing about cars, so the
deferred general marketplace can reuse it unchanged. `vehicle` adds the car attributes and
assembles car listings with `CarListingBuilder`, calling catalog's exported API (`NewListing`,
`Listing`, `Category`). It stores the `listings` row through `vehicle.ListingStore`, a port it
owns, in the same transaction as its `cars` row; `cmd/api` plugs catalog's repository into that
port (`carListingStore`), so vehicle never constructs catalog's persistence itself. The dependency goes one way only, vehicle → catalog; it is a synchronous
call into another module's public domain API, not its internals. Events stay the way modules
*react* to each other.

### 3.1 How modules talk

**The rule:** a module announces what happened with an event, and calls another module directly only
when it needs the answer before it can continue. A direct call goes through a small interface
owned by the caller (a port) or through the other module's exported domain API. `cmd/api` wires
them. There are no import cycles; where two modules need each other, one side has a port.

| Caller → callee | Through | Why not an event |
|---|---|---|
| `bidding` → `auction` | `bidding.Auctions` (`AcceptBid`, `AcceptRetraction`, `BuyNow`) | The bid is decided under the auction's row lock, in its transaction |
| `auction` → `bidding` | `auction.Outcomes` (`HighBid`, `NextBid`) | The end needs the final high bid in the same transaction |
| `auction` → `catalog` | `catalog.SaleTerms`, `catalog.NewListing` | The listing type's rules (reserve, buy-now) decide the next state |
| `bidding` → `checkout` | `bidding.Purchases` | The bid limit depends on completed purchases |
| `checkout` → `auction` | `checkout.Sales`, `checkout.DealAuctions` | The user waits for the sale or back-out to be accepted or refused |
| `checkout` → `catalog` | `checkout.FeeCalculator` | The fee is part of the answer |
| `checkout` → `payment` | `payment.ProviderFactory` | The user is sent to the payment page |
| `messaging` → `auction`, `user` | `messaging.Deals`, `messaging.Accounts` | The moderator must see whether the action was allowed |
| `messaging` → `auction`, `checkout` | `messaging.OpenDeals`, `messaging.OverdueDeals` | Recovery compares with the source of truth |
| `vehicle` → `catalog`, `auction` | `vehicle.Catalog`, `vehicle.ListingStore`, `vehicle.Auctions` | A car is stored with its listing; relisting needs the auction's consent |
| `admin` → `user` | `admin.Accounts` | The moderator sees the result of a suspension |

`notification`, `live` and the event log only listen. `search` and `admin` read other modules' tables
([ADR 0001](adr/0001-search-read-side.md), [ADR 0014](adr/0014-admin-read-side-and-event-log.md)).
The cost: these calls tie the modules together at run time. In a split into services, every row above
would become a network call, which is why `auction` and `bidding` would have to move together (§9.3).

Frontend: `web/` (pnpm workspaces).

| Package | Responsibility | Status |
|---|---|---|
| `apps/auto` | Car auctions SPA (Vite + React Compiler, Bulletproof React structure) | implemented (auctions, auction page with live bidding, sell form, my activity, notifications, deals, account, auth, moderation, legal, how it works; pages in §7.8) |
| `packages/ui` | shadcn/ui primitives restyled with the design tokens (button, dialog, input, label, native-select, password-input, popover, sheet, skeleton, switch, tabs, textarea) | implemented |
| `packages/api` | RTK Query base API (`base-api.ts`) | implemented |

## 4. Event catalog

Events travel through `internal/platform/eventbus` (Observer pattern, see
[`patterns.md`](patterns.md#observer--behavioral); class diagram
`diagrams/class/eventbus.puml`).

**Delivery semantics.** `Publish` queues the event and returns; each subscription has its own
buffered queue (64 by default) and goroutine, so it receives events **in publish order**,
**asynchronously**, **at most once**. Two subscriptions run independently: a subscriber that
needs several event types in order registers them as one subscription (`SubscribeAll`, or
`OnAny` with a type switch), as `live` does. A handler error or panic is logged and does not affect other
subscribers. On shutdown the bus refuses new events and drains the queues (bounded by
`SHUTDOWN_TIMEOUT`); events still queued if the process crashes are **lost** — acceptable for
notifications and live updates, not for state that must survive (that is written to Postgres by
the publishing module before it publishes). The events a sale can't continue without are backed by
sweeps: an approved listing without an auction, a won auction without an order, an open order on an
ended deal, a deal without its message thread are found and the work is redone ([ADR 0016](adr/0016-recovery-sweeps-for-lost-events.md)). A full queue makes `Publish` wait (back-pressure)
until the caller's context ends, after it has queued the event for every subscriber with room,
so one slow subscriber never delays the others. The exception is a `SubscribeEvery` subscriber
(the event log): it watches the whole app, so it never holds up a publisher; an event that finds
its queue full is dropped for it, with a warning. Handlers that do slow I/O (`notification`)
return quickly and do it in the background, so their queue doesn't fill.

**Conventions.** An event is a Go struct declared in the publishing module's `events.go`, passed
by value, with a value-receiver `EventName()` returning a constant `"<module>.<snake_case>"`
(e.g. `"bidding.bid_placed"`). Payloads carry IDs and the few values subscribers need, never
whole aggregates; money is minor units + currency code; times are UTC `time.Time`.
Subscribers register at startup with `eventbus.On`. `admin` also receives **every** event through
`SubscribeEvery` and stores its name and fields in `event_log` (except `messaging.message_sent`:
message text stays in its thread), so the rows below don't list it as a subscriber.

Rows move from "planned" to "implemented" in the commit that adds the event; an implemented
row's payload matches its struct.

| Event | Publisher | Subscribers | Payload | Status |
|---|---|---|---|---|
| `UserRegistered` (`user.registered`) | `user` (`internal/user/events.go`) | `user.verification` (`user.Service.SubscribeVerification`: emails the verification code); planned: notification (welcome email), audit | UserID, RegisteredAt | implemented |
| `PasswordResetRequested` (`user.password_reset_requested`) | `user` (`internal/user/events.go`) | `user.reset_code` (`user.Service.SubscribePasswordReset`: creates and emails the reset code, so the HTTP answer doesn't reveal whether the email has an account) | UserID, RequestedAt | implemented |
| `PasswordReset` (`user.password_reset`) | `user` (`internal/user/events.go`) | planned: notification ("your password was changed" email), audit | UserID, ResetAt | implemented |
| `ListingApproved` (`catalog.listing_approved`) | `catalog` (`internal/catalog/events.go`), after `POST /api/admin/listings/{id}/approve` | `auction` (`auction.Service.SubscribeListingApproved`: creates the scheduled auction; idempotent); planned: notification ("listing approved"), search (indexes the listing) | ListingID, SellerID, ReviewerID, ApprovedAt, AuctionStartsAt, AuctionEndsAt | implemented |
| `ListingRejected` (`catalog.listing_rejected`) | `catalog` (`internal/catalog/events.go`), after `POST /api/admin/listings/{id}/reject` | planned: notification ("listing needs changes", with the reason) | ListingID, SellerID, ReviewerID, Reason, RejectedAt | implemented |
| `AuctionStarted` (`auction.started`) | `auction` (`internal/auction/events.go`), Scheduled → Active, by the scheduler at `StartsAt` (`Service.Advance`) | `live` (`auction_started`: bidding opens); planned: notification, search | AuctionID, ListingID, SellerID, StartedAt, EndsAt | implemented |
| `BidPlaced` (`bidding.bid_placed`) | `bidding` (`internal/bidding/events.go`), after a `PlaceBid` command commits (`Service.Execute`) | `live` (`live.Subscribe`: `bid_placed` to the auction's WebSocket topic, without the bidder), `notification` (`outbid` to `OutbidBidderID`, unless empty or the bidder themselves); planned: outbid email, search, audit (anti-sniping is not a subscriber: it runs inside the bid's transaction, `auction.Service.AcceptBid`, [ADR 0003](adr/0003-auction-scheduler.md)) | AuctionID, ListingID, BidID, BidderID, Amount (`money.Money`), PlacedAt, EndsAt (after any extension), OutbidBidderID (previous high bidder; empty for the first bid or a raise of one's own bid) | implemented |
| `BidRetracted` (`bidding.bid_retracted`) | `bidding`, after a `RetractBid` command commits | `live` (`bid_retracted`: the browser refetches the price and the history); planned: notification (the new high bidder), admin (retractions watched for abuse) | AuctionID, ListingID, BidID, BidderID, Amount, RetractedAt, HighBidderID and HighBid after the retraction (empty/zero when no bid stands) | implemented |
| `UserOutbid` | `bidding` | notification, ws hub | AuctionID, OutbidUserID, NewAmount, Currency | not needed so far: `notification` reads `BidPlaced.OutbidBidderID` |
| `AuctionExtended` (`auction.extended`) | `auction`, a bid with ≤ 2 min left (Active/Extended → Extended), in `Service.AcceptBid` | `live` (`auction_extended`: the new countdown); planned: notification | AuctionID, ListingID, SellerID, BidAt, NewEndsAt | implemented |
| `AuctionEnded` (`auction.ended`) | `auction`, Active/Extended → Ended, by the scheduler at `EndsAt` (`Service.Advance`); the hidden reserve is evaluated here | `live` (`auction_ended`: final price, reserve met or not); planned: notification, search | AuctionID, ListingID, SellerID, EndedAt, HighBidderID (empty without bids), HighBid (`money.Money`), ReserveMet (never the reserve itself), BoughtNow (ended by a buy-now: the buyer and the buy-now price are in HighBidderID / HighBid; `Service.BuyNow` has no endpoint yet) | implemented |
| `AuctionWon` (`auction.won`) | `auction`, Ended → AwaitingCompletion (right after `AuctionEnded`), and Negotiation/SecondChanceOffer → AwaitingCompletion when the deal is accepted (the new buyer and the agreed price) | `notification` (`auction_won` to the buyer and the seller), `checkout` (creates the order; after a back-out a new one for the second-chance buyer); `messaging` (opens the deal thread for that buyer, or keeps the negotiation's); planned: email | AuctionID, ListingID, SellerID, BuyerID, Amount, At | implemented |
| `ReserveNotMet` (`auction.reserve_not_met`) | `auction`, Ended → Negotiation, right after `AuctionEnded`; open 72 h | `notification` (`reserve_not_met` to the seller and the high bidder), `messaging` (opens the negotiation's thread); planned: email | AuctionID, ListingID, SellerID, HighBidderID, HighBid, DeadlineAt, At | implemented |
| `NegotiationOfferMade` (`auction.negotiation_offer_made`) | `auction`, an offer or counter-offer in Negotiation (`POST /api/auctions/{id}/deal/offer`) | `notification` (`negotiation_offer` to the other party); planned: messaging | AuctionID, ListingID, SellerID, HighBidderID, ByID, Amount, DeadlineAt, At | implemented |
| `NegotiationExtended` (`auction.negotiation_extended`) | `auction`, a moderator's `extend_negotiation` action (Negotiation → Negotiation, the deadline moves later) | planned: notification (both parties) | AuctionID, ListingID, SellerID, DeadlineAt, At | implemented (recorded) |
| `BuyerBackedOut` (`auction.buyer_backed_out`) | `auction`, AwaitingCompletion → BuyerBackedOut: a moderator (`back_out` action in the thread) or the buyer (`POST /api/orders/{id}/back-out`, through checkout) | `checkout` (cancels the order), `messaging` (closes that buyer's thread); planned: notification. The ban from bidding needs no subscriber ([ADR 0019](adr/0019-buyers-who-back-out-are-banned-from-bidding.md)) | AuctionID, ListingID, SellerID, BuyerID, ByModerator, At | implemented |
| `SecondChanceOffered` (`auction.second_chance_offered`) | `auction`, BuyerBackedOut → SecondChanceOffer (a moderator's `second_chance` action: the best standing bid of someone who hasn't backed out); open 48 h | `notification` (`second_chance_offer` to the next bidder, and to the seller when `SellerMustAccept`); planned: email | AuctionID, ListingID, SellerID, BidderID, Amount, SellerMustAccept (below the hidden reserve), DeadlineAt, At | implemented |
| `SecondChanceAccepted` (`auction.second_chance_accepted`) | `auction`, SecondChanceOffer → SecondChanceOffer: the first of the bidder and the seller accepted an offer below the reserve; the second acceptance records `AuctionWon` | `notification` (`second_chance_accepted` to the other party) | AuctionID, ListingID, SellerID, BidderID, ByID, Amount, DeadlineAt, At | implemented |
| `AuctionSold` (`auction.sold`) | `auction`, AwaitingCompletion → Sold (`Service.Sell`, called by `checkout` when both parties confirmed) | `notification` (`auction_sold` to the buyer and the seller); planned: messaging, user (bid limit), email | AuctionID, ListingID, SellerID, BuyerID, Amount, SoldAt | implemented |
| `AuctionUnsold` (`auction.unsold`) | `auction`, Ended (no bids)/AwaitingCompletion (a moderator closed it)/Negotiation/BuyerBackedOut/SecondChanceOffer → Unsold | `checkout` (cancels an open order and refunds its paid fee), `messaging` (closes the auction's threads), `notification` (`auction_unsold`, `deal_declined`, `deal_expired` or `deal_closed` by reason, to the seller and the deal's other party, except who declined); planned: search | AuctionID, ListingID, SellerID, Reason (`no_bids`, `declined`, `expired`, `closed`), BuyerID (the deal's other party; empty without bids or after a back-out), ByID (who declined), Won (the buyer had won, so there is an order), At | implemented |
| `AuctionRelisted` (`auction.relisted`) | `auction`, Unsold → Relisted (`Service.Relist`, from `POST /api/listings/{id}/relist`) | planned: search | AuctionID, ListingID, SellerID, At | implemented (recorded) |
| `AuctionCancelled` (`auction.cancelled`) | `auction`, Scheduled → Cancelled (domain only: no service method or endpoint cancels an auction yet, so it is never published) | planned: notification, search | AuctionID, ListingID, SellerID, At | implemented (recorded) |
| `MessageSent` (`messaging.message_sent`) | `messaging` (`internal/messaging/events.go`), a party's or a moderator's post (`POST /api/threads/{id}/messages`, and the note of every moderator action) | `messaging.Push` (`message` to the WebSocket topic `thread:<id>`); planned: notification (email the other party) | MessageID, ThreadID, AuctionID, SellerID, BuyerID, AuthorID, AuthorRole, Body, At | implemented |
| `MessageReported` (`messaging.message_reported`) | `messaging`, a party's first report of a message | admin (the deal shows as reported in `GET /api/admin/deals`, read from `message_reports`); planned: audit | MessageID, ThreadID, AuctionID, AuthorID, ReporterID, Reason, At | implemented |
| `DealOverdue` (`checkout.deal_overdue`) | `checkout` (`OverdueJob`), an order still open at its deadline (7 days after the win), once per order | `messaging` (flags the thread; `GET /api/admin/threads?overdue=true`); planned: notification | OrderID, AuctionID, ListingID, BuyerID, SellerID, DeadlineAt, At | implemented |
| `UserSuspended` (`admin.user_suspended`) | `admin` (`internal/admin/events.go`), a moderator suspended an account from the users list (`POST /api/admin/users/{id}/suspend`), after `user` set `suspended_until` and deleted the sessions | admin (event log); planned: notification | UserID, ModeratorID, Until, Note, At | implemented |
| `UserReactivated` (`admin.user_reactivated`) | `admin`, a moderator ended a suspension (`POST /api/admin/users/{id}/reactivate`) | admin (event log) | UserID, ModeratorID, At | implemented |
| `ModeratorActionTaken` (`messaging.moderator_action_taken`) | `messaging`, after a moderator's action (`POST /api/admin/threads/{id}/actions`) took effect and was recorded | planned: audit, notification | ActionID, ThreadID, AuctionID, ModeratorID, Action, TargetUserID, Note, Until (suspend), At | implemented |

### 4.1 Real-time updates (WebSocket)

Why a WebSocket and not SSE or polling: [ADR 0006](adr/0006-websocket-for-live-updates.md).

```
bidding / auction ──Publish──▶ eventbus ──▶ live (subscriber) ──Broadcast("auction:<id>")──▶ ws.Hub
messaging ─────────Publish──▶ eventbus ──▶ messaging.Push ──Broadcast("thread:<id>")─────▶   │ one queue per socket
                                                     browser tabs subscribed to the topic ◀┘
```

- **Path:** `GET /ws` (`internal/platform/ws.Hub`, `github.com/coder/websocket`). Mounted
  outside `/api`, so no chi `Timeout`. net/http clears the server's 15 s read/write deadlines
  on hijack. Behind the Vite proxy in dev (`ws: true`, without `changeOrigin`, so `Host` stays
  the page's) and Caddy in prod.
- **Who may connect:** anyone (bids are public; `user.Handler.OptionalAuth` adds the caller's
  identity when the session cookie is valid, for private topics), from the page's own origin (`Origin` must
  equal `Host`) or one listed in `CORS_ALLOWED_ORIGINS`; other origins get 403. 300 new sockets
  per minute per IP (`httpx.LimitByClientIP`): high, because many users can share one IP
  (carrier-grade NAT on mobile, campus networks) and all of them reconnect after a deploy; it only
  stops a script opening sockets in a loop. The client retries a 429 with its reconnect backoff.
- **Protocol** (JSON text frames, documented in `api/openapi.yaml`): the client sends
  `subscribe` / `unsubscribe` with a topic and gets `subscribed` / `unsubscribed` / `error`.
  Topics: `auction:<auctionID>` with the ID in lower case (`live.AllowTopic`, public) and
  `thread:<threadID>` (`messaging.Service.AllowTopic`: only the thread's buyer, seller and
  moderators, checked against the database when subscribing and again at every 30 s ping, outside
  the hub's lock; a topic no longer allowed is dropped with `unsubscribed` / "access revoked"),
  at most 20 per socket, client messages ≤ 512 bytes. Pushed messages:

  | Message `type` | From event | Fields |
  |---|---|---|
  | `auction_started` | `auction.AuctionStarted` | auctionId, endsAt |
  | `bid_placed` | `bidding.BidPlaced` | auctionId, bidId, amount (minor units), currency, placedAt, endsAt |
  | `bid_retracted` | `bidding.BidRetracted` | auctionId, bidId, retractedAt (no new high bid: a late message would show a price that is too low) |
  | `auction_extended` | `auction.AuctionExtended` | auctionId, endsAt |
  | `auction_ended` | `auction.AuctionEnded` | auctionId, endedAt, highBid (null without bids), currency, reserveMet, boughtNow |
  | `message` | `messaging.MessageSent` | threadId, id, authorId, authorRole, body, createdAt |

  No bidder IDs and never the reserve amount. The browser refetches the bid history (bidder
  numbers, `mine`) on `bid_placed` and `bid_retracted`.
- **Slow and dead clients:** each socket has its own queue (32 messages) drained by its own
  writer goroutine. `Broadcast` never waits: a full queue closes that socket (1008), and a
  ping every 30 s closes sockets whose browser is gone. Neither the bus nor other watchers
  are held up.
- **Delivery:** at most once, like the bus. A client that reconnects (network drop, kick,
  deploy) subscribes again, but doesn't refetch the auction: a bid missed while offline shows with
  the next message or page load (refetching on reconnect is **planned**). Postgres is the source of
  truth; messages are hints carrying the new values. Messages for one auction arrive in the
  order their events were published (one bus subscription in `live`, one queue per socket).
  Publish order isn't commit order across publishers: the bid request publishes `BidPlaced`
  after its commit and the scheduler publishes `AuctionEnded` after its own, so a bid accepted
  just before the end can arrive after `auction_ended`. Its `highBid` is read under the
  auction's row lock after every accepted bid, so it is final: the client treats `auction_ended` as final and ignores a later `bid_placed` or `auction_extended` for that auction.
- **Shutdown:** `http.Server.Shutdown` doesn't track hijacked connections, so `main` calls
  `Hub.Shutdown` right after it. Every socket gets "going away" (1001) and the browser
  reconnects to the next instance. Then the bus drains; broadcasts after that do nothing.
  These steps run even when the HTTP shutdown times out (a request still running); they then
  get a 5 s grace of their own (`drainGrace`) so the bus still drains.
- **Scaling limit:** the hub lives in one process. With several instances, each would need
  every event, which is what the planned NATS bus gives. Planned next on the same socket:
  `user:<id>` notifications. A user
  suspended or logged out elsewhere keeps their socket until the next ping (at most 30 s), which
  closes it (1008 "session ended", `Options.KeepOpen`).

## 5. Integrations

Every external system is reached through an interface the module owns (a port) and an adapter,
so a mock and a real provider are interchangeable. Overview:
[`diagrams/architecture/c4-context.puml`](diagrams/architecture/c4-context.puml).

| Integration | Purpose | Status |
|---|---|---|
| PostgreSQL 16 | Primary data store | implemented (connection + health check) |
| SMTP (Mailpit in dev) | Verification and password-reset codes by email; notification emails are planned | implemented: `internal/platform/mail.SMTPSender` behind the `mail.Sender` interface, configured by `SMTP_ADDR` / `MAIL_FROM` (Mailpit `mailpit:1025` in docker-compose, no auth). A production relay needs SMTP auth added (planned) |
| SMS gateway | Phone verification codes | mock only: `internal/platform/sms.LogSender` behind the `sms.Sender` interface writes each message to the log; a real provider adapter is planned (production logs a startup warning while the mock is in use) |
| BNM exchange rates (XML) | EUR + ≈ MDL display of every price; `listings.price_eur_minor` for search; the new-account bid limit | implemented: `internal/platform/money/bnm.Adapter` (Adapter) reads BNM's official rates (`GET {BNM_URL}?get_xml=1&date=DD.MM.YYYY`, default `https://www.bnm.md/en/official_exchange_rates`; `ValCurs`/`Valute` XML, `Value` lei per `Nominal` units, read into exact fractions with `encoding/xml`). The day is today in Europe/Chisinau, falling back up to 3 days while a day is unpublished. HTTP timeout 5 s. Behind `money.CachedRates` (caching Proxy, `RATES_TTL`, default 1 h; stale up to 72 h on failure), served to the web app by `GET /api/rates`, which converts prices in the browser ([ADR 0007](adr/0007-exchange-rates-bnm-cached-converted-in-browser.md); sequence: [`exchange-rates.puml`](diagrams/sequence/exchange-rates.puml)). `catalog.RatesJob` (at startup, then every 10 min) copies the latest rates into `money.SnapshotRates`, which catalog and bidding's `BidLimit` convert with, and converts the stored `price_eur_minor` of USD/MDL listings again when the rates changed |
| VIN decoder | Prefill car fields on the sell form | mock only: the `vehicle.VINDecoder` port is implemented by `vehicle/vinmock.Adapter`, which wraps `vinmock.Client`, a fake provider answering in a key/value JSON shape with five sample VINs. A real provider = a new adapter package (not chosen yet). Wired in `cmd/api`, used by the sell form's Autofill |
| MAIB e-commerce | Card payments (page redirect), refunds, signed callbacks; EUR, USD, MDL | mock only: `payment/maib` (`Factory`, `Processor`, `Refunder`, `WebhookVerifier`) over `maib.Client`, a fake gateway (decimal-string amounts, error codes in the answer, callback signature in the body: base64 HMAC-SHA256 of the `result` object). A real integration replaces the client; the products' interfaces stay |
| Paynet | Payments through Paynet (wallet, cards, terminals), reversals, signed callbacks; MDL only | mock only: `payment/paynet` over `paynet.Client` (minor-unit amounts, numeric currency `498`, numeric result codes, `X-Paynet-Signature` header: hex HMAC-SHA256 of the body) |
| MIA instant payments (BNM) | Pay by QR code from any Moldovan bank app, returns to the payer, signed callbacks; MDL only | mock only: `payment/mia` over `mia.Client` (QR link as the payment URL, amounts in bani, dotted error codes, `X-MIA-Signature` header: base64 HMAC-SHA512 of the body). All three are wired in `cmd/api` for the checkout buyer fee, with a merchant secret generated at startup (env vars when real providers come); webhooks at `POST /api/payments/{provider}/webhook` |
| Photo storage | Listing and profile photos | implemented: `internal/platform/storage.LocalDisk` behind the `Storage` interface, files under `MEDIA_DIR` (docker-compose: the `media` volume at `/data/media`), served by the backend at `/media/*`. S3-compatible storage later = another `Storage` implementation |

## 6. Data

PostgreSQL 16; schema changes are goose migrations in `backend/db/migrations/`
(`00001_init.sql` is an empty baseline), queries are SQL files in `backend/db/queries/`
compiled by sqlc into `internal/platform/db/dbgen`. Each module wraps the generated code in its
own `repository.go`, so domain types never depend on sqlc/pgx types. Tables by module, with the
main foreign keys: [`diagrams/architecture/data-model.puml`](diagrams/architecture/data-model.puml). The ports between `auction` and
`bidding` pass an open transaction as an opaque `uow.Tx`, which only the repositories can open
([ADR 0020](adr/0020-services-pass-an-opaque-unit-of-work.md)).

Only the owner in the table below writes a table. Other modules may read it, foreign keys cross
modules, and three kinds of transactions do too. [ADR 0017](adr/0017-shared-database-and-transactions.md) lists them, with the reasons
and the costs.

| Table | Owner | Notes |
|---|---|---|
| `users` | `user` | UUID key (`gen_random_uuid()`), email unique and stored lower-case, argon2id `password_hash`, `role` enum `user_role` (`user`, `admin`), verification timestamps (null = not verified); `phone` (E.164) is set only by phone verification and is unique (`users_phone_key`; NULLs don't collide); `suspended_until` (migration 00019; NULL or past = not suspended); migration 00024: `display_name`, `city` (≤ 60), `avatar_key`, `notify_outbid`/`notify_watched`/`notify_results` (default true), `notify_news` (default false), `deleted_at` (set when the account is deleted: email becomes `deleted+<id>@deleted.invalid`, password, phone and profile cleared) |
| `sessions` | `user` | `token_hash` (SHA-256 of the cookie token) as key, `user_id` → `users` (cascade), `expires_at`; indexes on `user_id` (log out everywhere) and `expires_at`; expired rows are ignored on lookup but not deleted yet (`DeleteExpiredSessions` has no caller; a periodic job is planned); migration 00024: `id` (UUID, for signing one device out), `user_agent` (≤ 512), `ip`, `last_seen_at` |
| `watchlist` | `user` (written), `search` (read) | Key (`user_id`, `listing_id`), both cascade; `created_at`; index on `listing_id`. Only approved listings can be added |
| `verification_codes` | `user` | key (`user_id`, `channel` enum `verification_channel`: `email`, `phone`), so one live code per channel and a new code replaces the old; `target` (address the code was sent to), `code_hash`, `attempts`, `expires_at` |
| `categories` | `catalog` | Adjacency list: `id` (identity), `parent_id` → `categories` (null = top level, `ON DELETE RESTRICT`), `slug` unique and URL-safe (checked), `name`, `position` (order among siblings); index on `parent_id`. Seeded by `00006_categories.sql`: Vehicles → Cars → Sedan, Hatchback, Wagon, SUV, Coupe, Convertible, Minivan, Pickup, Van. Built into a tree in Go (`catalog.BuildTree`) |
| `listings` | `catalog` | Generic core of a listing (car fields come with the vehicle module): UUID key, `seller_id` → `users`, `category_id` → `categories` (both `ON DELETE RESTRICT`), `type` enum `listing_type` (`english_auction`, `reserve_auction`, `buy_it_now`), `title` (1–120 chars), `description`, `currency` enum `currency_code` (`EUR` default, `USD`, `MDL`), nullable `start_price_minor`, `reserve_minor`, `buy_now_minor` (bigint minor units, > 0); CHECK `listings_prices_match_type` mirrors the factories' price rules; indexes on `seller_id` and `category_id`; review: `status` enum `listing_status` (`draft` default, `pending_review`, `approved`, `rejected`), `rejection_reason` (non-empty exactly when rejected, CHECK `listings_rejection_has_reason`), `submitted_at`, `reviewed_at`, `reviewed_by` → `users`, `updated_at`; partial index on `submitted_at` for pending listings (review queue). Seller changes are conditional updates (`WHERE seller_id = … AND status IN (draft, rejected)`); photo writes, submit and delete first lock the listing row (`LockEditableListing`), so submit's photo count can't miss a delete running at the same time; `price_eur_minor`: the card price (start or buy-now price; current bid later) in EUR, filled by the repository through `money.Rates` and refreshed by `RatesJob` when the rates change, so search can filter and sort listings in any currency; partial indexes for search on `price_eur_minor` and `reviewed_at` where `status = approved`; `auction_starts_at`, `auction_ends_at` (migration 00012): the auction window, NULL until proposed, confirmed on approval (CHECK `listings_schedule_complete`: both or neither, end after start; `listings_schedule_needs_auction` dropped again in 00013, when buy-it-now became an auction); 00013 also redefines `listings_prices_match_type`: buy-it-now needs a start price and a buy-now price above it, and no reserve |
| `cars` | `vehicle` | One row per car listing: `listing_id` = PK and FK → `listings` (`ON DELETE CASCADE`); make, model, year, `mileage_km`, enums `car_fuel`, `car_gearbox`, `car_drivetrain`, `car_color`, `car_steering`; `engine_cc` (CHECK `cars_engine_matches_fuel`: 0 for electric, 50–10,000 otherwise), `power_hp`, `vin` (17 chars, no I/O/Q; not unique, a car can be relisted; indexed for search), `region` (slug) + `sector`, `highlights`. **No body column**: the body type is the listing's category (read with a join). **No customs column.** Written together with its `listings` row in one transaction; search indexes: `(lower(make), lower(model) text_pattern_ops)` (exact make, model prefix), `year`, `mileage_km`, `(region, sector)` |
| `listing_photos` | `catalog` | One row per photo: UUID key, `listing_id` → `listings` (`ON DELETE CASCADE`; the service deletes the files), `storage_key` (unique; `listings/<listing id>/<random>.jpg`), `position` (0 = main photo; unique per listing, **deferrable** so a reorder can swap positions in one transaction), `content_type` (`image/jpeg` or `image/png`), `width`, `height`, `size_bytes` |
| `auctions` | `auction` | One per listing (`listing_id` unique, → `listings`, `ON DELETE RESTRICT`); `state` enum `auction_state` (12 values, `scheduled` default); `starts_at`, `ends_at` (moves with each anti-sniping extension; CHECK end after start); `buyer_id` → `users` and `price_minor` (set together, CHECK `auctions_buyer_has_price`; the high bid, then the agreed price or the second-chance offer), `reserve_met` (NULL until the end); CHECK `auctions_outcome_matches_state` repeats the states' rules; seller and currency come from the listing; partial indexes for the scheduler: `starts_at` where scheduled, `ends_at` where active/extended (`ListAuctionsDue`); created from `ListingApproved` (`ON CONFLICT (listing_id) DO NOTHING`); every change locks the row first (`GetAuctionForUpdate`, which joins the listing's seller, currency, hidden `reserve_minor` and `buy_now_minor`); `has_bids` (migration 00013, set by the first bid; buy-now is only possible while false); migration 00017: `offer_minor` + `offer_by` → `users` (the negotiation's standing offer; migration 00022: also the first acceptance of a second-chance offer below the reserve, so only in negotiation and second_chance_offer), `deadline_at` (exactly in negotiation and second_chance_offer; partial index for the scheduler) |
| `auction_backouts` | `auction` | Buyers who backed out of an auction (migration 00017): key (`auction_id`, `buyer_id`), `by_moderator`, `backed_out_at`; written in the transaction of the back-out, read under the row lock to exclude them from a second-chance offer; read by `bidding` to ban the buyer ([ADR 0019](adr/0019-buyers-who-back-out-are-banned-from-bidding.md), index on `buyer_id` in migration 00031) |
| `bids` | `bidding` | One row per placed bid: UUID key (UUIDv7 from the `PlaceBid` command), `auction_id` → `auctions`, `bidder_id` → `users` (both `ON DELETE RESTRICT`), `amount_minor` (> 0, the listing's currency), `placed_at`, `retracted_at` (null while the bid stands; CHECK not before `placed_at`); partial index (`auction_id`, `amount_minor` DESC) on standing bids for the high bid. A view of `bid_commands`: replaying the log rebuilds it |
| `bid_commands` | `bidding` | The command log (Command pattern): `seq` identity = execution order, `auction_id`, `kind` enum `bid_command_kind` (`place_bid`, `retract_bid`, `buy_now`), `issued_by` → `users`, `bid_id` → `bids` (placed or retracted), `amount_minor` (place_bid only, CHECK `bid_commands_amount_matches_kind`), `executed_at`; index (`auction_id`, `seq`). Written in the same transaction as the bid change; only executed commands are logged |
| `notifications` | `notification` | One row per recipient: UUIDv7 key from Go (time-ordered, the list cursor), `user_id` → `users`, `kind` enum `notification_kind` (`outbid`, `auction_won`, `auction_sold`, `reserve_not_met`, `second_chance_offer`; migration 00030: `negotiation_offer`, `second_chance_accepted`, `auction_unsold`, `deal_declined`, `deal_expired`, `deal_closed`), `role` enum `notification_role` (`bidder`, `buyer`, `seller`), `auction_id` → `auctions`, `listing_id` → `listings` (all `ON DELETE RESTRICT`), `listing_title` (copied from the listing when created), `amount_minor` + `currency` (both null for the unsold kinds), `created_at` (the event's time), `read_at` (null = unread); indexes (`user_id`, `id DESC`) for the list and partial (`user_id`) `WHERE read_at IS NULL` for the badge |
| `orders` | `checkout` | One open order per won auction (`auction_id` → `auctions`, unique where not `cancelled`, migration 00018: a second-chance buyer gets a new order after a back-out; `listing_id`, `buyer_id`, `seller_id`, all `ON DELETE RESTRICT`); sale `price_minor` + `currency`; `status` enum `order_status` (`awaiting_fee`, `in_progress`, `completed`, `cancelled` with `cancelled_at`: the buyer backed out or a moderator closed the deal, contacts hidden); buyer fee: `fee_status` enum `fee_status` (`unpaid`, `pending`, `paid`, `failed`, `refund_due`: a moderator closed the deal, owed to the buyer, migrations 00028–00029, partial index for the job; `refunded`: given back, also when paid after the order was cancelled, migration 00023), `fee_minor` + `fee_currency`, `fee_provider`, `fee_ref` (unique with the provider when set), `fee_redirect_url`, `fee_charged_at`, `fee_paid_at`; checklists as bits `buyer_steps` / `seller_steps` (smallint 0–15), `buyer_confirmed_at` / `seller_confirmed_at`; `deadline_at`, `completed_at`, `overdue_at` (migration 00020, set once by the overdue job; partial index on `deadline_at` for open, unflagged orders). CHECKs: parties differ, a charge has all its fields, status matches the fee, confirmation only with all steps, completed only when both confirmed |
| `deal_threads` | `messaging` | One per auction and buyer (migration 00021, unique `deal_threads_auction_buyer_key`; `OpenThread` upserts on it): `auction_id`, `listing_id`, `seller_id`, `buyer_id` (CHECK they differ), `opened_at`, `closed_at` (read-only for the parties), `overdue_at`; indexes by seller, by buyer and by `opened_at` (admin list) |
| `messages` | `messaging` | `thread_id` → `deal_threads`, `author_id` → `users`, `author_role` enum `message_author_role` (`buyer`, `seller`, `moderator`), `body` (1–2000 characters, CHECK), `created_at`; index (`thread_id`, `created_at`, `id`) |
| `message_reports` | `messaging` | Key (`message_id`, `reporter_id`): one report per message and user (`ON CONFLICT DO NOTHING`), `reason` (1–500), `reported_at` |
| `event_log` | `admin` | Every published event (migration 00025): `id` identity (the page cursor), `name` (e.g. `auction.ended`, non-empty), `payload` jsonb (the event struct as `encoding/json` writes it), `logged_at`; written by the admin subscriber with `eventbus.Retry`, read newest first by `GET /api/admin/events`. Events carry user IDs, never emails or phones, so the log keeps nothing that deleting an account erases (migration 00026 removed the emails logged earlier). An audit trail, not a source of truth: an event lost by a crash is missing here too |
| `moderator_actions` | `messaging` | The audit trail of moderators' actions: `thread_id`, `moderator_id`, `action` enum `moderator_action_kind` (`warn`, `suspend`, `back_out`, `second_chance`, `extend_negotiation`, `close`), `target_user_id` (CHECK: exactly for warn, suspend, back_out), `note` (≤ 500), `until_at` (CHECK: exactly for suspend), `taken_at` |

Money is stored as integer minor units plus an ISO currency code (`EUR` default, `USD`, `MDL`): columns named `*_minor` (bigint) next to a `currency` column (enum `currency_code`); in Go, `money.Money` (`internal/platform/money`).

## 7. Frontend

Diagram: [`diagrams/architecture/frontend-architecture.puml`](diagrams/architecture/frontend-architecture.puml).

### 7.1 Stack and build

One SPA, `web/apps/auto` (`@bidding/auto`), in a plain pnpm workspace with two shared packages
([ADR 0011](adr/0011-market-app-postponed.md) keeps room for `apps/market` later). React 19 with **React Compiler** (Babel preset in
`vite.config.ts`, so components carry no `useMemo`/`useCallback` for speed), Vite 8, TypeScript,
Tailwind CSS v4 (tokens in `src/index.css`, from `docs/design.md`), React Router (routes in
`app/router.tsx`, every page `lazy`-loaded so each route is its own chunk), Redux Toolkit +
RTK Query, react-hook-form + zod, i18next. `pnpm run build` writes `dist/` (`index.html` plus
content-hashed `assets/*`). Mobile first: base classes are the 390 px phone, `md:` tablet,
`lg:` desktop.

### 7.2 Structure (Bulletproof React)

```
src/app/        router, routes/ (pages compose features), provider.tsx, store.ts, hooks/
src/features/   auth · search · auction · sell-car · activity · notifications · deals · account · admin · legal · how-it-works · health
                each: api/ components/ hooks/ types/ utils/
src/components/ src/hooks/ src/lib/ src/config/ src/locales/ …   shared
web/packages/api   @bidding/api — the base createApi
web/packages/ui    @bidding/ui  — shadcn/ui primitives copied by hand onto radix-ui
```

ESLint (`web/eslint.config.js`) enforces the direction **shared → features → app**: a feature
never imports another feature or `app/`, shared code and `packages/*` never import features; no
barrel files; kebab-case names. When a page needs two features, `app/` composes them: e.g.
`app/hooks/use-header-parts.tsx` joins the account link (auth) and the unread dot
(notifications) for every route. Endpoints that several features need live in shared `lib/`
(`rates-api.ts`, `watchlist-api.ts`), as does the live socket.

### 7.3 Server state: RTK Query

There is no hand-written client store for server data. `@bidding/api` defines one `createApi`
(`fetchBaseQuery`, `baseUrl: '/api'`, `credentials: 'include'` for the session cookie, the shared
`tagTypes`); each feature adds its endpoints with `injectEndpoints` in `features/<f>/api/`, with
its own hand-written TypeScript types (mirrors of `api/openapi.yaml`, no codegen) and cache tags.
Patterns used:
- **Tags** for refetching after writes (e.g. `placeBid` invalidates the auction and its bids,
  `submitListing` the listing).
- **Infinite queries** for paged lists (search results and the watchlist by page number,
  notifications by a `before` cursor), one cache entry per filter set.
- **Optimistic updates** in `onQueryStarted` with `updateQueryData` and `patch.undo()` on
  failure: checklist steps, notification switches, watch hearts.
- **The URL as state** where a page must be linkable: the auctions tab and filters
  (`features/search/utils/search-params.ts`), the activity tab (`?tab=`).
- Logout and account deletion call `resetApiState()`: the cache belonged to that user.

Forms keep their own state in react-hook-form with zod schemas that repeat the server's rules
(the server still validates; its `fields` errors are mapped back onto the inputs).

### 7.4 Real time

Sequence, from the bid to the page: [`diagrams/sequence/live-bid.puml`](diagrams/sequence/live-bid.puml).

`src/lib/live-socket.ts` keeps **one** `/ws` connection per tab (partysocket: reconnects with a
growing, jittered delay; subscriptions are sent again after every reconnect) and routes frames
by topic: `auction:<id>` and `thread:<id>` (ADR 0006). A query that needs live data subscribes
in its `onCacheEntryAdded` and folds each frame into its own cache entry with
`updateCachedData`: `getAuction` takes `auction_started` / `bid_placed` / `bid_retracted` / `auction_extended` / `auction_ended`
(the countdown is computed from `endsAt`, so an anti-sniping extension shows at once),
`getThread` appends messages (skipping ones already there). The subscription ends when the
cache entry is removed, i.e. when no component uses the query any more. Notifications are not
pushed yet: the header polls the unread count once a minute.

### 7.5 UI, copy and formatting

Primitives (`Button`, `Input`, `Sheet`, `Tabs`, `Dialog`, `Switch`, …) are shadcn/ui source copied
into `@bidding/ui` and restyled with the project tokens; app-specific pieces (`ListingCard`,
`BidSheet`, `BidPanel`, …) are built from them inside the owning feature or `src/components`.
All copy is in `src/locales/en.json`, read with `t()` (i18next; keys are typed from the file, so a
missing key fails the type check). Money and time use `Intl` (`src/lib/money.ts`: EUR + ≈ MDL
from BNM rates, ADR 0007; `src/lib/timer.ts`), with no date or number library.

### 7.6 Serving, routing on the server and SEO

Same origin everywhere, so the browser never makes a cross-origin call. In development the Vite
dev server serves the app and proxies `/api`, `/ws` and `/media` to the backend. In production
the Go binary serves the built app itself (`WEB_DIR`, `internal/platform/spa`;
[ADR 0013](adr/0013-spa-served-by-go-with-meta.md)): files from `dist/`, and `index.html` for every
other URL so client-side routes survive a reload. Without SSR, link previews and crawlers still
see each auction: for `/auctions/{id}` the handler writes the car's title, a one-line
description, the canonical URL and Open Graph tags (`og:image` = the main photo) into `<head>`
before sending `index.html` (an unknown auction is a 404 with `noindex`). `/sitemap.xml` lists the
static pages and every public auction; `/robots.txt` points at it and keeps crawlers out of
private pages. Absolute URLs come from `PUBLIC_URL`.

### 7.7 Testing

- **Unit and component tests** (Vitest, Testing Library, jsdom) next to the code; the API is
  mocked with MSW (`src/testing/mocks`), including the WebSocket (`ws.link`, `live.broadcast`).
- **Smoke e2e** (`e2e/`, Playwright, phone + desktop projects): the Vite dev server with `/api`
  mocked by `page.route`.
- **Full-stack e2e** (`e2e/stack/`, `playwright.stack.config.ts`, `make test-e2e-stack`): the
  built app served by the real backend (`WEB_DIR`) on Postgres (`bidding_e2e`) and Mailpit,
  at both viewports. One test walks the MVP loop: a seller signs up (codes from Mailpit's API and
  `GET /api/dev/sms/latest`), lists a car with VIN autofill and five generated photos, an admin
  (made with `POST /api/dev/users/admin`) approves it, `POST /api/dev/auctions/{id}/fast-forward`
  starts it, a buyer signs up and bids (BidSheet on the phone, BidPanel on the desktop), the next
  fast-forward ends it, and the buyer sees "Won" and the deal page while the seller sees "sold".
  It also checks the injected Open Graph tags. The `/api/dev/*` hooks are registered only outside
  production. Each simulated user sends its own `X-Forwarded-For` (believed from loopback,
  `TRUSTED_PROXIES`), so per-IP rate limits apply per user as they would in reality.

### 7.8 Pages

Header links: Auctions (`/`; results are its Results tab, not a separate link), How it works
(`/how-it-works`, `features/how-it-works`: short numbered steps for buyers and sellers). Any other
URL gets `app/routes/not-found.tsx` ("Page not found", route `*`) instead of the error boundary.

Auctions page (`app/routes/home.tsx`): the list tab and filters are read from and written to the
URL (`features/search/utils/search-params.ts`), so the URL is the only filter state. The search
feature's `searchListings` is an RTK Query **infinite query** (one cache entry per tab + filters,
pages of 24 appended by "Show more"). `GET /api/rates` is a shared endpoint in `src/lib/rates-api.ts`
(every price needs it, so it isn't owned by a feature); prices show EUR from the API and the lei
amount computed in the browser (ADR 0007). Region slugs and names are mirrored in
`src/config/regions.ts` from `backend/internal/vehicle/regions.go`.

Auction page (`app/routes/auction.tsx` → `features/auction`): `getAuction` (`GET /api/auctions/{id}`)
and `getBidHistory` (`GET …/bids`) are RTK Query queries; `placeBid` invalidates both. While the
page is open, `getAuction`'s `onCacheEntryAdded` subscribes to the `auction:<id>` topic of the
shared socket (`src/lib/live-socket.ts`: one `/ws` connection per tab on `partysocket`, which
reconnects with a growing, jittered delay; topics are subscribed again on every reopen) and folds
each message into the cache (`utils/live.ts`): `auction_started` opens the bidding, `bid_placed` raises the high bid and moves the end
(anti-sniping), `bid_retracted` only causes a refetch, `auction_extended` moves the end, `auction_ended` is final (later bid messages are
ignored). After a bid the history and the view are refetched for bidder numbers, counts and the
reserve. The countdown is computed from `endsAt` on one clock per page, so an extension shows at
once. Bid controls: phone `BidSheet` (fixed bar + bottom sheet: ±€100 stepper never below the
minimum, quick +€100/+€250/+€500), tablet/desktop `BidPanel` (sticky aside with an amount input).
Bids are in the listing's currency; displays are EUR + ≈ MDL.

Sell form (`app/routes/sell.tsx` → `features/sell-car`, behind `RequireAuth`): `/sell` for a new
listing and `/sell/:listingId` for a saved draft or rejected listing (one route with an optional
segment, so the page stays mounted when the first save changes the URL). Four steps, each its own
react-hook-form + zod form with the server's rules (`utils/form.ts`): Car (VIN Autofill via
`POST /api/listings/vin`), Price, Photos, Submit. The draft is created at the price step because
the API needs a price; photos upload to it as they are picked; every later Continue saves the
whole listing again (`PUT`), with the auction window proposed afresh (18:00 Chișinău time
tomorrow, `utils/schedule.ts`). The desktop preview reuses the shared `ListingCard`
(`src/components/listing-card.tsx`, moved out of `features/search` so both features can use it).

My activity, notifications, deals and account (all behind `RequireAuth`):
`/activity` (`features/activity`: `GET /api/me/bids`, `/api/me/cars`, `/api/me/watchlist`, Relist),
`/notifications` (`features/notifications`: a cursor-paged infinite query, mark read; the header's
dot polls `unreadCount` every minute through `app/hooks/use-header-parts.tsx`), `/deals/:auctionId`
(`features/deals`: the order or, before one exists, the deal; the thread's `getThread` query
subscribes to `thread:<id>` in `onCacheEntryAdded` and appends live messages, so `live-socket.ts`
now routes frames by `threadId` as well as `auctionId`) and `/account` (`features/account`:
`/api/me/*`; log out is passed in by the route from `features/auth`). The watch heart is shared:
`src/lib/watchlist-api.ts` + `src/hooks/use-watch-toggle.ts` (optimistic, reverted on error).

Moderation (`/admin`, `app/routes/admin.tsx` → `features/admin`, behind `RequireAuth` and
`RequireAdmin`, which sends other users to `/`; the account page links to it for admins): a dark
admin header and four line tabs kept in `?tab=` — To review, Finished auctions, Users, Event log.
Each tab is a master–detail layout (`components/master-detail.tsx`): on a phone the list, then the
detail with "Back to list"; from `md:` both side by side. Review approves (asking for a new start
when the proposed one has passed) or requests changes with reason chips joined into the existing
free-text reason. A deal shows its facts, reports, the conversation (reported messages outlined)
with a composer posting as Moderator, and the actions its auction state allows (`utils/actions.ts`)
through the existing `POST /api/admin/threads/{id}/actions`. Users and the event log are RTK Query
infinite queries ("Show more"). The moderator's conversation reuses `GET /api/threads/{id}` and its
live `thread:<id>` topic.

## 8. Cross-cutting concerns

- **Configuration:** environment variables only (`internal/platform/config`).
- **HTTP middleware** (`cmd/api/routes.go`, Decorator pattern; see `patterns.md`): chi
  `RequestID` → chi `ClientIPFromXFF(TRUSTED_PROXIES)` → `go-chi/httplog/v3` (request log, level
  by status, panic recovery) → `httpx.ExposeRequestID` → `httpx.SecurityHeaders` → `go-chi/cors`
  (only when `CORS_ALLOWED_ORIGINS` is set) → routes; chi `Timeout` per route group: 10 s (`apiTimeout`)
  on `/api`, the SPA, `/sitemap.xml` and `/robots.txt`; a longer one on photo uploads
  (`catalog.UploadTimeout`); none on `/media` and `/ws` (long-lived; see §4.1).
- **Client IP:** `X-Forwarded-For` is believed only for hops inside `TRUSTED_PROXIES` (Caddy's
  network in production, loopback by default); otherwise the TCP peer is the client.
  `r.RemoteAddr` is never rewritten (chi's deprecated `RealIP` is not used).
- **Security headers:** `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: strict-origin-when-cross-origin`, `Content-Security-Policy: frame-ancestors 'none'`.
- **CORS:** the SPA is same-origin (served by the backend, or through the Vite proxy in dev), so
  CORS is off by default. `CORS_ALLOWED_ORIGINS` lists extra origins (exact, no `*`, because the
  session cookie is sent); handled by `github.com/go-chi/cors`.
- **Logging:** `log/slog` (text in development, JSON in production); request lines from
  `go-chi/httplog/v3` (ECS field names, short in development) with `http.request.id`.
- **Errors:** wrapped with `fmt.Errorf("...: %w", err)`. Each module maps its domain errors to
  HTTP in one function (e.g. `user.Handler.writeError`); every error body is
  `{"error":{"code","message","fields?"}}` (`httpx.Error`), where `code` is stable for the frontend.
- **Photo privacy** (`internal/platform/imageproc`): phone photos carry the GPS position
  where they were taken (often the seller's home), the camera serial number and the time. The
  backend never stores an upload as sent: it decodes it, applies the EXIF orientation to the
  pixels and encodes it again (Go standard library, JPEG quality 90), so only pixels survive.
  The client's file name is never read; files get random keys. Re-encoding also removes any
  payload hidden in the file. At most `imageproc.MaxConcurrent` (2) images (listing and profile photos together) are decoded at once, and photos
  are limited to 30 MP and to `maxDecodedBytes` (90 MB) once decoded, read from the header
  before decoding (a 16-bit PNG takes 8 bytes per pixel, so a few-KB file can't make the server
  allocate hundreds of MB). Turning a JPEG upright copies its pixels once more, keeping the
  decoder's image type (YCbCr, greyscale, CMYK), so cleaning stays under about 180 MB per photo.
  Colour profiles are dropped too, so wide-gamut (Display P3) photos look slightly less
  saturated.
- **Security** (`internal/user`, `internal/platform/auth`):
  - *Passwords:* argon2id with the OWASP minimum (19 MiB, 2 iterations, 1 thread, 16-byte salt),
    stored as a PHC string so parameters can be raised later; compared in constant time. 12–128
    characters, no composition rules (NIST SP 800-63B).
  - *Sessions:* opaque 32-byte random token (no JWT) in the `session` cookie (`HttpOnly`,
    `Secure` in production only, `SameSite=Lax`, `Path=/`, 30 days, fixed). Only its SHA-256 is stored in
    `sessions`, so a database leak doesn't give working sessions. Logout deletes the row; a
    suspension or a password reset deletes all of a user's rows, a password change all but the
    current one. My account lists the devices and can sign each one out.
  - *Authentication / authorization:* `user.Handler.RequireAuth` resolves the cookie and puts an
    `auth.Identity` (user ID, role) in the request context; `auth.RequireRole(...)` gives 401
    without it and 403 with the wrong role. Roles: `user`, `admin` (admins are promoted in SQL;
    in development also with `POST /api/dev/users/admin`).
  - *Account enumeration:* login answers the same 401 for an unknown email and a wrong password,
    and checks a dummy hash for unknown emails so timing matches. Register does reveal a taken
    email (409); the register rate limit bounds how fast that can be probed.
  - *CSRF:* the cookie is `SameSite=Lax` (not sent on cross-site POSTs) and `/api/auth` accepts
    only `application/json` bodies (chi `AllowContentType`), which a cross-site form can't send;
    no CORS origins are allowed by default.
  - *Rate limiting:* `httpx.LimitByClientIP` (`go-chi/httprate`, in memory, keyed by chi's
    client IP, IPv6 grouped by /64) and `auth.LimitByUser` (same, keyed by the session's user
    ID, after `RequireAuth`): register 5/hour, login 10/minute per IP; sending an email code
    10/hour per IP and 3/10 minutes per user; sending an SMS code 10/hour per IP and 3/day per
    user (SMS costs money and can spam a phone); checking a code 30/10 minutes per IP and 10/10
    minutes per user. 429 with `Retry-After`. Placing a bid: 20/minute per user
    (`bidUserLimit`); retracting one: 5/minute per user (`retractUserLimit`). Also per user:
    30 VIN lookups/hour, 100 listing photos/hour, 20 profile photos/hour, 30 deal messages/minute,
    5 password checks (change, account deletion)/15 minutes. Password reset has no session, so it
    is limited per email (3 codes/10 minutes, 10 guesses/10 minutes) as well as per IP. New
    WebSockets: 300/minute per IP.
  - *Verification codes:* 6 digits from `crypto/rand`, valid 15 minutes, 5 attempts per code
    (spent atomically in one `UPDATE`), stored as SHA-256 of user ID + channel + code and
    compared in constant time. The hash alone wouldn't resist an offline guess of 10^6 values;
    the expiry, attempt cap and rate limits are the protection. Wrong, expired and used-up codes
    get the same answer (`invalid_code`). A phone number already verified on another account is
    refused before any SMS is sent (`phone_taken`, 409); the unique index catches a race.
  - *Request bodies:* one JSON object, unknown fields rejected, at most 1 MiB (`httpx.DecodeJSON`).
- **Concurrency** ([ADR 0005](adr/0005-bid-concurrency-row-lock.md); diagrams:
  [`sequence/place-bid.puml`](diagrams/sequence/place-bid.puml),
  [`activity/place-bid.puml`](diagrams/activity/place-bid.puml),
  [`sequence/auction-ends.puml`](diagrams/sequence/auction-ends.puml)): one auction is changed by
  one transaction at a time. Every change of an auction locks its row first
  (`SELECT … FOR UPDATE` in `GetAuctionForUpdate`, `auction.PostgresRepository.Change`): the
  start and end (scheduler, `Service.Advance`), a bid with its anti-sniping extension
  (`AcceptBid`), a buy-now and a bid retraction (`AcceptRetraction`).
  - *What the lock covers:* inside it, the time is taken (`at`, so the order of bids and the
    end is the order of the lock), the bids are read, the validation chain decides on the
    current high bid, and the bid, its `bid_commands` entry and the auction row are written,
    then committed together. Events are published only after the commit.
  - *What it means:* two bids for the same amount can't both win, because the second sees the
    first. A bid and the end can't overlap: a bid 1 s before the end that holds the lock
    extends the auction before the end looks at it ([ADR 0003](adr/0003-auction-scheduler.md)).
    A rejected bid rolls back everything, including the extension.
  - *Cost:* bids on one auction wait in line, which is a few milliseconds each
    (`BenchmarkPlaceBid`, one bid at a time through `Service.Execute`, database on the same laptop:
    median 1.2 ms, 95th percentile 1.7 ms, without HTTP or competing bids). Bids on
    different auctions don't wait for each other. Requests wait for the lock up to the API's
    10 s timeout (`apiTimeout`), which cancels the query. The per-user limit (20 bids/minute)
    keeps one client from queueing many bids.
  - *Proved by tests:* `TestBidAndEndAreSerialized` (auction), `TestConcurrentBidsAreSerialized`
    and `TestFiftyConcurrentBidsStayConsistent` (bidding: 50 bids at once; in log order every
    accepted bid beats the previous one by the increment, and the bids, the log, the replay
    and the final high bid agree). The last two fail when `FOR UPDATE` is removed.
  - *Reads* (`GET …/bids`, search) don't lock: they can be a moment old, never inconsistent.
  - *Module boundary exception:* modules normally talk through the event bus, which delivers
    after the fact (asynchronous, at most once). A bid can't wait for that: its checks and the
    anti-sniping rule must see the auction as it is under the lock. So `bidding` calls
    `auction` synchronously, through ports that `bidding` defines (`bidding.Auctions`, which
    `auction.Service` implements) and that `auction` defines (`auction.Outcomes`, implemented by
    `bidding.PostgresRepository`), and runs inside the auction's transaction. `bidding` also reads the
    listing's start price and category path in that transaction (`GetBidContext`). This is
    the only place where two modules write in one transaction during a bid; §3.1 lists all
    synchronous calls between modules. Everything that reacts to
    a bid (notifications, the ws hub, search) still uses `BidPlaced` on the bus ([ADR 0005](adr/0005-bid-concurrency-row-lock.md)).
- **Time:** auction deadlines are UTC `timestamptz`; the default start hour is Chisinau local
  time (`time/tzdata` is embedded, so the distroless image needs no zoneinfo). The scheduler
  arms timers from the database, so a restart loses nothing.
- **i18n:** all UI strings in `web/apps/auto/src/locales/en.json`, read through `t()` from
  `src/lib/i18n.ts` (i18next, set up synchronously; keys typed from `en.json` in
  `src/types/i18next.d.ts`; `{{name}}` placeholders). Money and timer text: `src/lib/money.ts`,
  `src/lib/timer.ts` (`Intl`, auction times in `Europe/Chisinau`).
- **CI:** `.github/workflows/ci.yml` — go vet + go test -race (with Postgres), web lint + test.

## 9. Deployment

**Deployment-ready, not deployed** ([ADR 0015](adr/0015-production-setup-run-locally.md)). The
production setup is in the repository and runs on one machine with `make prod-up`
(`http://localhost`), but there is no live server, no public domain, no TLS certificate and no
backups. Diagram: [`diagrams/architecture/deployment.puml`](diagrams/architecture/deployment.puml).

### 9.1 Environments

| | Development (`docker-compose.yml`, `make dev`) | Production build (`docker-compose.prod.yml`, `make prod-up`) |
|---|---|---|
| Web app | Vite dev server (hot reload), proxies `/api`, `/ws`, `/media` | Built SPA inside the backend image (`WEB_DIR=/web`), meta tags per auction (§7.6, ADR 0013) |
| Backend image | `backend/Dockerfile` (`/api` + `/seed`) | `deploy/Dockerfile` (`/api` + `/migrate`, no seed) |
| Entry point | `localhost:5173` (Vite), backend also on `localhost:8080` | Caddy on `localhost:80` (`HTTP_PORT`); the backend has no published port |
| `APP_ENV` | `development`: text logs, cookie without `Secure`, `/api/dev/*` hooks | `production`: JSON logs, `Secure` cookie, no dev hooks, `PUBLIC_URL` required |
| Migrations | `make migrate` (goose CLI) | one-shot `migrate` container (`cmd/migrate`, migrations embedded with `go:embed`) before the backend starts |
| Email | Mailpit (`localhost:8025`) | Mailpit (`localhost:8026`) standing in for an SMTP relay |
| Extras | Adminer | none |

### 9.2 Production topology

- **Caddy** (`caddy:2.11.9`, `deploy/Caddyfile`) is the only published port. It forwards every
  path to the backend (`reverse_proxy backend:8080`; WebSocket upgrades on `/ws` pass through) and
  compresses responses. It listens on plain HTTP (`auto_https off`); a real deployment puts the
  domain in place of `:80` and Caddy obtains and renews the Let's Encrypt certificate itself.
- **Backend** (`deploy/Dockerfile`): stage 1 builds the SPA with Node and pnpm from
  `pnpm-lock.yaml` (`--frozen-lockfile`), stage 2 compiles static Go binaries
  (`CGO_ENABLED=0`, `-mod=readonly`), stage 3 is `gcr.io/distroless/static-debian13:nonroot`
  (no shell, no package manager, non-root).
- **Networks:** `edge` (Caddy ↔ backend, fixed subnet `172.30.10.0/24`, which is the
  backend's `TRUSTED_PROXIES`, so only Caddy's `X-Forwarded-For` is believed and per-IP rate limits
  can't be dodged with a forged header); `data` (`internal`: backend ↔ Postgres and Mailpit, no
  internet access). The backend reaches BNM through `edge`.
- **State:** the `pgdata` volume (Postgres) and the `media` volume (uploaded photos, §6). Both
  would need backups in a live deployment (not done).
- **Going live** is configuration only: DNS for `auto.bidding.md`, the domain in the Caddyfile,
  `PUBLIC_URL=https://auto.bidding.md`, passwords from secrets, a real SMTP relay, backups.

Uploaded photos live on the backend's disk (`MEDIA_DIR`, the named volume `media` mounted at
`/data/media`, owned by the image's non-root user) and are served by the backend at `/media/*`.

### 9.3 Scalability path

Today one backend instance runs everything: the event bus is in-process, photos are on local
disk, rate limits and WebSocket subscriptions are in memory; bids are serialised per auction by
a row lock (ADR 0005). No load test has been run yet. The steps below are **planned**, in the
order they would be needed:

1. **Vertical scaling and the database:** a bigger VM; Postgres on its own host or managed, with
   backups and a read replica for search (the read side is already separate, ADR 0001).
2. **Shared state, then several backend instances:** photos to S3-compatible storage behind the
   same `Storage` interface; rate limits and WebSocket fan-out moved out of memory. Caddy
   load-balances several backend containers (`reverse_proxy` with more upstreams). The
   scheduler's transitions are already safe on several instances (`Advance` locks the auction row
   and re-checks its state, ADR 0003), but every instance would sweep; a leader lock avoids the
   duplicate work.
3. **NATS instead of the in-process bus:** `eventbus.Bus` is an interface; a NATS implementation
   lets every instance receive every event (WebSocket pushes, notifications) and makes events
   durable (JetStream) instead of lost on a crash.
4. **Splitting modules into services:** events and small interfaces already separate the modules'
   code, but not their data. A module that moves out (`notification` is the easiest; `auction` and
   `bidding` only together) loses its foreign keys, and its reads of other modules' tables become
   API calls or copies kept up to date by events ([ADR 0017](adr/0017-shared-database-and-transactions.md)).
5. **The market app:** `web/apps/market` ([ADR 0011](adr/0011-market-app-postponed.md)) is built like `apps/auto` and served for
   `bidding.md` by the same Caddy (one site block per domain), against the same API.
