# 0010 — Deal messaging and moderator actions

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

After an auction ends with a buyer or in a negotiation, the buyer and the seller need to talk:
to agree on a price, arrange the viewing and the handover. The MVP scope asks for a private
thread per deal, reports on messages, and moderators who can read every thread and act on the
deal: warn or suspend a user, mark the buyer as backed out, offer the car to the next bidder,
extend a negotiation, close the deal. Deals not completed within 7 days must be flagged.

Some questions were not settled by the scope:
- After a back-out the car can go to a second-chance buyer. Who reads which conversation?
- The user module had no sanctions at all.
- [ADR 0009](0009-deals-after-bidding.md) had added moderator endpoints under
  `/api/admin/auctions/{id}/…`, which leave no record of who did what or why.
- A sale that falls through without anyone to blame (both sides agree to cancel) had no way
  out of AwaitingCompletion except a back-out.

The forces are:
- *Privacy*: a buyer must never read another buyer's messages.
- *Accountability*: every moderator action is recorded with its author and reason, and both
  parties see it.
- *One source of rules*: deal changes go through the auction State machine (the State
  pattern), never around it.
- *Module boundaries*: messaging may not import other modules' internals.

## Decision

- **One thread per auction and buyer** (`deal_threads`, unique on both):
  - Opened from `ReserveNotMet` (seller and high bidder) and `AuctionWon`. An accepted
    negotiation publishes `AuctionWon` for the same buyer and keeps the same thread.
  - A second-chance buyer gets a new thread with the seller.
  - The backed-out buyer's thread is closed (read-only for the parties) on `BuyerBackedOut`;
    every thread of the auction is closed on `AuctionUnsold`.
  - Messages are stored in Postgres and pushed over the existing WebSocket hub to
    `thread:<id>`.
- **Access:** the thread's buyer and seller, and admins acting as moderators. Anyone else gets
  403. The same rule decides who may subscribe to the thread's WebSocket topic. For that, the
  hub's `AllowTopic` now receives the upgrade request's context, filled by
  `user.Handler.OptionalAuth` on `GET /ws`.
- **Reports:** one per message and reporting party, never on your own message. Moderators see
  the counts and filter threads with reports.
- **Moderator actions:** one endpoint, `POST /api/admin/threads/{id}/actions`. The old
  `/api/admin/auctions/*` routes are removed, so no action can bypass the record. Each action:
  1. is carried out through a port: `Deals` (`*auction.Service`) for back out, second chance,
     extend negotiation and close; `Accounts` (`*user.Service`) for suspend;
  2. is recorded in `moderator_actions`;
  3. is posted in the thread as a Moderator note;
  4. is published as `ModeratorActionTaken`.

  If the State machine refuses the transition, nothing is recorded.
- **Sanctions:**
  - Suspend is enforced. `users.suspended_until` is set for 1–30 days, every session is
    deleted, and login answers `account_suspended`, but only after a correct password, so the
    answer doesn't tell strangers who is suspended. Without a session the user can neither bid
    nor post.
  - Warn is recorded and posted only.
  - Buyers who back out are banned from bidding by
    [ADR 0019](0019-buyers-who-back-out-are-banned-from-bidding.md), added later.
- **Close:** the moderator may also close from AwaitingCompletion (→ Unsold, reason
  `closed`); checkout cancels the open order on `AuctionUnsold`. **Extend:** a negotiation's
  deadline moves later by up to 7 days per action (`NegotiationExtended`).
- **Overdue:** checkout owns the order and its deadline, so checkout's `OverdueJob` flags an
  order still open at its deadline. It sets `overdue_at` once, in the same UPDATE that finds
  the order, and publishes `DealOverdue`. Messaging flags the thread.

## Alternatives

- *One thread per auction, shared by every buyer:* simpler, but a second-chance buyer would
  read what the seller and the previous buyer said. That leaks private details and is unfair to
  both buyers.
- *Keep `/api/admin/auctions/*` beside the thread actions:* actions through the old routes
  would leave no record and no note. Two ways to do the same thing.
- *Record warn and suspend only, enforce later:* a "suspension" that changes nothing would
  mislead moderators.
- *An overdue job in messaging:* messaging doesn't know when a deal is complete (checkout
  does), so it would need checkout's data or a second copy of the deadline.
- *Check WebSocket topics at connect time only:* the hub would need to know about users and
  threads. Checking per subscribe, through `AllowTopic` with the request's identity, keeps the
  hub generic.

## Consequences

- Messaging depends on two small ports, `Deals` and `Accounts`, which `*auction.Service` and
  `*user.Service` satisfy directly. It imports only the event types of auction and checkout
  (and auction's exported errors, to map them to HTTP).
- The auction's moderator operations now return only an error: messaging shows the thread, not
  the auction.
- A subscription to a thread is checked when it is made and again at every ping (30 s, amended
  2026-12-13 to match the hub): a socket whose session has ended is closed, and a topic the
  caller may no longer read is dropped.
- Not done yet: notifications (email or in-app) for new messages, reports and actions.
  The messaging and moderation screens are built (`features/deals`, `features/admin`).
