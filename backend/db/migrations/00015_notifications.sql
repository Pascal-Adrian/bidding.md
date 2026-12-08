-- In-app notifications (notification module). One row per recipient, created by the module's
-- event bus subscribers (internal/notification/events.go). The row stores the kind and its
-- parameters, not rendered text: the web app renders the copy from its locale files.

-- +goose Up
CREATE TYPE notification_kind AS ENUM (
    'outbid',              -- someone bid more than you
    'auction_won',         -- the auction ended with a buyer (reserve met or no reserve)
    'auction_sold',        -- the deal was completed
    'reserve_not_met',     -- ended below the reserve: seller and high bidder may negotiate
    'second_chance_offer'  -- the buyer backed out; the car is offered to the next bidder
);

-- What the recipient was in the auction; the same kind reads differently for each
-- ("you won" / "your car has a buyer").
CREATE TYPE notification_role AS ENUM ('bidder', 'buyer', 'seller');

CREATE TABLE notifications (
    id            uuid              PRIMARY KEY, -- UUIDv7 from Go: time-ordered, the list cursor
    user_id       uuid              NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    kind          notification_kind NOT NULL,
    role          notification_role NOT NULL,
    auction_id    uuid              NOT NULL REFERENCES auctions (id) ON DELETE RESTRICT,
    listing_id    uuid              NOT NULL REFERENCES listings (id) ON DELETE RESTRICT,
    listing_title text              NOT NULL, -- copied when created, so the list needs no join
    amount_minor  bigint            NOT NULL CHECK (amount_minor > 0), -- the bid or price, listing's currency
    currency      currency_code     NOT NULL,
    created_at    timestamptz       NOT NULL, -- when the event happened
    read_at       timestamptz
);

-- The user's list, newest first (id is time-ordered), and the unread badge.
CREATE INDEX notifications_user_idx ON notifications (user_id, id DESC);
CREATE INDEX notifications_unread_idx ON notifications (user_id) WHERE read_at IS NULL;

-- +goose Down
DROP TABLE notifications;
DROP TYPE notification_role;
DROP TYPE notification_kind;
