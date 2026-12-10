# 0012 — Deleting an account anonymizes the user and is refused while something runs

- **Status:** Accepted
- **Date:** 2026-12-10

## Context

Settings has a "Delete account" button. A user's row is referenced by listings (seller), bids
(bidder), auctions (buyer), orders, deal threads, messages, moderator actions and the bid
command log. Those records belong to other people too: a buyer needs the sale's history, the
bid log must stay replayable (Command pattern, ADR 0004), and moderators need finished deal
threads. On the other hand, the person asked for their personal data to go, and in a deal that
is still running the other party relies on them.

## Decision

`DELETE /api/me` (with the password) **anonymizes** the `users` row instead of deleting it, and
is **refused while something runs** (409 `account_has_obligations`, with counts): a listing in
review or on auction, a leading bid on a running auction, or a deal in progress (negotiation,
awaiting completion, second-chance offer). Anonymizing sets `deleted_at`, replaces the email with
`deleted+<id>@deleted.invalid` (unique, can't receive mail, frees the address for a new
account), clears the password hash, phone, verification, name, city and profile photo (the file
is deleted), and deletes the sessions, verification codes and watchlist rows. Finished
listings, bids, sales and threads stay, shown without a name. A deleted account is never found
by email, gets no notifications and can't log in.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Anonymize, refuse while running (chosen) | History and the bid log stay consistent; personal data goes; no deal is abandoned by deleting | The row stays; a user must finish or withdraw first |
| `DELETE FROM users` with cascades | Simplest, really gone | Cascades would remove other people's history and break the bid log; `RESTRICT` foreign keys would make it fail anyway |
| Soft flag only (`deleted_at`, data kept) | Reversible | Keeps the personal data the user asked to remove |
| Allow deleting during a deal | No friction | The other party loses contact mid-deal; a buyer could escape a sale (back-outs are banned, see business rules) |

## Consequences

- Every query that finds a user by email must ignore deleted accounts (`GetUserByEmail`); the
  notification module checks `deleted_at` before storing.
- Ending a running listing first means withdrawing it (draft/rejected can be deleted; a
  scheduled auction has no seller cancel yet: a follow-up).
- If a full erasure is ever required (legal request), the anonymized row is what remains to
  remove, by a moderator, after checking the history it anchors.
