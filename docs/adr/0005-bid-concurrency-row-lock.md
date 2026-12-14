# 0005 — Concurrent bids: a row lock on the auction

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

Many people bid on the same car in its last minutes, and their requests run at the same time
on different connections. Each bid is checked against the auction's current state: it must beat
the high bid by the increment, the auction must still be open, and a bid in the last 2 minutes
moves the end (anti-sniping, [ADR 0003](0003-auction-scheduler.md)). The end timer and
retractions change the same state. If two of these read the state before either writes, both
decide on a stale view. Two €5,100 bids would then both be accepted, or a bid would land after
the auction ended. Bids are money promises, so this must never happen. The system is one Go
process with one Postgres database (the modular monolith), auctions are independent of each
other, and the MVP is due on 31 December.

## Decision

Every change of an auction runs in one Postgres transaction that first locks the auction's row
with `SELECT … FOR UPDATE` (`GetAuctionForUpdate`, used by `auction.PostgresRepository.Change`).
Starting and ending (the scheduler), a bid with its anti-sniping extension (`AcceptBid`), a
buy-now and a bid retraction (`AcceptRetraction`) all take this lock. While holding it, the transaction
takes the time, reads the bids, runs the validation chain and writes the bid, its command log
entry and the auction. It commits once, and events are published after the commit. Other
changes of the same auction wait for the lock; changes of other auctions don't.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Row lock, `SELECT … FOR UPDATE` (chosen) | Correct by construction: the second bid sees the first. No retries. Plain SQL, one place in the code. Works across processes, since the database holds the lock | Bids on one auction queue (a few ms each); a slow transaction holds up others on that auction; a deadlock is possible if a transaction ever locks two auctions (none does) |
| Optimistic locking (a `version` column, `UPDATE … WHERE version = $n`, retry on conflict) | No waiting while reading; good when conflicts are rare | Conflicts are the normal case in a bidding war: the losers retry, re-read and re-check, often several times. The bid's time and the anti-sniping decision are only final after a successful write. Every writer, the scheduler included, needs the retry loop |
| `SERIALIZABLE` isolation | The database finds conflicts itself | Same retry loop as optimistic locking, with failures that are harder to predict; all queries in the transaction pay for it |
| One actor (goroutine) per auction, bids sent over a channel | Fast, no database lock; a natural fit for Go | State lives in one process's memory: it breaks with a second instance, needs recovery after a crash, and the database still needs its own guard. More code (a registry of actors, their lifecycle) for the same result |
| Postgres advisory lock per auction | No row needed | Lives outside the data it protects; easy to forget in one code path; the row lock already exists |

## Consequences

- One rule for everything that changes an auction: take the lock through
  `Repository.Change` (`AcceptBid`, `AcceptRetraction`, `BuyNow`, `Advance`). New writers must use it.
  The tests prove it: `TestConcurrentBidsAreSerialized` and
  `TestFiftyConcurrentBidsStayConsistent` fail when `FOR UPDATE` is removed.
- Throughput per auction is one bid per transaction. That's hundreds per second, far above
  what people type. The per-user rate limit (20/minute) keeps one client from flooding the
  queue, and the API timeout (10 s) bounds the wait.
- Work inside the lock must stay short: no network calls and no emails. Events go out after
  the commit.
- **An exception to "modules talk through the event bus".** The bus delivers after the fact,
  asynchronously and at most once, so a bid can't use it: its checks need the auction as it is
  under the lock. `bidding` therefore calls `auction` synchronously and runs inside its
  transaction. Each side depends only on a port it can name: `bidding.Auctions` (implemented
  by `auction.Service`: `AcceptBid`, `AcceptRetraction`) and `auction.Outcomes` (implemented by
  `bidding.PostgresRepository`: the high bid at the end). `main` wires them. `bidding` also reads the
  listing's start price and category path in that transaction (`GetBidContext`), so the
  listing can't change between the check and the bid. When this was decided it was the only
  synchronous path between modules; checkout, messaging, vehicle and admin have since added
  others of the same kind, a port owned by the caller (list in `architecture.md` §8). Reactions to bids (notifications, the ws hub, search) still go through
  `BidPlaced` on the bus. If the modules ever become separate services, this is the seam that
  needs an API or the per-auction actor from the alternatives.
- Revisit if one auction ever needs more than the database can serialize (not expected for car
  auctions), or if auctions move to a separate service. Per-auction actors in front of the same
  lock would then be the next step.
