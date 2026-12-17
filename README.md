# bidding.md

Online auction platform for the Moldovan market (cars first: `auto.bidding.md`).
See `CLAUDE.md` for architecture and conventions.

## Requirements

Go 1.27+, Node 26 LTS + pnpm 10 (pinned for Volta in `web/package.json`), Docker with Compose, and on your `PATH`: `sqlc` (v1.31) and `goose` (v3.30).

## Development

```sh
make dev       # postgres + mailpit + adminer, apply migrations, run backend + web (Ctrl-C to stop)
make down      # stop containers (DB data is kept in the pgdata volume)
make seed      # demo data: 17 accounts, 30 car listings, live / ending-soon / upcoming auctions
make test      # go test -race ./... + web unit tests (Vitest)
make test-e2e  # Playwright smoke tests (web, /api mocked)
make test-e2e-stack  # Playwright full stack: register → list → approve → bid → win (phone + desktop)
make lint      # go vet + ESLint
make gen       # regenerate sqlc code (backend/db/queries -> internal/platform/db/dbgen)
make migrate   # apply goose migrations to $(DATABASE_URL)
```

| Service | URL |
|---|---|
| Web app (Vite) | http://localhost:5173 |
| Backend health | http://localhost:8080/api/health → `{"status":"ok","db":"ok"}` (503 if DB is down) |
| Mailpit inbox | http://localhost:8025 (SMTP on `localhost:1025`) |
| Adminer (DB browser) | http://localhost:8081 — System **PostgreSQL**, server `postgres`, user / password / database `bidding` |
| PostgreSQL | `postgres://bidding:bidding@localhost:5432/bidding` |

