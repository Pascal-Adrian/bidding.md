# 0019 — A buyer who backs out is banned from bidding

- **Status:** Accepted
- **Date:** 2026-12-16

## Context

The business rule is that buyers who back out get banned. [ADR 0009](0009-deals-after-bidding.md) and
[ADR 0010](0010-deal-messaging.md) left it as a follow-up, with a `user` subscriber to
`BuyerBackedOut` in mind. Until now such a buyer could bid on the next auction at once.

Two questions had to be answered: what the ban forbids, and where it is checked. The event bus
delivers at most once ([ADR 0016](0016-recovery-sweeps-for-lost-events.md)), so a ban that depends on an
event can be missed.

## Decision

- **The ban is on bidding and buying**, for good, from the first back-out, whoever recorded it (the
  buyer or a moderator). The account still works: the person can sell, read their deals and write in
  their threads. To lock someone out completely a moderator suspends them.
- **It is a link of the validation chain**: `bidding.NotBackedOut`, right after `BidderVerified`, in both
  `DefaultChain` and `BuyNowChain`. The answer is 403 `bidding_banned`.
- **There is no second copy of the fact.** `auction` already stores each back-out in
  `auction_backouts`, in the transaction of the transition. `LockBidder` reads it in the bid's own
  transaction, so the ban holds from the moment the back-out commits. Migration 00031 adds the index.
- A banned bidder is also skipped when a second-chance offer looks for the next bid (`GetNextBid`).

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **A chain handler that reads `auction_backouts`** (chosen) | Can't be missed; nothing to keep in step; one more handler and no change to the others | `bidding` reads a table of `auction` (allowed, ADR 0017); the ban can only be lifted in the database |
| `user` subscribes to `BuyerBackedOut` and sets a flag | Looser coupling; a moderator could clear the flag | A lost event means no ban, so it would need its own recovery sweep |
| Suspend the account for good | Uses what exists | The person could no longer log in to finish their other deals or sell |
| Let moderators decide case by case | Flexible | Not the rule; easy to forget |

## Consequences

- A standing bid made before the back-out stays valid. If it wins, the deal goes on as usual, and a
  moderator can close it.
- **A back-out recorded by mistake bans the buyer**, and no screen lifts it: an operator deletes the
  row in `auction_backouts`. Revisit if this happens in practice.
