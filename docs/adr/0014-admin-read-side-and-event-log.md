# 0014 — The admin module is a read side, and it logs every event to Postgres

- **Status:** Accepted
- **Date:** 2026-12-11

## Context

Moderators need four screens (docs/design.md, "Admin — moderation"): the review queue with
automated checks, the finished-auction deals with their conversations and reports, the users list
with suspend/reactivate, and an event log. Every one of them combines data owned by several
modules: a queued listing needs `catalog` (listing, photos), `vehicle` (car), `user` (seller) and
`checkout` (the seller's completed sales); a deal needs `messaging`, `auction`, `checkout` and
`user`. The moderators' *actions* already exist and are owned by their modules: approve/reject in
`catalog`, deal actions in `messaging` (which drives the auction State machine and the suspend
through `user`). Modules must not import each other's internals (CLAUDE.md, modular monolith), and
the event bus delivers events at most once, in memory (architecture.md §4).

## Decision

`internal/admin` is a **read side**, like `search` (ADR 0001): its own sqlc queries
(`db/queries/admin.sql`) read the other modules' tables and it never writes them. It computes what
only the moderator screens need: the four review checks (`checks.go`) and a status per deal
(`Service.Deals`). Its only writes go through other modules' public services: suspend/reactivate
call `user.Service` through the small `admin.Accounts` port.

The **event log** is the table `event_log` (migration 00025), owned by `admin`. The event bus gets
`SubscribeEvery`: one subscription that receives every event, whatever its name, so an event added
later is logged without changing `admin`. The handler stores the event's name and its fields as
JSON (`encoding/json` of the event struct), with `eventbus.Retry`, and leaves out
`messaging.message_sent` (message text belongs in its thread, not in a second table). Moderators
read it newest first, with a keyset cursor on `id`.

## Alternatives

| Option | Pros | Cons |
|---|---|---|
| Read side + `event_log` table (chosen) | No module learns about moderator screens; one query per screen; the log survives restarts and pages cleanly | Admin's SQL depends on other modules' columns (a schema change must update `admin.sql`, caught by its repository test); the log misses events lost in a crash |
| Each module adds admin endpoints | Each module keeps its own SQL | A deal row would need four modules' calls and joining in Go; moderator concerns spread into every module |
| In-memory ring buffer for the log | No migration | Empty after every restart, no paging past the buffer |
| A subscriber per event name for the log | No eventbus change | Every new event needs a line in `admin`; easy to forget |
| An outbox table written in each publisher's transaction | No lost events | A much larger change to every publisher; the log is for moderators, not a source of truth |

## Consequences

- Moderators get one-request screens; `catalog`, `messaging` and `user` don't change for them,
  apart from `user.Service.Reactivate`.
- `SubscribeEvery` is a new bus capability (still the Observer pattern: a subscriber with a wider
  subscription). The NATS swap later maps it to a wildcard subject (`>`).
- The log keeps events after an account is deleted, so events must not carry personal data (email,
  phone), only user IDs (ADR 0012). `UserRegistered` and `PasswordResetRequested` lost their `Email`
  field for this, and migration 00026 cleaned the rows logged before.
- `event_log` grows with every event; it has no retention yet. Add a cleanup job (e.g. drop rows
  older than a year) if it gets large.
- The review checks only point the moderator at something; they never block an approval.
- Moderator-action notifications to both users are still a follow-up: the action note is posted
  in the deal's conversation, which both parties see.
