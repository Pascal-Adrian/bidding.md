# 0007 — Exchange rates: BNM behind a caching proxy, prices converted in the browser

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

Sellers price cars in EUR, USD or MDL, and every price is shown in EUR with the approximate
lei amount next to it ("€14,600 ≈ 293,700 lei"). That needs today's exchange rates. The
official source in Moldova is the National Bank (BNM). It publishes one rate per currency per
day as a free, public XML document (`ValCurs`/`Valute`, value per `Nominal` units, 4 decimals).
The forces are:

- *Availability* (§2): a BNM outage must not take prices off the site.
- *Performance*: a page with 24 listing cards must not call BNM 24 times.
- *Modifiability*: live bids arrive over the WebSocket ([ADR 0006](0006-websocket-for-live-updates.md)),
  and their converted amounts should not need server changes.

## Decision

The backend reads BNM through an Adapter (`internal/platform/money/bnm.Adapter`, implementing
`money.RateProvider`). The adapter sits behind a caching Proxy (`money.CachedRates`, same
interface), with these rules:

- **TTL:** rates are reused for `RATES_TTL` (1 h by default).
- **One fetch:** callers that miss at the same moment cause a single BNM request.
- **Stale on failure:** while BNM fails, the last good rates are served for up to 72 h, and BNM
  is retried at most once a minute.

The web app reads the rates once from `GET /api/rates` (decimal strings, plus the rounding
step) and converts prices itself, with `Intl.NumberFormat` for formatting. The Go conversion
helper (`ExchangeRates.Convert` / `Display`, `money.Converter`) has the same rules: exact
integer maths, EUR to the cent, lei rounded half up to 100 lei. Server-side uses go through it:
`money.Rates` for EUR comparisons, and later SEO meta and emails.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **BNM + caching proxy, conversion in the browser** (chosen) | One small endpoint; live bid amounts over the WebSocket convert with no extra fields; BNM is called about once an hour | The conversion rule exists twice (Go and TypeScript), so both must follow the documented rule |
| Converted amounts (`priceEur`, `priceMdlApprox`) in every API response and WebSocket message | The browser does no maths | Every listing, search, bid-history and live message changes; WebSocket messages carry display data |
| A commercial rates API (several currencies, real time) | Rich data | A dependency and an API key for something BNM gives for free; not the official rate Moldovans expect |
| Fixed rates in config (`money.PlaceholderRates`) | No integration | Wrong within days; still used by catalog and bidding until they move to live rates |
| Cache in Postgres instead of memory | Survives restarts | Rates are one tiny document; after a restart the first request refetches in about 50 ms. Not worth a table |

## Consequences

- One external call per hour per process. With several backend instances (later) each one
  keeps its own cache, which is acceptable for one request an hour.
- During a BNM outage prices stay visible with rates up to 72 h old. After that,
  `GET /api/rates` answers 503, and the web app should then show the original price without conversion.
- **Not changed yet:** catalog's stored `listings.price_eur_minor` (search filters and sorts on
  it) and bidding's new-account bid limit still use `money.PlaceholderRates`. Moving them to
  live rates means refreshing the stored EUR prices when the rates change. That is a follow-up
  step.
- The rule "EUR exact to the cent, lei rounded half up to 100 lei" is part of the API contract
  (`mdlRoundTo` in the response, the description in `api/openapi.yaml`).
