# 0021 — Architectural style: an event-driven modular monolith

- **Status:** Accepted
- **Date:** 2026-12-14 (recorded; in force since the first commit, December 2026)

## Context

The backend covers accounts, listings, auctions, bids, checkout, messaging and moderation. The
quality attributes that decide its shape ([architecture.md](../architecture.md) §2) are, in order:
consistency under concurrent bids, live updates within a second, auctions that end on time,
security, and modifiability (a general marketplace, real payment providers and NATS come later).
Constraints: a small team, the MVP due on 31 December, a single machine, few dependencies, and
at most a few hundred people watching at once.

## Decision

One Go process and one Postgres database, split into business modules (`internal/<module>`).
Modules **react** to each other through domain events on an in-process bus
(`internal/platform/eventbus`, behind an interface). Where a caller needs the answer in the same
request or transaction, it calls a small interface it owns, and `cmd/api` plugs the other module
in. Inside a module the code is layered: handler → service → repository.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Event-driven modular monolith (chosen) | A bid, its log entry and the anti-sniping extension commit in one transaction; reactions are decoupled; one thing to run; modules can be split out later | Boundaries are kept by convention and review, not by the network; one process is one failure domain; events in memory are lost in a crash |
| Layered monolith (one set of handlers, services, repositories) | Simplest start; same transactions | Every feature cuts through every layer; a bid service ends up calling notifications, live updates and search directly |
| Microservices | Independent scaling and deployment; failures isolated | Bidding and auction would need an API or a saga where one row lock is enough; many services to deploy, monitor and trace for a small team |
| Serverless functions | No servers; scales to zero | Functions are short-lived and stateless, while the app holds WebSockets open and timers armed; both would move to managed services tied to one provider |

## Consequences

- Correct bidding rests on one Postgres row lock ([ADR 0005](0005-bid-concurrency-row-lock.md)),
  not on distributed coordination.
- The bus delivers at most once, so anything that must survive a crash is written to Postgres
  before the event is published, and sweeps redo the work of lost events
  ([ADR 0016](0016-recovery-sweeps-for-lost-events.md)).
- One instance is assumed: a restart is a short outage. Auctions catch up afterwards
  ([ADR 0003](0003-auction-scheduler.md)).
- `search` and `admin` read other modules' tables ([ADR 0001](0001-search-read-side.md),
  [ADR 0014](0014-admin-read-side-and-event-log.md)): a schema change can reach them. The shared
  database and the transactions that cross modules are in
  [ADR 0017](0017-shared-database-and-transactions.md).
- Revisit when one instance is no longer enough or a module needs its own release cycle; the
  steps are in `architecture.md` §9.3.
