# 0008 — Checkout: the buyer fee gates the contacts, both parties confirm the sale

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

After an auction is won, the platform connects buyer and seller. Car payments stay outside
the platform (Business rules: no real car payment processing). Three things had to be decided:
- what the platform earns, and when;
- when each side sees the other's contact;
- when the auction counts as sold (`AwaitingCompletion → Sold`, `AuctionSold`).

The forces are:
- *Business*: like Cars & Bids, the buyer pays a fee to the platform.
- *Integrity*: a contact revealed for free lets the parties close the deal without the
  platform.
- *Correctness*: the auction must be sold exactly once, even when both parties confirm at the
  same moment or closing fails halfway.
- *MVP*: the payment providers (MAIB, Paynet, MIA) are mocks (Abstract Factory, `payment`), so
  nobody can pay with a real card yet.

## Decision

The `checkout` module coordinates the sale behind one Facade (`checkout.CheckoutFacade`).

- **Order:** one row per won auction (`orders`, migration 00016), created on `AuctionWon`.
  Its deadline is 7 days after the win.
- **Buyer fee:**
  - It is the category's fee Strategy (`catalog.Service.SaleFee`: cars 3 %, €50–€500), applied
    to the sale price converted to EUR.
  - It is charged through the provider the buyer picks; Paynet and MIA take lei only, so they
    get the same fee in MDL at the BNM rate.
  - **Until the provider's verified webhook says paid, neither side sees the other's contact
    and the checklist stays closed.**
  - A pending charge is reused for 30 minutes, then replaced: the mock ledger lives in memory,
    and a real payment page expires too.
  - A replaced charge can still be paid (the buyer kept the old page open). Its verified
    webhook carries our order ID, so it is never dropped (amended 2026-12-09): it becomes the
    fee if the fee is still unpaid, and is refunded through the same provider's `Refunder` if
    the fee was paid already. The mock ledgers use random references, so a restart never
    repeats one stored in `orders`.
- **Closing:**
  - Each side ticks steps 1–4 of its checklist, then confirms (step 5).
  - The second confirmation calls `auction.Service.Sell`, which moves the auction to Sold and
    publishes `AuctionSold`; the order is then completed.
  - Every write is a conditional `UPDATE`, so exactly one confirmation closes the sale.
  - `Sell` is idempotent, so a failed close is retried by confirming again.
- **Mock payments in development:**
  - The webhook endpoint (`POST /api/payments/{provider}/webhook`) is public: the signature is
    the authentication.
  - Outside production, `POST /api/dev/payments/{provider}/{ref}/complete` lets the mock
    provider play the customer. Its signed callback goes through the same webhook code.
  - The merchant secret is generated at startup.
- **Contacts** (email and phone) are read live from `users`, read-only
  ([ADR 0001](0001-search-read-side.md)).

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **Fee gates the contacts; both confirm** (chosen) | The platform's fee can't be skipped; a sale is only recorded when both agree | Without real providers the dev simulator is needed to reach the contacts |
| Contacts shown at once, fee informational | Simplest; no simulator needed | The fee is optional in practice |
| Seller pays the fee from the sale | Buyer's flow simpler | The platform never holds the car money, so it would have to bill the seller afterwards |
| Buyer's confirmation alone closes | One step fewer | The seller can't dispute a handover; the design says "the sale closes for both of you" |
| An event per step (`BuyerFeePaid` …) between modules | Loose coupling | The user waits for the answer in the same request (pay → redirect → contacts); events stay for reactions (`AuctionWon` starts checkout, `AuctionSold` notifies) |

## Consequences

- The design's "You won the auction!" screen needs a "pay the fee" state before the contacts
  (built in `features/deals`).
- **Not handled yet:**
  - the 7-day deadline (no overdue handling; messaging and moderation come later; done: checkout's
    `OverdueJob` publishes `DealOverdue`, messaging flags the thread, ADR 0010);
  - ~~the buyer backing out~~: done in [ADR 0009](0009-deals-after-bidding.md) (the order is
    cancelled on `BuyerBackedOut`; a second-chance buyer gets a new order);
  - ~~refunds~~: done for a charge paid twice or after a cancellation, and in
    [ADR 0018](0018-refund-the-fee-when-a-moderator-closes-a-deal.md) for a deal closed by a
    moderator.
- With the mock providers, a restart forgets pending charges; the 30-minute reuse window limits
  that to one retry by the buyer.
- Real providers will need merchant secrets from env vars and a public webhook URL behind Caddy.
