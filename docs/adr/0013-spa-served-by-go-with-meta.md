# 0013 — The Go backend serves the SPA and writes each auction's meta tags

- **Status:** Accepted
- **Date:** 2026-12-10

## Context

The web app is a client-rendered SPA (React, Vite). An auction link shared in a messenger or a
social network, and a search engine's crawler, read the HTML without running JavaScript, and
the built `index.html` has only the generic title. Sellers share their listings, and finding cars
through search matters, so each auction URL must carry its own title, description and image.
Constraints: one backend, one small team, the MVP deadline (31 Dec), the dependency policy
(no SSR framework, no new Go modules for this), and same-origin serving (no CORS).

## Decision

The Go binary serves the built app (`WEB_DIR`, package `internal/platform/spa`). It serves
`dist/` files directly and answers every other non-API URL with `index.html`. For
`/auctions/{id}` it first reads the auction from the search read side (ADR 0001) and writes
`<title>`, `description`, the canonical link and Open Graph tags into `<head>` with
`html/template`. An unknown auction gets the app with status 404 and `noindex`. The same binary
serves `/sitemap.xml` (static pages + every public auction) and `/robots.txt`. Absolute URLs use
`PUBLIC_URL`. Caddy only terminates TLS and forwards everything to the backend.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Go serves the SPA and injects meta (chosen) | No new dependency (`net/http`, `html/template`, `encoding/xml`); one place for routing; previews read live data (current title, main photo); the same build runs everywhere | The page body is still rendered in the browser, so crawlers that don't run JavaScript see only the head; one database read per auction page load |
| SSR framework (Next.js, React Router framework mode) | Full HTML for every page | A Node server next to Go, a second routing layer, a rewrite of the app's data layer; outside the dependency policy |
| Prerendering / static generation | Fast, cacheable pages | Auctions change by the second and are created all the time; rebuilds per listing |
| Caddy serves `dist/` and sends only HTML routes to Go | Static files never touch Go | Routing rules split between Caddyfile and Go; the dev setup would differ more from production |
| Dynamic rendering for bots (headless browser on User-Agent) | Full HTML for crawlers | User-Agent sniffing, a headless browser in production, cloaking risk |

## Consequences

- Link previews and search results show the car. Adding another page type (e.g. seller
  profiles) is one more case in `cmd/api/seo.go`'s `pageMeta`.
- In development nothing changes (Vite serves the app); `make test-e2e-stack` runs the production
  setup (Go serving `dist/`) and checks the injected tags.
- `index.html` is sent with `Cache-Control: no-cache` and hashed assets are cached for a year, so a
  deploy takes effect at once.
- Revisit if the body content itself must be indexable (then SSR), or if the per-request auction
  read shows up in load tests (then a short cache in front of `pageMeta`).