Auth API (documented in `api/openapi.yaml`): `POST /api/auth/register`, `POST /api/auth/login`,
`POST /api/auth/logout`, `GET /api/auth/me`, and verification: `POST /api/auth/verify-email/send`,
`POST /api/auth/verify-email`, `POST /api/auth/verify-phone/send`, `POST /api/auth/verify-phone`.
The session lives in an HttpOnly `session` cookie.
Try it with curl (keeps the cookie in a jar):

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"ana@example.md","password":"correct horse battery"}' localhost:8080/api/auth/register
curl -b jar localhost:8080/api/auth/me
```

Verification codes in development: the email code (sent on register) is in the Mailpit inbox;
there is no SMS provider yet, so the phone code is in the backend log (`sms (mock, not sent)`):

```sh
curl -b jar -H 'Content-Type: application/json' -d '{"code":"123456"}' localhost:8080/api/auth/verify-email
curl -b jar -H 'Content-Type: application/json' -d '{"phone":"069 123 456"}' localhost:8080/api/auth/verify-phone/send
docker compose logs backend | grep 'sms (mock'
curl -b jar -H 'Content-Type: application/json' -d '{"code":"123456"}' localhost:8080/api/auth/verify-phone
```

Catalog API: `GET /api/categories` (public) returns the category tree seeded by the migrations
(Vehicles → Cars → body types): `curl localhost:8080/api/categories`.

Search API (public): `GET /api/search` with filters in the query string, e.g.
`curl 'localhost:8080/api/search?make=bmw&fuel=diesel,hybrid&priceMax=1500000&sort=price_asc'`
(prices in EUR cents; parameters in `api/openapi.yaml`).

Listings API (session needed; documented in `api/openapi.yaml`):
- seller: `POST /api/listings` (create a car listing draft), `GET /api/listings/mine`,
  `GET` / `PUT` / `DELETE /api/listings/{id}`, `POST /api/listings/{id}/photos` (multipart,
  field `photo`), `PUT /api/listings/{id}/photos/order`, `DELETE /api/listings/{id}/photos/{photoId}`,
  `POST /api/listings/{id}/submit` (needs verified email + phone and ≥ 5 photos);
- admin: `GET /api/admin/listings` (review queue), `POST /api/admin/listings/{id}/approve`,
  `POST /api/admin/listings/{id}/reject` (`{"reason": "…"}`).

Demo data: `make seed` (with or without `make dev` running) registers 17 verified accounts
and 30 Moldovan car listings through the real services: 19 auctions taking bids (4 end within
3 hours, 3 later today), 9 upcoming, 2 waiting for review, prices mostly in EUR with a few in USD
and MDL. Log in with any `…@example.md` account from `backend/cmd/seed/data.go` (e.g.
`ion.rusu@example.md`) and the password `bidding-seed-2026`; `moderator@example.md` is the admin.
The photos are drawn placeholders, not real cars. The auction times are relative to when you seed,
so the ending-soon auctions end for real: to seed again, wipe the database first
(`make down && docker volume rm biddingmd_pgdata biddingmd_media`), since the seed does nothing
when its accounts already exist. It refuses to run with `APP_ENV=production`.

Moderation screen: log in as an admin and open http://localhost:5173/admin (also linked from
My account). Its API (admins only): `GET /api/admin/review-queue` (pending listings with
automated checks), `GET /api/admin/deals`, `GET /api/admin/deals/{threadId}/reports`,
`GET /api/admin/users?q=&page=`, `POST /api/admin/users/{id}/suspend` (`{"days": 7, "note": "…"}`;
ends their sessions), `POST /api/admin/users/{id}/reactivate`, `GET /api/admin/events?before=`
(every published event, from the `event_log` table).

Uploaded photos are stored in `MEDIA_DIR` (docker-compose: the `media` volume; outside Docker:
`backend/data/media`) and served at `/media/…`.

```sh
curl -b jar -F photo=@car.jpg localhost:8080/api/listings/<id>/photos
```

Notifications (logged in, documented in `api/openapi.yaml`): `GET /api/notifications` (newest
first, `?before=<nextBefore>&limit=20`, with `unreadCount`), `POST /api/notifications/{id}/read`,
`POST /api/notifications/read-all`. They are created from auction events: outbid, won, sold,
reserve not met, second-chance offer.

Checkout after a won auction (buyer or seller, documented in `api/openapi.yaml`, ADR 0008):
`GET /api/auctions/{id}/order` shows the order; the buyer pays the fee with
`POST /api/orders/{id}/fee` (`{"provider":"maib"}`, or `paynet` / `mia`); once it is paid both
sides see each other's contact, tick steps with `PUT /api/orders/{id}/steps/{1-4}`
(`{"done":true}`) and confirm with `POST /api/orders/{id}/confirm`. The second confirmation
sells the auction. The payment providers are mocks: in development, complete a charge yourself
(`ref` is the fee's charge ID, in the `orders` table's `fee_ref`, e.g. via Adminer):

```sh
curl -H 'Content-Type: application/json' -d '{"paid":true}' \
  localhost:8080/api/dev/payments/maib/<ref>/complete
