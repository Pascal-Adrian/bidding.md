# 0002 — The auction lifecycle starts at Scheduled; review stays in catalog

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

The original lifecycle sketch starts at `Draft → PendingReview → Scheduled`, and when listing
review was built in `catalog` (migration 00009) the plan was to move `listings.status`
(`draft`, `pending_review`, `approved`, `rejected`) into the auction module's State pattern
later. With the auction module now being built, moving it has a cost:

- Catalog's seller writes (edit, photo upload/delete/reorder, submit, delete) check "is the
  listing editable?" **in the same SQL statement** as the change, or after locking the listing
  row, so a parallel request can't slip in between check and change. If the status lived in
  `auctions`, catalog would have to read or lock another module's table for every write.
- An auction row would have to exist from the moment a draft is created, so catalog would
  write auction rows too, or the two would have to be kept in sync through events, with the
  status in two places in between.
- Review (is the listing acceptable?) and selling (bids, end, deal) change for different
  reasons and are done by different people (admin vs. buyers, seller, scheduler).

## Decision

The `auction` module's State pattern covers the selling lifecycle **from `Scheduled` on**.
Review stays in `catalog` as the plain `listings.status` column. An auction row is created when
catalog publishes `ListingApproved` (subscriber added with the scheduler step), in state
`scheduled`; "cancel before it goes live" is `Scheduled → Cancelled` (a draft is simply
deleted in catalog). One auction per listing (`auctions.listing_id` is unique); relisting
clones the listing, and the clone gets its own auction after its own review.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Auction starts at Scheduled, review in catalog (chosen) | One source of truth per fact; catalog's atomic editable checks stay as they are; no module writes another's table | The State pattern doesn't cover review; the lifecycle in CLAUDE.md changes |
| Full lifecycle in auction (Draft, PendingReview, Rejected, Scheduled…) | One state machine from draft to sold, as first sketched | Catalog's write checks would read/lock `auctions`; auction rows for every draft; status in two places until catalog is migrated |
| Duplicate the review states in auction, synced by events | Modules stay separate | Two copies of the same status that can disagree |

## Consequences

- `catalog` keeps its four-state review (`Status.Editable()`); the State
  pattern is used where it pays off (12 states, 10 operations).
- The auction module needs a `ListingApproved` subscriber to create auctions (next step, with
  the scheduler and repository).
- Search reads both `listings.status` (for approved listings without an auction yet) and,
  once stored, `auctions.state` for the live/ending/results tabs (ADR 0001).
- Revisit if review ever needs to happen while an auction runs (e.g. re-review after an edit
  of a live listing); today a listing can't be edited after submission.
