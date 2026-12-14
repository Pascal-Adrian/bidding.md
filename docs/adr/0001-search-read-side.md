# 0001 — Search reads across module tables

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Buyers browse listings with filters (make, model, year, price in EUR, mileage, fuel, gearbox,
drivetrain, location, no reserve, list tab) and sorts, and each result is a ListingCard: title
and price (catalog `listings`), highlights and location (vehicle `cars`), the main photo
(catalog `listing_photos`) and, later, start/end time and current bid (auction). The data is
owned by three modules, while the architecture says modules don't import each other's
internals and communicate through the event bus. Search must be fast, always show current
data (a price or a status that lags behind the auction page confuses bidders), and fit the
31 December MVP deadline.

## Decision

A separate `search` module (`backend/internal/search`) is the **read side**: one read-only
SQL query (`db/queries/search.sql`, sqlc) joins the tables of catalog, vehicle and, later,
auction. It never writes; every module keeps writing only its own tables. The module imports
no other module's Go code, only the shared generated `dbgen` package and `platform/storage`.

Values that must be comparable across rows are stored by their owner for search to use:
catalog keeps `listings.price_eur_minor` (the card price in EUR, via `money.Rates`). Indexes
for the filters live in the migrations (`00010_search.sql`).

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Read-only SQL across module tables (chosen) | Little code; always consistent (one transaction snapshot); one indexed query | search depends on other modules' table shapes: a column rename breaks its query (caught by `sqlc generate` and the tests) |
| Read model fed by events (`search_listings` table kept up to date by Observer subscribers) | Strict boundaries; search owns its table; ready for an external search engine | More code (a subscriber per event, backfill); eventually consistent; events today carry only IDs and would need the card fields |
| Each module answers part of the search, combined in Go | No shared SQL | Filtering and sorting across modules in memory doesn't scale and breaks paging |

## Consequences

- New list features are a query change, not an event-schema change.
- Table changes in catalog, vehicle or auction must check `db/queries/search.sql`; sqlc fails
  the build when a column it uses disappears.
- `price_eur_minor` is only as fresh as the rates: it is still computed with fixed placeholder
  rates and has to be refreshed when live rates are used for it ([ADR 0007](0007-exchange-rates-bnm-cached-converted-in-browser.md)).
- The same read-only access is now also used by `admin` ([ADR 0014](0014-admin-read-side-and-event-log.md)),
  `notification` (listing titles, notification switches) and `checkout` (contacts, listing titles).
- Revisit when search needs full-text or fuzzy matching, facets with counts, or load that one
  Postgres query can't serve: then move to the event-fed read model (or an external engine),
  keeping the same `GET /api/search` contract.
