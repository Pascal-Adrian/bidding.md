# 0015 — Production setup that runs locally, not deployed

- **Status:** Accepted
- **Date:** 2026-12-11

## Context

The MVP must be deployment-ready by 31 Dec, but it is a university project: there is no budget
for a server, no registered domain, and no real payment or SMS providers yet. The courses still
expect the production topology to exist and be demonstrable (ASS chapter 09). The production
build differs from development in ways that matter: the SPA is built and served by Go with meta
tags (ADR 0013), `APP_ENV=production` (secure cookie, no `/api/dev/*`, JSON logs), and the
client IP comes from Caddy's `X-Forwarded-For`. Constraints: the dependency policy (approved,
pinned images only), and no secrets in the repository.

## Decision

Ship the production setup as files in the repository and run it on the developer's machine:
`deploy/Dockerfile` (multi-stage: Node builds the SPA, Go builds `/api` and `/migrate`,
distroless runtime as non-root), `deploy/Caddyfile` and `docker-compose.prod.yml` (Postgres,
a one-shot `migrate`, the backend, Caddy, and Mailpit in place of an SMTP relay), started with
`make prod-up` at `http://localhost`. Caddy listens on plain HTTP (`auto_https off`) and forwards
every path to the backend. Migrations are embedded in the image and applied by `cmd/migrate`
(the goose library already in `go.mod`) before the backend starts. No domain, no TLS
certificate, no backups, no live deployment.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Production compose run locally (chosen) | The exact images and settings a deployment would use; free; demonstrable offline | Not reachable from the internet; no TLS, so the `Secure` cookie only works because browsers treat `localhost` as secure |
| Deploy to a VPS with a domain and TLS | Real availability, a public URL | Costs money, needs a domain and ongoing care (updates, backups, monitoring) the project can't commit to |
| Only document the topology | No work | Nothing proves the production build works (SPA serving, migrations, proxy headers) |
| Apply migrations at backend start-up | One container fewer | Every replica would migrate on start; a failed migration is mixed into the server's start-up; harder to run on its own |

## Consequences

- `make prod-up` checks the production build end to end: SPA with meta tags, `/ws` through the
  proxy, per-IP rate limits behind Caddy, dev hooks absent.
- Going live is configuration, not code: point DNS at the host, replace `:80` in the Caddyfile
  with the domain (Caddy gets the certificate), set `PUBLIC_URL`, passwords from secrets, a
  real SMTP relay, and add backups of `pgdata` and `media`.
- One backend instance is assumed (local photo storage, in-process event bus); the scaling path
  is in `architecture.md` §9.
- Revisit when a server and domain are available, or when real payment/SMS providers are added
  (they need public webhook URLs).
