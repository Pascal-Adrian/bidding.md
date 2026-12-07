-- Auctions (auction module): the selling lifecycle of an approved listing, State pattern in
-- internal/auction/state.go. Review (draft → pending_review → approved/rejected) stays in
-- listings.status (catalog); an auction row is created when a listing is approved, so it
-- starts at 'scheduled' (ADR 0002). One auction per listing: relisting clones the listing.
-- Seller and currency are the listing's (joined, not copied).

-- +goose Up
CREATE TYPE auction_state AS ENUM (
    'scheduled', 'active', 'extended', 'ended',
    'awaiting_completion', 'negotiation', 'buyer_backed_out', 'second_chance_offer',
    'sold', 'unsold', 'relisted', 'cancelled'
);

CREATE TABLE auctions (
    id           uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Only editable (draft/rejected) listings can be deleted, and they never have an auction.
    listing_id   uuid          NOT NULL UNIQUE REFERENCES listings (id) ON DELETE RESTRICT,
    state        auction_state NOT NULL DEFAULT 'scheduled',
    starts_at    timestamptz   NOT NULL,
    ends_at      timestamptz   NOT NULL, -- moves later with each anti-sniping extension
    -- Set when the auction ends with bids: the high bidder and the high bid, in the listing's
    -- currency (minor units). Later the agreed price, or the next bidder after a second-chance
    -- offer.
    buyer_id     uuid          REFERENCES users (id) ON DELETE RESTRICT,
    price_minor  bigint        CHECK (price_minor > 0),
    reserve_met  boolean,      -- NULL until the auction ends
    created_at   timestamptz   NOT NULL DEFAULT now(),
    updated_at   timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT auctions_ends_after_start CHECK (ends_at > starts_at),
    CONSTRAINT auctions_buyer_has_price CHECK ((buyer_id IS NULL) = (price_minor IS NULL)),
    -- The same rules as the states in Go: nothing is decided before the end, and every state
    -- after a sale was agreed has a buyer.
    CONSTRAINT auctions_outcome_matches_state CHECK (
        (state IN ('scheduled', 'active', 'extended', 'cancelled')
            AND buyer_id IS NULL AND reserve_met IS NULL)
     OR (state IN ('awaiting_completion', 'negotiation', 'buyer_backed_out',
                   'second_chance_offer', 'sold')
            AND buyer_id IS NOT NULL AND reserve_met IS NOT NULL)
     OR (state IN ('ended', 'unsold', 'relisted') AND reserve_met IS NOT NULL)
    )
);

-- For the scheduler (next step): auctions due to start, and running auctions due to end.
CREATE INDEX auctions_due_to_start_idx ON auctions (starts_at) WHERE state = 'scheduled';
CREATE INDEX auctions_due_to_end_idx ON auctions (ends_at) WHERE state IN ('active', 'extended');

-- +goose Down
DROP TABLE auctions;
DROP TYPE auction_state;
