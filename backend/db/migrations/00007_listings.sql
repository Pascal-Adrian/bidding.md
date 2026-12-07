-- Listings, generic core (catalog module). Car-specific fields come with the vehicle module.
-- Money columns are integer minor units (cents, bani) in the row's currency, never floats.

-- +goose Up
CREATE TYPE listing_type AS ENUM ('english_auction', 'reserve_auction', 'buy_it_now');
CREATE TYPE currency_code AS ENUM ('EUR', 'USD', 'MDL');

CREATE TABLE listings (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Users are never deleted (bans delete sessions), so a listing always keeps its seller.
    seller_id          uuid          NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    category_id        integer       NOT NULL REFERENCES categories (id) ON DELETE RESTRICT,
    type               listing_type  NOT NULL,
    title              text          NOT NULL CHECK (char_length(title) BETWEEN 1 AND 120),
    description        text          NOT NULL DEFAULT '',
    currency           currency_code NOT NULL DEFAULT 'EUR',
    start_price_minor  bigint        CHECK (start_price_minor > 0),
    reserve_minor      bigint        CHECK (reserve_minor > 0), -- hidden from buyers
    buy_now_minor      bigint        CHECK (buy_now_minor > 0),
    created_at         timestamptz   NOT NULL DEFAULT now(),
    -- The same price rules as the Go factories (internal/catalog/listing.go), so a row can't
    -- hold a combination the domain would reject.
    CONSTRAINT listings_prices_match_type CHECK (
        (type = 'english_auction' AND start_price_minor IS NOT NULL
            AND reserve_minor IS NULL AND buy_now_minor IS NULL)
     OR (type = 'reserve_auction' AND start_price_minor IS NOT NULL
            AND reserve_minor > start_price_minor AND buy_now_minor IS NULL)
     OR (type = 'buy_it_now' AND buy_now_minor IS NOT NULL
            AND start_price_minor IS NULL AND reserve_minor IS NULL)
    )
);

CREATE INDEX listings_seller_id_idx ON listings (seller_id);     -- seller dashboard
CREATE INDEX listings_category_id_idx ON listings (category_id); -- browse by category

-- +goose Down
DROP TABLE listings;
DROP TYPE currency_code;
DROP TYPE listing_type;
