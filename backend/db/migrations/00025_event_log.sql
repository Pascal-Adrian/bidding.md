-- Event log (admin module): every event published on the event bus, as the admin's Event log
-- tab shows it. Written only by admin's subscriber (one row per delivered event, at most once:
-- the bus doesn't redeliver), read newest first. The payload is the event struct as JSON.

-- +goose Up
CREATE TABLE event_log (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY, -- newest first = id DESC
    name       text        NOT NULL CHECK (name <> ''),              -- EventName(), e.g. auction.ended
    payload    jsonb       NOT NULL,
    logged_at  timestamptz NOT NULL
);

-- +goose Down
DROP TABLE event_log;
