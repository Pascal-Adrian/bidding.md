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
  internals and talk through an in-process event bus (`internal/platform/eventbus`) behind an
  interface, so it can later be replaced by NATS.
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
| `internal/platform/db` | pgx connection pool (`NewPool`); goose migrations from Go (`Migrate`, used by tests); sqlc code in `db/dbgen` | implemented |
| `internal/platform/httpx` | JSON helper (`WriteJSON`), `SecurityHeaders` and `ExposeRequestID` middleware, `Health` handler | implemented |
| `internal/platform/eventbus` | In-process publish/subscribe (Observer): typed events, async delivery per subscriber, graceful drain on shutdown | implemented (no events published yet) |
| `internal/platform/ws` | WebSocket hub | planned |
| `user` | Accounts, roles (`user`, `admin`), sessions; email + phone verification later. Done so far: `users`/`sessions` tables, `Repository` + `PostgresRepository`, `Service` (register, login, logout, authenticate; argon2id passwords, opaque session tokens), `UserRegistered` | in progress |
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

Events travel through `internal/platform/eventbus` (Observer pattern, see
[`patterns.md`](patterns.md#observer--behavioral); class diagram
`diagrams/class/eventbus.puml`).

**Delivery semantics.** `Publish` queues the event and returns; each subscriber has its own
buffered queue (64 by default) and goroutine, so it receives events **in publish order**,
**asynchronously**, **at most once**. A handler error or panic is logged and does not affect other
subscribers. On shutdown the bus refuses new events and drains the queues (bounded by
`SHUTDOWN_TIMEOUT`); events still queued if the process crashes are **lost** — acceptable for
notifications and live updates, not for state that must survive (that is written to Postgres by
the publishing module before it publishes). A full queue makes `Publish` wait (back-pressure)
until the caller's context ends.

**Conventions.** An event is a Go struct declared in the publishing module's `events.go`, passed
by value, with a value-receiver `EventName()` returning a constant `"<module>.<snake_case>"`
(e.g. `"auction.bid_placed"`). Payloads carry IDs and the few values subscribers need, never
whole aggregates; money is minor units + currency code; times are UTC `time.Time`.
Subscribers register at startup with `eventbus.On`.

Rows move from "planned" to "implemented" in the commit that adds the event; an implemented
row's payload matches its struct.

| Event | Publisher | Subscribers | Payload | Status |
|---|---|---|---|---|
| `UserRegistered` (`user.registered`) | `user` (`internal/user/events.go`) | notification (welcome + verification email), audit — none subscribed yet | UserID, Email, RegisteredAt | implemented |
| `AuctionStarted` | `auction` | notification, ws hub, search | AuctionID, ListingID, SellerID, StartsAt, EndsAt | planned |
| `BidPlaced` | `bidding` | auction (anti-sniping), ws hub, audit | AuctionID, BidID, BidderID, Amount, Currency, PlacedAt | planned |
| `UserOutbid` | `bidding` | notification, ws hub | AuctionID, OutbidUserID, NewAmount, Currency | planned |
| `AuctionExtended` | `auction` | ws hub, notification | AuctionID, NewEndsAt | planned |
| `AuctionEnded` | `auction` | notification, ws hub, messaging, search | AuctionID, WinnerID (optional), FinalAmount, Currency, ReserveMet | planned |
| `ReserveNotMet` | `auction` | notification, messaging | AuctionID, SellerID, HighBidderID, HighAmount, Currency | planned |
| `BuyerBackedOut` | `auction` / `admin` | user (ban), notification | AuctionID, BuyerID | planned |
| `AuctionSold` | `auction` | notification, messaging, user (bid limit) | AuctionID, BuyerID, SellerID, Amount, Currency | planned |
| `MessageSent` | `messaging` | ws hub, notification | ThreadID, MessageID, SenderID, RecipientID | planned |
| `MessageReported` | `messaging` | admin, notification | ThreadID, MessageID, ReporterID, Reason | planned |
| `DealOverdue` | `messaging` (scheduler) | admin, notification | ThreadID, AuctionID, Deadline | planned |
| `ModeratorActionTaken` | `admin` | notification, audit, messaging | ModeratorID, Action, TargetUserID / ThreadID | planned |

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
compiled by sqlc into `internal/platform/db/dbgen`. Each module wraps the generated code in its
own `repository.go`, so domain types never depend on sqlc/pgx types.

| Table | Owner | Notes |
|---|---|---|
| `users` | `user` | UUID key (`gen_random_uuid()`), email unique and stored lower-case, argon2id `password_hash`, `role` enum `user_role` (`user`, `admin`), verification timestamps (null = not verified) |
| `sessions` | `user` | `token_hash` (SHA-256 of the cookie token) as key, `user_id` → `users` (cascade), `expires_at`; indexes on `user_id` (log out everywhere) and `expires_at` (cleanup) |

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
- **HTTP middleware** (`cmd/api/routes.go`, Decorator pattern; see `patterns.md`): chi
  `RequestID` → chi `ClientIPFromXFF(TRUSTED_PROXIES)` → `go-chi/httplog/v3` (request log, level
  by status, panic recovery) → `httpx.ExposeRequestID` → `httpx.SecurityHeaders` → `go-chi/cors`
  (only when `CORS_ALLOWED_ORIGINS` is set) → routes; chi `Timeout` on `/api` only (never `/ws`).
- **Client IP:** `X-Forwarded-For` is believed only for hops inside `TRUSTED_PROXIES` (Caddy's
  network in production, loopback by default); otherwise the TCP peer is the client.
  `r.RemoteAddr` is never rewritten (chi's deprecated `RealIP` is not used).
- **Security headers:** `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: strict-origin-when-cross-origin`, `Content-Security-Policy: frame-ancestors 'none'`.
- **CORS:** the SPA is same-origin (served by the backend, or through the Vite proxy in dev), so
  CORS is off by default. `CORS_ALLOWED_ORIGINS` lists extra origins (exact, no `*`, because the
  session cookie is sent); handled by `github.com/go-chi/cors`.
- **Logging:** `log/slog` (text in development, JSON in production); request lines from
  `go-chi/httplog/v3` (ECS field names, short in development) with `http.request.id`.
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
