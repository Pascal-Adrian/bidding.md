# 0003 — Auction scheduler: database sweep + per-auction timers; anti-sniping under the row lock

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

Auctions have to start at `starts_at` and end at `ends_at`. Bids in the last 2 minutes move
`ends_at` by 2 minutes (anti-sniping). The availability scenario in §2 calls an auction that
ends late or wrongly a costly failure. Constraints:

- One backend process (modular monolith), no job queue or cron service. The dependency policy
  leaves the standard library (`time.Ticker`, `time.AfterFunc`).
- The server restarts (deploys, crashes), so a deadline must not be held only in memory.
- The event catalog first planned that `auction` would extend the end when it received
  `BidPlaced`. Bus delivery is asynchronous. A bid at T−1 s could be handled after the end
  timer fired at T. The auction would then end under a valid last-second bid, and anti-sniping
  exists to prevent exactly that.
- The auction window comes from the seller and the admin confirms it on approval (catalog,
  `listings.auction_starts_at/ends_at`). The default is 18:00 Chisinau time the next day,
  for 7 days.

## Decision

**Scheduler** (`internal/auction/scheduler.go`): a `time.Ticker` asks Postgres every 30 s for
auctions due before the next sweep (`ListAuctionsDue`, on the two partial indexes of migration
00011) and arms one `time.AfterFunc` per auction at its exact deadline. When it fires it calls
`Service.Advance`. Advance locks the row, starts or ends (and settles) the auction if the
deadline has come, and returns the next deadline, which is armed right away. Calling Advance
early or twice changes nothing. A stale timer (one armed before an extension moved the end)
therefore only re-arms for the new end. A failed Advance isn't retried by the timer: the
auction is still due, so the next sweep picks it up. Shutdown stops the timers and waits for an
Advance in progress before the bus drains and the pool closes.

**Anti-sniping is synchronous**: bidding places a bid through `Service.AcceptBid`. AcceptBid
locks the auction row (`SELECT … FOR UPDATE`), takes the bid's time *after* the lock, runs
`Auction.OnBid` (refused once `EndsAt` has passed; extends for a bid in the last 2 minutes) and
stores the bid in the same transaction (`PlaceFunc`). Advance takes the same lock, so the bid
and the end run one after the other: if the bid locks first, the end sees the moved `EndsAt`;
if the end locks first, the bid finds the auction ended. `BidPlaced` stays an event for the ws
hub and audit, not for anti-sniping. The high bid is read while the lock is held (`Outcomes`
port, implemented by `bidding.PostgresRepository`), so no bid can slip in between the read and
the end.

**Reserve**: `End` decides whether the reserve was met (it asks the listing's `Details.Terms`, met
whenever there is no reserve), and `Settle` follows right after, in the same transaction. The
reserve amount is read from `listings.reserve_minor` together with the locked row and never
leaves the module; events carry only `ReserveMet`.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Sweep + per-auction `AfterFunc`, re-armed from Advance (chosen) | Exact deadlines; survives restarts (the database is the truth); a stale timer is harmless | Two mechanisms to understand; a few timers in memory (one per auction coming due or running) |
| Only a `Ticker` polling every second | One mechanism, very simple | Up to 1 s late; a query every second even with no auctions |
| Only timers, armed at startup and on create | No polling | A lost or never-armed timer (missed event, failed call) is never retried; extensions need extra wiring |
| Extension in a `BidPlaced` subscriber (first plan) | Bidding and auction stay fully decoupled | A race: the end can run before the event is handled and close the auction under a last-second bid |
| Fake clock interface (`Clock`) for tests | Works on older Go | `testing/synctest` (stable since Go 1.25) gives a fake clock to the real `time` package with no extra code or dependency |

## Consequences

- Bidding imports `auction` to call `AcceptBid`, a direct call from one module to another
  instead of an event. It goes through one exported method and an opaque transaction (`uow.Tx`), no internals. The
  dependency points one way only (auction knows nothing about bidding; `Outcomes` is its port).
- A start less than one sweep away when the auction is created (an admin setting a start a few
  seconds ahead) can begin up to 30 s late. Real starts are hours ahead, so this is accepted.
- With several backend instances the row lock still keeps transitions correct (the second
  Advance changes nothing), but each instance would run timers. Revisit with leader election or
  NATS when the backend scales out.
- Tests: `scheduler_test.go` runs the scheduler in `synctest` bubbles (exact start, end and
  extended end, catch-up after downtime, retry after an error, stop). `service_test.go` proves
  the bid/end serialization on two Postgres connections.
