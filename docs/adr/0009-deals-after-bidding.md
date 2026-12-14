# 0009 — Deals after bidding: negotiation, back-outs and second-chance offers

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

The State pattern already had the states for what happens when an auction doesn't end in a
clean sale (`auction/state.go`):
- **Negotiation:** the reserve was not met, and only the high bidder may negotiate.
- **BuyerBackedOut:** the winner didn't complete the purchase.
- **SecondChanceOffer:** the car is offered to the next bidder.

Nothing drove these states: there were no endpoints, deadlines or rules about who may act.
The lifecycle in CLAUDE.md also sent Negotiation and SecondChanceOffer straight to Sold.
Checkout ([ADR 0008](0008-checkout-fee-gates-contacts-both-confirm.md)) only starts on
`AuctionWon`, and sells from AwaitingCompletion once both parties confirm. A deal agreed in a
negotiation would therefore have been "sold" with no fee, no contacts and no checklist.

The forces are:
- *Correctness*: one path to Sold, so every sale is confirmed by both parties.
- *Liveness*: no deal can wait forever.
- *Fairness*: a buyer who backed out must not get the car offered again.
- *Simplicity*: the frontend is still to come, so there should be one flow per deal type.

## Decision

- **Negotiation (reserve not met), open 72 h from the end:**
  - The seller or the high bidder makes an offer of at least the high bid.
  - There is one standing offer, and either side may replace it (a counter-offer).
  - The other side accepts the offer. Without any offer, the seller may accept the high bid.
  - Either side may decline. Declining, or the deadline passing, makes the auction Unsold.
- **Accepting goes to AwaitingCompletion, not Sold.** This applies to an agreed negotiation and
  to an accepted second-chance offer.
  - The auction records `AuctionWon` with the buyer and the agreed price, so checkout runs as
    for any win.
  - The lifecycle becomes: Negotiation → AwaitingCompletion | Unsold, and SecondChanceOffer →
    AwaitingCompletion | Unsold.
- **Back-out:**
  - A moderator marks it (from the deal thread since ADR 0010), or the buyer withdraws
    from their order (`POST /api/orders/{id}/back-out`).
  - It is recorded in `auction_backouts` in the same transaction.
  - `BuyerBackedOut` makes checkout cancel the order: contacts hidden again, fee kept.
  - The buyer is banned from bidding ([ADR 0019](0019-buyers-who-back-out-are-banned-from-bidding.md), added later).
- **Second-chance offer:**
  - A moderator sends it.
  - The auction picks the best standing bid from a bidder who hasn't backed out of this
    auction (`Outcomes.NextBid`, under the row lock), at that bid.
  - The offer is open 48 h. At or above the hidden reserve (or without one) only that bidder
    may accept or decline: the seller is bound, as in a no-reserve auction. Below the reserve
    (the next bid is lower than what the seller agreed to) the seller must accept too, in
    either order, and either may decline (amended 2026-12-09, migration 00022: the first
    acceptance is stored like a negotiation's standing offer, `SecondChanceAccepted`).
    Declining, or the deadline passing, makes the auction Unsold.
  - With nobody left, the moderator marks the auction Unsold.
- **Deadlines:** one `auctions.deadline_at` column, set exactly in the two deal states. The
  existing scheduler sweeps it with the start and end deadlines and calls `Expire`. The
  deadline is also enforced by the states themselves (amended 2026-12-09): from it on, the
  parties' offer, accept and decline are refused (`ErrDealExpired`), so a deal can't be
  accepted in the gap before the scheduler's next run. A moderator's extension counts from the
  later of the deadline and now.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **Accepting → AwaitingCompletion, checkout for every deal** (chosen) | One path to Sold; fee, contacts and checklist for every buyer; a second-chance buyer can back out too | The lifecycle in CLAUDE.md changed; `AuctionWon` now also comes from these two states |
| Accepting → Sold directly (as first documented) | Matches the original diagram | The car is "sold" before the handover; checkout would need a second entry event and could not call Sell; a buyer could not be marked as backed out |
| Seller decides only (accept the high bid or not) | Simplest negotiation | No counter-offers; the usual Cars & Bids-style back-and-forth isn't possible |
| No deadline on deals | No scheduler work | Abandoned negotiations stay open forever |
| Declined second chance → the next bidder automatically | Fewer moderator steps; more chances to sell | A new loop in the lifecycle (SecondChanceOffer → SecondChanceOffer) and offers no moderator looked at; the MVP keeps the documented decline → Unsold, and the seller can relist |
| Second-chance offer below the reserve: refuse it | Simple | Loses a sale the seller may well want; asking the seller keeps the choice with them |
| Second-chance offer below the reserve: a separate seller-approval state before the bidder sees it | The bidder only sees offers the seller approved | A thirteenth state and twice the waiting time (the 48 h would run twice); accepting in either order inside one window is enough |
| Exclusion list in `Details` (a slice) | No new table | `Details` stops being comparable (`==` is used to detect changes); history of back-outs belongs in rows anyway |

## Consequences

- `auction.Service` has deal operations and an HTTP handler. The checkout facade calls
  `BuyerBackOut`, and checkout subscribes to `BuyerBackedOut`.
- Orders gain a `cancelled` status. The unique key on `orders.auction_id` becomes a partial
  unique index (not cancelled), so a second-chance buyer gets a new order (migration 00018).
- The 72 h and 48 h windows are constants (`NegotiationWindow`, `SecondChanceWindow`).
- **Done later:**
  - Notifying the other party of an offer (`NegotiationOfferMade`) and of a lapse or decline
    (`AuctionUnsold` with its `Reason`).
  - Deal messaging between the parties ([ADR 0010](0010-deal-messaging.md)).
  - Banning a buyer who backed out
    ([ADR 0019](0019-buyers-who-back-out-are-banned-from-bidding.md)).
