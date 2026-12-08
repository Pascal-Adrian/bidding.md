-- Buy-it-now becomes an auction with a buy-now price (catalog + auction). It has a start
-- price like the other auctions and a buy-now price above it, never a reserve: a public
-- buy-now price would cap a hidden reserve and give it away. Buyers can take the buy-now
-- price until the first bid. It gets an auction window and an auction like every listing.
-- Existing buy-it-now rows (none outside development) would need a start price first.

-- +goose Up
ALTER TABLE listings
    DROP CONSTRAINT listings_schedule_needs_auction,
    DROP CONSTRAINT listings_prices_match_type,
    ADD CONSTRAINT listings_prices_match_type CHECK (
        (type = 'english_auction' AND start_price_minor IS NOT NULL
            AND reserve_minor IS NULL AND buy_now_minor IS NULL)
     OR (type = 'reserve_auction' AND start_price_minor IS NOT NULL
            AND reserve_minor > start_price_minor AND buy_now_minor IS NULL)
     OR (type = 'buy_it_now' AND start_price_minor IS NOT NULL
            AND buy_now_minor > start_price_minor AND reserve_minor IS NULL)
    );

-- Whether the auction has had a bid: the buy-now price is only available before the first.
ALTER TABLE auctions ADD COLUMN has_bids boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE auctions DROP COLUMN has_bids;

ALTER TABLE listings
    DROP CONSTRAINT listings_prices_match_type,
    ADD CONSTRAINT listings_prices_match_type CHECK (
        (type = 'english_auction' AND start_price_minor IS NOT NULL
            AND reserve_minor IS NULL AND buy_now_minor IS NULL)
     OR (type = 'reserve_auction' AND start_price_minor IS NOT NULL
            AND reserve_minor > start_price_minor AND buy_now_minor IS NULL)
     OR (type = 'buy_it_now' AND buy_now_minor IS NOT NULL
            AND start_price_minor IS NULL AND reserve_minor IS NULL)
    ),
    ADD CONSTRAINT listings_schedule_needs_auction CHECK (
        type <> 'buy_it_now' OR auction_starts_at IS NULL
    );
