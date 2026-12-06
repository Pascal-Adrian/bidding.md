# bidding.md

Online auction platform for the Moldovan market (cars first: `auto.bidding.md`).
See `CLAUDE.md` for architecture and conventions.

## Requirements

Go 1.27+, Node 24 + pnpm 10, Docker with Compose, and on your `PATH`: `sqlc` (v1.31) and `goose` (v3.30).

## Development

```sh
make dev       # postgres + mailpit, apply migrations, run backend (Ctrl-C to stop)
make down      # stop containers (DB data is kept in the pgdata volume)
make test      # go test -race ./...
make gen       # regenerate sqlc code (backend/db/queries -> internal/platform/db/dbgen)
make migrate   # apply goose migrations to $(DATABASE_URL)
```

| Service | URL |
|---|---|
| Backend health | http://localhost:8080/api/health → `{"status":"ok","db":"ok"}` (503 if DB is down) |
| Mailpit inbox | http://localhost:8025 (SMTP on `localhost:1025`) |
| PostgreSQL | `postgres://bidding:bidding@localhost:5432/bidding` |

New migration: `goose -dir backend/db/migrations create <name> sql`.

To run the backend outside Docker (DB from `make dev` still running):

```sh
cd backend
DATABASE_URL='postgres://bidding:bidding@localhost:5432/bidding?sslmode=disable' go run ./cmd/api
```

## Frontend (`web/`, pnpm workspaces)

```sh
cd web
pnpm install --frozen-lockfile
pnpm run dev:auto   # auto.bidding.md SPA on http://localhost:5173 (/api and /ws proxied to :8080)
pnpm run build      # build every app
pnpm run lint       # lint every app
```

The `auto` app uses the React Compiler (Babel preset in `web/apps/auto/vite.config.ts`).

## Backend configuration (environment variables)

| Variable | Default | Values |
|---|---|---|
| `DATABASE_URL` | — (required) | PostgreSQL connection URL |
| `APP_ENV` | `development` | `development` (text logs), `production` (JSON logs) |
| `HTTP_ADDR` | `:8080` | listen address |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `SHUTDOWN_TIMEOUT` | `10s` | Go duration; time allowed to drain requests on SIGINT/SIGTERM |
