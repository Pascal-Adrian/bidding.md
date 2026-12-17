# 0018 — The buyer fee is refunded when a moderator closes the deal

- **Status:** Accepted
- **Date:** 2026-12-16

## Context

The buyer pays the platform fee before the contacts are shown
([ADR 0008](0008-checkout-fee-gates-contacts-both-confirm.md)). A won deal can then fail in two
ways: the buyer backs out, or a moderator closes it ([ADR 0009](0009-deals-after-bidding.md)).
In both cases the fee was kept. When a moderator closes the deal (the car was damaged, the seller
disappeared), the buyer did nothing wrong and paid for nothing.

A refund is a call to a payment provider, outside our transaction. The process can stop between
"order cancelled" and "money returned", and the provider can be down. The event bus delivers once
and can't be relied on to try again ([ADR 0016](0016-recovery-sweeps-for-lost-events.md)).

## Decision

**A moderator's `close` refunds a paid fee in full. A back-out keeps it**, whoever recorded it.
So a moderator who finds the buyer at fault uses `back_out`, not `close`.

The debt is stored before the provider is called:

1. On `AuctionUnsold`, one `UPDATE` cancels the open order and turns `paid` into **`refund_due`**.
2. `CheckoutFacade.RefundDue` then calls the `Refunder` of the family that took the money and
   records `refunded`. A failure is logged, and the fee stays `refund_due`.
3. `RefundJob` runs the same method at startup and every 10 minutes, until nothing is due.

Every refund is of the whole charge. If one was made but not recorded, the provider refuses the
second (`payment.ErrRefundTooLarge`), and that answer counts as success. So trying again is safe.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **Store `refund_due`, then call the provider, with a job for retries** (chosen) | A crash or an outage delays the refund but can't lose it; the buyer sees that it is on its way | One more fee status and one more job |
| Call the provider in the event handler, then record it | No new status | If the process stops in between, nobody knows that a refund is owed |
| Call the provider inside the database transaction | Looks atomic | It isn't: a rollback can't take the refund back, and the row stays locked during a network call |
| A moderator refunds by hand | No code | Easy to forget; needs access to the provider's back office |
| Refund on a back-out too | Simplest rule | Backing out would be free, and the fee is what makes a winning bid serious |

## Consequences

- The buyer sees "is being refunded" or "was refunded" on the deal page, and the notification
  about the closed deal mentions the fee.
- `orders.fee_paid_at` is kept after a refund (migration 00029).
- A refund the provider can never make (an unknown charge) is logged as an error every 10 minutes
  until a person settles it. The mock providers cause this after a restart, because their ledger
  lives in memory.
- If the `AuctionUnsold` event itself is lost, the recovery job of ADR 0016 finds the open order on
  the ended deal, cancels it and starts the refund (amended 2026-12-16).
- Fees of deals closed before this change stay `paid`.
