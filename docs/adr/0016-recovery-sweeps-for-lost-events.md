# 0016 — Work of lost events is found in the database and redone

- **Status:** Accepted
- **Date:** 2026-12-16

## Context

Modules react to each other through the in-process event bus, which delivers **at most once**: an
event still queued when the process dies, or whose handler fails for longer than
`eventbus.Retry` waits (about 4 s), is gone. For a notification that is acceptable. Two events
start work that the sale can't continue without:

- `ListingApproved` → `auction` creates the auction. Without it the listing stays approved, is
  shown as upcoming forever and nobody can bid.
- `AuctionWon` → `checkout` creates the order. Without it the buyer can't pay the fee and neither
  party sees the other's contact.

Both leave a visible trace in Postgres, because the publisher commits its state first: an approved
listing without an auction, and an auction in `awaiting_completion` without an order.

## Decision

Look for those traces regularly and do the missing work. Events stay the normal, immediate path.

- **Missing auctions:** the scheduler's sweep (every 30 s) first calls
  `auction.Service.CreateMissing`, one `INSERT … SELECT` of the approved listings without an
  auction. If the confirmed start has passed, the auction starts now and keeps its length, so the
  seller still gets the full time.
- **Missing orders:** `checkout.RecoveryJob` (every minute) asks `auction.Service.Won` for the won
  auctions and compares them with its own orders. Each module reads only its own tables. An order
  still held by a previous buyer, whose `BuyerBackedOut` was lost too, is cancelled first. The new
  order's 7 days run from the recovery.
- **Then the win is announced again**, once, with `auction.Service.AnnounceWon`, so messaging opens
  the deal thread and notification tells both parties. It publishes under the auction's row lock
  and only if the deal is still open, so a moderator closing it at that moment is always
  announced after it.
- Work counts as lost only after `RecoveryGrace` (2 minutes), so a sweep doesn't race an event that
  is on its way. A race would do no harm: both inserts have `ON CONFLICT DO NOTHING`.

Each recovery is logged as a warning, since it means that an event was lost.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **Sweeps over the database** (chosen) | Small; also repairs rows lost before this change; nothing changes for publishers | One sweep per kind of work; up to about 3 minutes late |
| Transactional outbox (events written in the publisher's transaction, delivered from the table) | No event is ever lost, for every subscriber | Every publisher changes, every subscriber must be idempotent, and the table needs a dispatcher and a cleanup. The right step if the number of critical events grows |
| Create the auction in the approval transaction, the order in the one that ends the auction | Nothing to recover | `catalog` would have to know `auction`, and `auction` `checkout`: the coupling the events avoid |
| A durable broker (NATS JetStream) | Redelivery built in | One more service to run for one process; publishing after the commit can still be lost in a crash between the two |

## Consequences

- At-most-once delivery no longer loses a sale. Subscribers of these two events must stay idempotent.
- If only the order was lost, both parties get the "won" notification twice. Accepted.
- **Not recovered:** every other event. In particular a lost `ReserveNotMet` leaves a negotiation
  without its message thread, and a lost `AuctionUnsold` leaves an order open on a closed deal
  (the sale itself is still refused, because `auction.Service.Sell` checks the auction's state).
- Several backend instances would sweep in parallel. The orders and auctions stay correct (unique
  indexes), but a win could be announced twice.
