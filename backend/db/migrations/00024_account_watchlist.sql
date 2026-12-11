-- My account (user module) and the watchlist.
--
-- users: a public display name and city (shown to the other party of a deal and in Settings),
-- a profile photo (storage key; '' = none), the four notification switches of Settings, and
-- deleted_at: deleting an account keeps the row (bids, listings and deals point at it) but
-- removes the personal data and the login (see DeleteAccount in db/queries/account.sql).
--
-- sessions: a public id (the token hash never leaves the server), the browser and address it
-- was opened from, and when it was last used, for "Signed-in devices".
--
-- watchlist: the auctions a user watches, by listing (a listing has one auction at a time and
-- exists before its auction does).

-- +goose Up
ALTER TABLE users
    ADD COLUMN display_name   text        NOT NULL DEFAULT '' CHECK (char_length(display_name) <= 60),
    ADD COLUMN city           text        NOT NULL DEFAULT '' CHECK (char_length(city) <= 60),
    ADD COLUMN avatar_key     text        NOT NULL DEFAULT '',
    ADD COLUMN notify_outbid  boolean     NOT NULL DEFAULT true,
    ADD COLUMN notify_watched boolean     NOT NULL DEFAULT true,
    ADD COLUMN notify_results boolean     NOT NULL DEFAULT true,
    ADD COLUMN notify_news    boolean     NOT NULL DEFAULT false,
    ADD COLUMN deleted_at     timestamptz;

ALTER TABLE sessions
    ADD COLUMN id           uuid        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    ADD COLUMN user_agent   text        NOT NULL DEFAULT '' CHECK (char_length(user_agent) <= 512),
    ADD COLUMN ip           text        NOT NULL DEFAULT '',
    ADD COLUMN last_seen_at timestamptz NOT NULL DEFAULT now();

CREATE TABLE watchlist (
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    listing_id uuid        NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, listing_id)
);

CREATE INDEX watchlist_listing_id_idx ON watchlist (listing_id); -- who watches an auction

-- +goose Down
DROP TABLE watchlist;

ALTER TABLE sessions
    DROP COLUMN last_seen_at,
    DROP COLUMN ip,
    DROP COLUMN user_agent,
    DROP COLUMN id;

ALTER TABLE users
    DROP COLUMN deleted_at,
    DROP COLUMN notify_news,
    DROP COLUMN notify_results,
    DROP COLUMN notify_watched,
    DROP COLUMN notify_outbid,
    DROP COLUMN avatar_key,
    DROP COLUMN city,
    DROP COLUMN display_name;
