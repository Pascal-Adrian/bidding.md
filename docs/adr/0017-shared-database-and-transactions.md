# 0017 — Modules share one database, and some transactions

- **Status:** Accepted
- **Date:** 2026-12-16

## Context

The backend is a modular monolith: modules react to each other through events and call each other
only through exported APIs and small interfaces (ports). Below the Go code they are less
separate. All of them use one PostgreSQL database and one generated package
(`internal/platform/db/dbgen`), so a module's SQL can reach any table. This ADR states what is
allowed, why, and what it costs.

The forces: one developer and an MVP deadline; a bid must never be accepted twice or after the end
(§2 of `architecture.md`, consistency under concurrency); pages show data of several modules
together.

## Decision

One database and one schema, with these rules:

1. **Each table has one owner, and only the owner writes it** (table in §6 of `architecture.md`).
2. **Other modules may read it** with read-only SQL, where the alternative is several calls or
   copied data:

   | Module | Reads from |
   |---|---|
   | `search`, `admin` | most modules: they are read sides (ADR 0001, ADR 0014) |
   | `catalog` | `users`: whether the seller may submit a listing |
   | `auction` | `listings`: seller, currency, sale terms, approved listings without an auction (ADR 0016) |
   | `bidding` | `auctions`, `listings`, `categories`: start price and increment rules; `users`; `auction_backouts`: who is banned (ADR 0019) |
   | `checkout` | `listings`, `users`: title, category, the parties' contacts |
   | `vehicle` | `listings`, `categories` |
   | `notification` | `listings`, `users` |
   | `user` | `listings`, `auctions`, `bids`: what stops an account from being deleted (ADR 0012) |

3. **Foreign keys may cross modules** (`orders.auction_id` → `auctions`), so the database refuses
   an order or a bid that points at nothing.
4. **A transaction crosses modules only where two facts must never disagree.** There are three cases:
   - **A bid and its auction** (ADR 0005): `auction` locks the row and calls bidding's `PlaceFunc`
     with the open transaction (an opaque `uow.Tx`, [ADR 0020](0020-services-pass-an-opaque-unit-of-work.md)). In the other direction, `auction` reads the high
     bid through its `Outcomes` port in the same transaction when the auction ends.
   - **A listing and its car:** `vehicle` creates and updates both rows in one transaction, through its
     `ListingStore` port, which `cmd/api` fills with catalog's repository.
   - **A bid or a submitted listing, and the account behind it** (ADR 0012): `bidding` and `catalog`
     lock the `users` row `FOR SHARE`, so an account can't be deleted at the same moment.

   Everything else is a separate transaction after an event.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **One schema, owner-only writes, shared reads** (chosen) | Simple joins, foreign keys, always current data; bids are correct with a plain row lock | Modules depend on each other's columns; nothing but review enforces the rules |
| One schema and one database role per module | Postgres itself refuses a foreign write | Transactions across modules need a role with both rights, so the cases that matter most would bypass it; more setup |
| Each module reads others only through Go calls | No shared SQL; a column change stays inside its module | Filtering and sorting across modules in memory; many small queries per page |
| One database per module, kept in step by events | Modules can become services unchanged | Bids would need a saga or distributed lock in place of a row lock; every page shows data that may lag; far too much for one process |

## Consequences

- **Correct and simple where it counts:** the concurrency scenario needs no distributed protocol.
- **Renaming a column can break another module.** `sqlc generate` then fails for the queries that
  name it, so it shows up at development time, not in production.
- **The rules are a convention.** Go doesn't stop a module from calling another module's generated
  query. A change in `backend/db/queries/` has to be reviewed against rule 1.
- **The ports pass an open transaction** (`uow.Tx` in `PlaceFunc` and `Outcomes`), so `auction` and
  `bidding` must use the same database. They form one consistency boundary and would be extracted
  together.
- **Moving a module to its own service is real work,** not only a change of event bus: its foreign
  keys go, and each read in the table above becomes an API call or a copy kept by events.
  `notification` would be the easiest to move (it reads two tables and no module depends on it),
  `auction` with `bidding` the hardest.
- Revisit when a module needs its own deployment or its own team, or when a read side slows down
  bidding.