```

Pending mock charges live in memory: after a backend restart, pay the fee again (a charge older
than 30 minutes is replaced).

Deals after bidding (documented in `api/openapi.yaml`, ADR 0009):
- **Reserve not met:** the seller and the high bidder negotiate for 72 h with
  `GET /api/auctions/{id}/deal` and `POST /api/auctions/{id}/deal/offer`
  (`{"amount":1180000,"currency":"EUR"}`, at least the high bid; it replaces the standing offer),
  then `…/deal/accept` or `…/deal/decline`.
- **Accepting** (a negotiation or a second-chance offer) starts checkout as for any win.
- **Buyer backing out:** the buyer withdraws with `POST /api/orders/{id}/back-out`; a moderator
  marks it from the deal thread (below).
- **Second chance:** a moderator offers the car to the next bidder (48 h; that bidder accepts or
  declines through `…/deal/…`; below the hidden reserve the seller must accept too), or closes
  the deal.
- **Lapses:** from a deal's deadline on, offers, accepts and declines are refused
  (`deal_expired`); the scheduler then makes it unsold; an order still open
  7 days after the win is flagged overdue (`DealOverdue`) for moderators.

Deal messaging (ADR 0010): when an auction ends with a buyer or in a negotiation, the seller and
that buyer get a private thread.
- `GET /api/threads` lists yours; `GET /api/threads/{id}` shows one with its messages (anyone
  but its buyer, its seller and admins gets 403); `POST /api/threads/{id}/messages`
  (`{"body":"…"}`) posts; `POST /api/threads/{id}/messages/{messageId}/report`
  (`{"reason":"…"}`) reports the other side's message.
- New messages are pushed over `GET /ws` to the topic `thread:<threadId>` (only for the thread's
  parties and admins; the session cookie goes with the upgrade).
- Admins: `GET /api/admin/threads?overdue=true&reported=true` and
  `POST /api/admin/threads/{id}/actions` with `{"action":"warn","userId":"…","note":"…"}`,
  `suspend` (`days` 1–30: no login until then), `back_out`, `second_chance`,
  `extend_negotiation` (`hours` 1–168) or `close`. Every action is recorded and posted in the
  thread (making yourself an admin in dev: see below).

Live auction updates: `GET /ws` is a WebSocket (public, same origin). Send
`{"type":"subscribe","topic":"auction:<auctionId>"}` to receive `auction_started`,
`bid_placed`, `bid_retracted`, `auction_extended` and `auction_ended` messages for that auction (format in `api/openapi.yaml`). To try it, open the
app at http://localhost:5173 and run this in the browser console:

```js
const s = new WebSocket(`ws://${location.host}/ws`)
s.onmessage = (e) => console.log(JSON.parse(e.data))
s.onopen = () => s.send(JSON.stringify({ type: 'subscribe', topic: 'auction:<auctionId>' }))
```

Development hooks (`/api/dev/*`, never registered with `APP_ENV=production`; see
`api/openapi.yaml`), for demos and the full-stack e2e tests:
- `GET /api/dev/sms/latest?phone=%2B37369123456` — the last SMS (phone code) sent to a number.
- `POST /api/dev/users/admin` `{"email":"ana@example.md"}` — make a user an admin.
- `POST /api/dev/auctions/{id}/fast-forward` — a scheduled auction starts now; a running one ends now.
- `POST /api/dev/payments/{provider}/{ref}/complete` `{"paid":true}` — play the customer at a mock payment provider.

Serving the built app from the backend (as in production): `cd web && pnpm run build`, then run
the backend with `WEB_DIR=../web/apps/auto/dist`. Auction pages then carry their title,
description and Open Graph tags in the HTML; `/sitemap.xml` and `/robots.txt` are always served.

CI (`.github/workflows/ci.yml`) runs on every push to `main` and every pull request: `go vet` +
`go test -race` (with a Postgres 16 service, `DATABASE_URL` set) and `pnpm run lint` + `pnpm run test`.

New migration: `goose -dir backend/db/migrations create <name> sql`.

Repository tests (e.g. `internal/user/repository_test.go`) run against a real Postgres inside a
transaction that is rolled back; they are skipped when `DATABASE_URL` is unset. The package's
`TestMain` applies pending migrations first (`db.Migrate`, goose library), so an empty database
works too (CI):
`DATABASE_URL=postgres://bidding:bidding@localhost:5432/bidding?sslmode=disable go test -race ./...`

To run the backend outside Docker (DB from `make dev` still running):

```sh
cd backend
DATABASE_URL='postgres://bidding:bidding@localhost:5432/bidding?sslmode=disable' go run ./cmd/api
```

## Run the production build locally

The production setup (ADR 0015) runs on your machine; nothing is deployed. It builds one image
from `deploy/Dockerfile` (the SPA built with Node, the Go server and migration runner, a
distroless runtime) and starts `docker-compose.prod.yml`: Postgres, a one-shot `migrate`,
the backend with `APP_ENV=production`, Mailpit, and Caddy (`deploy/Caddyfile`) in front.

```sh
make prod-up                    # build + start; open http://localhost
HTTP_PORT=8088 make prod-up     # if port 80 is taken: http://localhost:8088 (use it for prod-down too)
make prod-logs                  # follow the logs
make prod-down                  # stop (data stays in the bidding-prod_* volumes)
```

| Service | URL |
|---|---|
| App, API, WebSocket (through Caddy) | http://localhost (`/api/health` → `{"status":"ok","db":"ok"}`) |
| Mailpit inbox (verification emails) | http://localhost:8026 |

What differs from `make dev`:
- Only Caddy has a port; the backend, which serves the built SPA with per-auction meta tags,
  is reachable only through it, and trusts only Caddy's `X-Forwarded-For` (`TRUSTED_PROXIES`).
- No `/api/dev/*` hooks, no `make seed` (the image has no seed binary), no Adminer. Phone codes
  are in the backend log: `docker compose -f docker-compose.prod.yml logs backend | grep 'sms (mock'`.
- The session cookie is `Secure`. Chrome and Firefox accept it on `http://localhost`; other
  browsers or another host name need HTTPS.
- Its own Compose project (`bidding-prod`), so it can run next to `make dev` without sharing
  containers or data.
- Not production-hardened: plain HTTP, local-only passwords in the compose file, no backups.
  Going live means a domain in the Caddyfile (Caddy then gets the TLS certificate),
  `PUBLIC_URL`, secrets and backups (`docs/architecture.md` §9).

## Frontend (`web/`, pnpm workspaces)

```sh
cd web
pnpm install --frozen-lockfile
pnpm run dev:auto   # auto.bidding.md SPA on http://localhost:5173 (/api and /ws proxied to :8080)
pnpm run build      # build every app
pnpm run lint       # ESLint over apps/ and packages/ (one config: web/eslint.config.js)
pnpm run test       # Vitest + Testing Library + MSW
pnpm run test:e2e   # Playwright (phone + desktop), starts the dev server itself
```

The `auto` app uses the React Compiler (Babel preset in `web/apps/auto/vite.config.ts`).
Vitest reuses that file, so unit tests run through the compiler too.

- **Unit tests** sit next to the code (`*.test.tsx`). Use `renderWithProviders` from
  `src/testing/test-utils.tsx` for anything that needs the store. API calls are mocked with MSW:
  default handlers are in `src/testing/mocks/handlers.ts`, overrides go in a test with
  `server.use(...)`. A request without a handler fails the test.
- **e2e tests** live in `apps/auto/e2e/` and mock `/api` with `page.route`, so no backend is
  needed. First time only: `pnpm --filter @bidding/auto exec playwright install chromium`.
- **Full-stack e2e tests** live in `apps/auto/e2e/stack/` (`playwright.stack.config.ts`):
  `make test-e2e-stack` starts Postgres and Mailpit, creates and migrates a separate
  `bidding_e2e` database, builds the app and runs the Go backend on port 8090 serving it
  (`WEB_DIR`). Codes come from Mailpit's API and the dev SMS hook; every simulated user sends its
  own `X-Forwarded-For`, so per-IP rate limits apply per user.
- **UI strings** live in `apps/auto/src/locales/en.json` and are read with `t('key')` from
  `src/lib/i18n.ts` (i18next). A key that isn't in `en.json` fails `pnpm run typecheck`.
  Placeholders use `{{name}}`: `t('timer.days', { count: 4 })`. Prices go through
  `src/lib/money.ts` (`€14,600` + `≈ 284,700 MDL`), auction timers through `src/lib/timer.ts`.
- **Lint rules:** features can't import each other or `app/`; shared folders (`components`,
  `config`, `hooks`, `lib`, `types`, `utils`) and `packages/*` can't import features, `app/` or
  apps; kebab-case file and folder names; no `index.ts` barrel files.

## Documentation and reports (`docs/`)

```sh
make diagrams     # docs/diagrams/**/*.puml → docs/figures/<dir>/*.png + *.svg (PlantUML Docker image)
make report-ass   # docs/report-ass/report-ass.pdf   (ASS — software architecture)
make report-tpss  # docs/report-tpss/report-tpss.pdf (TPSS — design patterns)
make reports      # both reports
make slides       # docs/presentation-{ass,tpss}/*.pdf (Beamer)
make docs-clean   # remove LaTeX build directories
```

Requirements: Docker with `plantuml/plantuml:1.2026.10` pulled, and a local TeX Live with
`latexmk`, LuaLaTeX and `biber` (packages: babel-romanian, fontspec, listings, biblatex-ieee, titlesec,
tocloft, beamer, hyperref, pgf/TikZ, booktabs, and the Fira fonts for the slides). Both decks share
`docs/shared/slides.tex`. Both reports use `docs/shared/utm_report.cls`, the UTM report template
adapted to Romanian and Go listings; sources to cite go in `docs/shared/references.bib`. To build
in a container instead, override `LATEXMK`, e.g.
`make reports LATEXMK='docker run --rm -u $$(id -u):$$(id -g) -v $(CURDIR)/docs:$(CURDIR)/docs -w $$PWD texlive/texlive:TL2025-historic latexmk'`
(`$$` makes make pass `$` through to the shell; `docs/` is mounted at the same path inside the
container and `-w $$PWD` is the directory each target `cd`s into, so one override works for
every report and slide target).

- `docs/architecture.md` + `docs/adr/` → ASS report; `docs/patterns.md` → TPSS report.
- Chapters 01–02 are shared (`docs/shared/chapters/`); the preamble and title page are in `docs/shared/`.
- LaTeX build output goes to `docs/*/build/` (git-ignored). Only `report-ass.pdf` and
  `report-tpss.pdf` are committed.

## Backend configuration (environment variables)

| Variable | Default | Values |
|---|---|---|
| `DATABASE_URL` | — (required) | PostgreSQL connection URL |
| `APP_ENV` | `development` | `development` (text logs; session cookie without `Secure`, so phones on the LAN can log in over plain http), `production` (JSON logs; `Secure` session cookie; client IP = the rightmost `X-Forwarded-For` entry, added by Caddy — the backend must only be reachable through Caddy) |
| `HTTP_ADDR` | `:8080` | listen address |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `SHUTDOWN_TIMEOUT` | `10s` | Go duration; time allowed to drain requests on SIGINT/SIGTERM |
| `CORS_ALLOWED_ORIGINS` | _(empty)_ | comma-separated origins (`https://host[:port]`) allowed to call the API from a browser; empty = same origin only |
| `TRUSTED_PROXIES` | `127.0.0.1/8,::1/128` | comma-separated CIDRs of reverse proxies whose `X-Forwarded-For` is believed (Caddy's Docker network in production) |
| `SMTP_ADDR` | `localhost:1025` | `host:port` of the SMTP server (Mailpit in dev; `mailpit:1025` in docker-compose) |
| `MAIL_FROM` | `bidding.md <no-reply@bidding.md>` | From header of outgoing email |
| `MEDIA_DIR` | `./data/media` | directory for uploaded listing photos (created if missing; `/data/media` volume in docker-compose), served at `/media/*` |
| `BNM_URL` | `https://www.bnm.md/en/official_exchange_rates` | BNM's official exchange-rate XML endpoint (the backend adds `?get_xml=1&date=DD.MM.YYYY`); point it at a local server to work offline |
| `RATES_TTL` | `1h` | Go duration; how long fetched exchange rates are reused before BNM is asked again |
| `WEB_DIR` | _(empty)_ | the built SPA (`web/apps/auto/dist`); when set the backend serves it, with each auction page's meta tags in `index.html`. Empty: not served (Vite serves the app in development) |
| `PUBLIC_URL` | `http://localhost:8080` in development; **required** in production | the site's address without a trailing slash (`https://auto.bidding.md`), for absolute links in Open Graph tags, `sitemap.xml` and `robots.txt` |
