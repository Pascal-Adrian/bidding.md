# 0020 — Services pass an opaque unit of work, not a database transaction

- **Status:** Accepted
- **Date:** 2026-12-16

## Context

A bid and the auction it changes are written in one transaction
([ADR 0005](0005-bid-concurrency-row-lock.md), [ADR 0017](0017-shared-database-and-transactions.md)).
The ports between `auction` and `bidding` carried that transaction as `dbgen.DBTX`, the interface of
the generated SQL package. So the service layer of both modules imported database code, against
the layering handler → service → repository, and `bidding.Service` depended on a concrete `*Store`.
Its use case, placing a bid, could only be tested with Postgres.

## Decision

- **`platform/uow.Tx`** is an opaque handle on the open transaction, with a marker method and no
  queries. `auction.PlaceFunc`, `ChangeFunc` and `Outcomes` take it. Services only pass it on.
- **Only repositories look inside it.** `auction.PostgresRepository.Change` wraps the transaction with
  `db.Tx`, and the Postgres repositories get their queries back with `db.Queries(tx)`.
- **`bidding.Repository`** is an interface like in the other modules, implemented by
  `bidding.PostgresRepository` (previously `Store`).

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **An opaque `Tx` value** (chosen) | Small; the transaction stays visible in the signatures; services no longer import SQL code | `db.Queries` needs a type assertion, so wiring mixed storages fails at run time (a panic), not at compile time |
| Keep `dbgen.DBTX` | Nothing to do | The service layer knows the SQL library; no unit test of `Execute` |
| Put the transaction in the `context.Context` | Signatures stay short | Hidden: forgetting it silently writes outside the transaction |
| A `UnitOfWork` object that holds every repository | The textbook form | One object would know the repositories of two modules, which is the coupling the ports avoid |

## Consequences

- `TestExecuteInMemory` runs the invoker with an in-memory repository and a nil `Tx`. The concurrency
  tests still need Postgres, because the row lock is what they test.
- `auction` and `bidding` are still one consistency boundary: two storages can't share a `Tx`. This
  ADR removes a layering problem, not that coupling.
