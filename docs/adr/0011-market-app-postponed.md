# 0011 — Cars first: the market app is postponed, the workspace stays ready for it

- **Status:** Accepted
- **Date:** 2026-12-16 (written down then; the decision has applied since the web workspace was set up)

## Context

The platform is meant to have two sites: car auctions on `auto.bidding.md` and, later, a general
marketplace on `bidding.md`. Both would use the same accounts, auctions, bids and design system.

- The MVP has to launch by 31 December with one developer.
- A general marketplace needs its own listing forms, filters and category pages. None of that
  helps to sell the first car.
- If the car site is built with no thought for the second one, adding it later means pulling
  shared code out of a finished app.

The question is how much to prepare now. Quality attributes: time to market, modifiability.

## Decision

Build only the car site now, and keep the two seams that the second site will need.

- **One app:** `web/apps/auto`. `web/apps/market` is not created, not even as an empty scaffold.
- **Web seam:** a plain pnpm workspace (`web/pnpm-workspace.yaml`: `apps/*`, `packages/*`) with two
  shared packages:
  - `web/packages/ui`: the design-system primitives (shadcn/ui, restyled with our tokens);
  - `web/packages/api`: the RTK Query base API.
  A component goes into `packages/ui` only if it knows nothing about auctions or cars. The rest
  stays in the features of `apps/auto`.
- **Backend seam:** `catalog` is generic (listing types, category tree, prices, fees per category)
  and knows nothing about cars. `vehicle` adds the car fields.
- No Turborepo: with one app, `pnpm -r run <script>` is enough.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **One app in a workspace with two shared packages** (chosen) | All the time goes to the car site; the second app starts with the primitives and the API client | Two packages have a single user for now |
| Both apps now | The shared code is proven by two users | Twice the screens, tests and e2e runs before the deadline |
| One app, no workspace | Least configuration | Adding the second app starts with moving files and rewriting imports |
| One app that serves both sites, switched by domain | One build and one deploy | Cars and general goods share few screens; every page would branch on the site |
| Two repositories | Independent releases | The shared packages would have to be published and versioned |

## Consequences

- The market app can be added as a new folder under `web/apps`, with its own site block in Caddy
  and the same API ([architecture.md §9](../architecture.md)).
- Some shared code will still have to move then: the design tokens, `src/lib` (money, timers,
  i18n, the live socket) and parts of the `auction` feature live in `apps/auto` today. They move
  when a second user shows what is really shared, not before.
- `catalog` must stay free of car fields. A car rule belongs in `vehicle`.
- Revisit after the MVP, when the car site has real sellers.
