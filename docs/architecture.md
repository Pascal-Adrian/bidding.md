# bidding.md — architecture

Source of truth for the **ASS report** (software architecture, `docs/report-ass/`). Decisions are
recorded in [`adr/`](adr/) (template: [`adr/template.md`](adr/template.md)); design patterns are
in [`patterns.md`](patterns.md); the UI spec is in [`design.md`](design.md).

Rule: this file describes code that exists. Anything not built yet is marked **planned**.
Every new module, event or external integration updates this file in the same commit.

## 1. Overview

Online auction platform for the Moldovan market, cars first (`auto.bidding.md`), a general
marketplace later (`bidding.md`).

- **Style:** event-driven modular monolith. One Go backend; modules never import each other's
  internals and talk through an in-process event bus (`internal/platform/eventbus`, **planned**)
  behind an interface, so it can later be replaced by NATS.
- **Frontend:** one React 19 SPA (`web/apps/auto`) in a pnpm workspace, served by the Go backend,
  which injects SEO meta tags for listing URLs (**planned**).
- **API contract:** `api/openapi.yaml` documents the HTTP API; no code generation on either side.
- **Real time:** live bids, countdowns and notifications over WebSockets (**planned**).

Diagrams (to be added): `diagrams/architecture/c4-context.puml`, `c4-container.puml`,
`component.puml`, `deployment.puml`, `frontend-architecture.puml`.

## 2. Quality attributes

_Stub._ Prioritised attributes and their scenarios (source, stimulus, artifact, environment,
response, measure). Candidates:

| Attribute | Why it matters here |
|---|---|
| Consistency under concurrency | Two bids on one auction at the same moment must not both win |
| Performance / latency | Live bids and countdowns must feel instant |
| Availability | Auctions end at fixed times; downtime near the end is costly |
| Security | Accounts, sessions, contact details shared after a sale |
| Modifiability | Market app, NATS, S3 and payments are planned later |
| Usability | Mobile first (390 px), tablet and desktop |

## 3. Module map

Backend: `backend/` (Go). Each business module will have `domain.go`, `service.go`,
`handler.go`, `repository.go`, `events.go` and tests.

| Module | Responsibility | Status |
|---|---|---|
| `cmd/api` | Entry point and wiring; chi router with `GET /api/health` | implemented |
| `internal/platform/config` | `Config` from environment variables (`Load`, `LoadFrom`, `Validate`) | implemented |
| `internal/platform/db` | pgx connection pool (`NewPool`); sqlc code in `db/dbgen` | implemented |
| `internal/platform/httpx` | JSON helper (`WriteJSON`), `RequestLogger` middleware, `Health` handler | implemented |
| `internal/platform/eventbus` | In-process publish/subscribe | planned |
| `internal/platform/ws` | WebSocket hub | planned |
| `user` | Accounts, sessions, email + phone verification | planned |
| `catalog` | Listings, categories, promotions, fees | planned |
| `vehicle` | Car data, VIN decoder adapter (mock) | planned |
| `auction` | Auction lifecycle (State pattern) | planned |
| `bidding` | Bid placement, validation chain, commands | planned |
| `notification` | Email (Mailpit in dev) and in-app notifications | planned |
| `messaging` | Buyer–seller deal threads, reports | planned |
| `admin` | Review, moderation | planned |
| `payment`, `checkout`, `shipping` | Out of MVP scope (mock implementations only) | planned |

Frontend: `web/` (pnpm workspaces).

| Package | Responsibility | Status |
|---|---|---|
| `apps/auto` | Car auctions SPA (Vite + React Compiler, Bulletproof React structure) | implemented (home page + health feature) |
| `packages/ui` | shadcn/ui primitives restyled with the design tokens (`button`) | implemented |
| `packages/api` | RTK Query base API (`base-api.ts`) | implemented |

## 4. Event catalog

_Stub — no events are published yet._ Each row: event, publisher, subscribers, payload.

| Event | Publisher | Subscribers | Status |
|---|---|---|---|
| `AuctionStarted`, `BidPlaced`, `UserOutbid`, `AuctionExtended`, `AuctionEnded`, `ReserveNotMet`, `BuyerBackedOut`, `AuctionSold` | `auction` / `bidding` | notification, ws hub, search, audit | planned |
| `MessageSent`, `MessageReported`, `DealOverdue`, `ModeratorActionTaken` | `messaging` / `admin` | notification, ws hub | planned |

## 5. Integrations

_Stub._

| Integration | Purpose | Status |
|---|---|---|
| PostgreSQL 16 | Primary data store | implemented (connection + health check) |
| Mailpit (dev SMTP) | Development email | running in docker-compose, not used by code yet |
| BNM exchange rates (XML) | EUR ↔ MDL / USD display | planned (Adapter + caching Proxy) |
| VIN decoder | Vehicle data | planned (mock adapter) |
| Photo storage | Listing photos | planned (local disk behind a `Storage` interface, S3 later) |

## 6. Data

_Stub._ PostgreSQL 16; schema changes are goose migrations in `backend/db/migrations/`
(`00001_init.sql` is an empty baseline), queries are SQL files in `backend/db/queries/`
compiled by sqlc into `internal/platform/db/dbgen`.

Money is stored as integer minor units plus an ISO currency code (`EUR` default, `USD`, `MDL`).

## 7. Frontend

_Stub._ React 19 + Vite + React Compiler + TypeScript, Tailwind CSS v4, React Router,
Redux Toolkit + RTK Query (one base API, features add endpoints with `injectEndpoints`).

Structure (Bulletproof React), enforced by ESLint (`web/eslint.config.js`): features never import
each other or `app/`; shared folders and `packages/*` never import features or apps; kebab-case
file names; no barrel files. Tests: Vitest + Testing Library + MSW, Playwright for e2e.

## 8. Cross-cutting concerns

_Stub._

- **Configuration:** environment variables only (`internal/platform/config`).
- **Logging:** `log/slog` (text in development, JSON in production); `httpx.RequestLogger`.
- **Errors:** wrapped with `fmt.Errorf("...: %w", err)`; domain errors mapped to HTTP in one place
  (planned).
- **Security:** opaque session tokens (hashed in a `sessions` table) in an httpOnly cookie;
  argon2id/bcrypt passwords (planned).
- **Concurrency:** bid placement locks the auction row (`SELECT … FOR UPDATE`) (planned).
- **i18n:** all UI strings in `web/apps/auto/src/locales/en.json`, read through `t()`.
- **CI:** `.github/workflows/ci.yml` — go vet + go test -race (with Postgres), web lint + test.

## 9. Deployment

_Stub._ Development: `docker-compose.yml` (Postgres, Mailpit, backend). Production: Caddy as
reverse proxy in front of the backend, which serves the built SPA (planned).
