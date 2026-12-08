-- The auction window of a listing (catalog): the seller proposes it with the listing, the
-- admin confirms or changes it on approval, and the auction module copies it into its
-- auctions row (ListingApproved). NULL = no proposal yet (the defaults are applied at
-- approval); always NULL for buy-it-now listings, which have no auction.

-- +goose Up
ALTER TABLE listings
    ADD COLUMN auction_starts_at timestamptz,
    ADD COLUMN auction_ends_at   timestamptz,
    ADD CONSTRAINT listings_schedule_complete CHECK (
        (auction_starts_at IS NULL) = (auction_ends_at IS NULL)
        AND auction_ends_at > auction_starts_at
    ),
    ADD CONSTRAINT listings_schedule_needs_auction CHECK (
        type <> 'buy_it_now' OR auction_starts_at IS NULL
    );

-- +goose Down
ALTER TABLE listings
    DROP CONSTRAINT listings_schedule_needs_auction,
    DROP CONSTRAINT listings_schedule_complete,
    DROP COLUMN auction_ends_at,
    DROP COLUMN auction_starts_at;
