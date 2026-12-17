# 0006 — WebSocket for live auction updates (not SSE, not polling)

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

A browser on an auction page has to show a new bid, a countdown moved by anti-sniping, and the
end of the auction as they happen. The quality attribute is *Performance / latency* (§2): live
bids must feel instant, and a buyer must never bid against a stale price in the last 2 minutes.
Deal messaging and in-app notifications (MVP scope) need the same kind of server → browser
push to logged-in users.

Constraints:

- One Go backend process (modular monolith). The events already exist on the in-process bus
  (`bidding.BidPlaced`, `auction.AuctionExtended`, `auction.AuctionEnded`).
- Same origin everywhere: the Vite proxy in dev and Caddy in prod forward `/api` and `/ws`.
  Sessions are an httpOnly cookie.
- Every `/api` route has a chi `middleware.Timeout` (10 s) and the server has 15 s read/write
  timeouts. A long-lived connection must not go through them.
- Dependency policy: a library only after review. `github.com/coder/websocket` was already on
  the approved list. SSE and polling would need none.
- Load: at most a few hundred watchers at once for the MVP. Most of them are idle, and a burst
  comes in the last minutes of an auction.

## Decision

Live updates go over **one WebSocket per browser tab** at `GET /ws`, built on
`github.com/coder/websocket` v1.8.16:

- `internal/platform/ws.Hub` holds the connections. A browser joins and leaves topics with JSON
  messages (`{"type":"subscribe","topic":"auction:<id>"}`), and `Hub.Broadcast(topic, msg)`
  fans out. The hub knows nothing about auctions.
- `internal/live` subscribes to the three events on the bus and broadcasts them to the
  auction's topic. It also decides which topics a browser may join.
- `/ws` is mounted outside `/api` and its `Timeout` groups. net/http clears the connection
  deadlines when the socket is hijacked, so the server timeouts don't apply either (guarded by
  `TestHub_OutlivesServerTimeouts`).
- Origin check: the library accepts only `Origin == Host`, plus `CORS_ALLOWED_ORIGINS`. This
  matters because a WebSocket ignores CORS and would otherwise carry the session cookie for any
  site.
- Each connection has its own send queue. A browser that doesn't keep up is disconnected and
  reconnects, so the bus is never blocked.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| **WebSocket** (chosen) | Push within milliseconds. Both directions on one connection: subscribe/unsubscribe now, typing indicators and read receipts for deal messages later. One socket per tab for any number of auctions. Ping/pong finds dead clients | A library (zero dependencies, approved). Hijacked connections are invisible to `http.Server.Shutdown`, so the hub closes them itself. Proxies must forward the upgrade (Vite and Caddy do). No automatic reconnect: the client writes it |
| Server-Sent Events | Standard library only (`http.Flusher`). The browser's `EventSource` reconnects by itself and resends `Last-Event-ID`. Plain HTTP | One direction: changing subscriptions means a new request (or a new stream per auction). Under HTTP/1.1, browsers allow about 6 connections per origin, shared by all tabs. Our server `WriteTimeout` would need a per-request override (`ResponseController`). Messaging would need a second channel for client → server anyway |
| Short polling (`GET …/bids` every 2–5 s) | Nothing new: reuses the bid history endpoint and RTK Query's `pollingInterval`. Works through any proxy | Up to one interval late. In the last 2 minutes that is the difference between seeing a bid and being sniped. Every watcher hits Postgres every few seconds, even when nothing happens. Doesn't scale to notifications |
| Long polling | No library. Lower latency than short polling | Reconnect after every message. Ordering and missed messages between requests to handle. All the cost of SSE with none of its browser support |

## Consequences

- Live price, countdown and end reach the browser about as fast as the bus delivers them.
  The frontend pushes them into the RTK Query cache with `onCacheEntryAdded` on the auction
  query.
- Delivery is **at most once**, like the bus. A browser that was disconnected (network drop,
  slow-client kick, deploy) misses what happened meanwhile. So the client **refetches the
  auction and bid history after every (re)connect** and treats messages only as
  "something changed" hints with the new values. Postgres stays the source of truth.
  (Checked 2026-12-14: the client subscribes again after a reconnect but the refetch is not built
  yet; a missed bid shows with the next message.)
- Messages carry no bidder IDs. Bidder numbers come from the history endpoint, refetched on
  `bid_placed` and `bid_retracted` (pushed since 2026-12-16, as is `auction_started`).
- The hub keeps everything in one process's memory. With more than one backend instance, a
  broadcast would reach only that instance's browsers. Moving the bus to NATS (planned,
  modifiability) fixes this, because every instance's `live` would receive every event.
- Private topics (deal threads now, notifications `user:<id>` planned) need the session at connect
  time and an `AllowTopic` that checks the caller. That is why `AllowTopic` is a function supplied by the module rather than a fixed rule.
  Done for deal threads ([ADR 0010](0010-deal-messaging.md)): `AllowTopic` gets the upgrade
  request's context (the caller from `OptionalAuth`) and is checked per subscribe and again at
  every ping (30 s), when `KeepOpen` also closes sockets whose session has ended.
- Revisit if most clients turn out to be read-only and behind proxies that break upgrades.
  SSE would then be the fallback, with the same `live` subscriber behind it.
