-- Deals after bidding (auction module): the negotiation's standing offer, the deadline of a
-- negotiation or second-chance offer (the scheduler moves it to Unsold when it lapses), and
-- the buyers who backed out (a second-chance offer never goes to them). Also the 'cancelled'
-- order status, used by 00018: a new enum value can't be used in the transaction that adds it.

-- +goose Up
ALTER TABLE auctions
    ADD COLUMN offer_minor bigint CHECK (offer_minor > 0), -- negotiation: the standing offer
    ADD COLUMN offer_by    uuid   REFERENCES users (id) ON DELETE RESTRICT, -- the seller or the high bidder
    ADD COLUMN deadline_at timestamptz;                    -- negotiation / second-chance offer lapses

-- Auctions already in these states get their window from their last change.
UPDATE auctions SET deadline_at = updated_at + interval '72 hours' WHERE state = 'negotiation';
UPDATE auctions SET deadline_at = updated_at + interval '48 hours' WHERE state = 'second_chance_offer';

ALTER TABLE auctions
    ADD CONSTRAINT auctions_offer_complete CHECK ((offer_minor IS NULL) = (offer_by IS NULL)),
    ADD CONSTRAINT auctions_offer_in_negotiation CHECK (offer_minor IS NULL OR state = 'negotiation'),
    ADD CONSTRAINT auctions_deadline_matches_state CHECK (
        (deadline_at IS NOT NULL) = (state IN ('negotiation', 'second_chance_offer')));

-- For the scheduler: deals due to lapse.
CREATE INDEX auctions_due_deal_idx ON auctions (deadline_at)
    WHERE state IN ('negotiation', 'second_chance_offer');

CREATE TABLE auction_backouts (
    auction_id    uuid        NOT NULL REFERENCES auctions (id) ON DELETE RESTRICT,
    buyer_id      uuid        NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    by_moderator  boolean     NOT NULL,
    backed_out_at timestamptz NOT NULL,
    PRIMARY KEY (auction_id, buyer_id)
);

ALTER TYPE order_status ADD VALUE 'cancelled'; -- the buyer backed out (00018)

-- +goose Down
-- Remove 'cancelled' from order_status: rebuild the type (00018's Down already removed every
-- use). The CHECKs that compare status are dropped and re-added around the type change.
ALTER TABLE orders DROP CONSTRAINT orders_status_matches_fee, DROP CONSTRAINT orders_completed_confirmed;
ALTER TYPE order_status RENAME TO order_status_old;
CREATE TYPE order_status AS ENUM ('awaiting_fee', 'in_progress', 'completed');
ALTER TABLE orders
    ALTER COLUMN status DROP DEFAULT,
    ALTER COLUMN status TYPE order_status USING status::text::order_status,
    ALTER COLUMN status SET DEFAULT 'awaiting_fee';
DROP TYPE order_status_old;
ALTER TABLE orders
    ADD CONSTRAINT orders_status_matches_fee CHECK (status = 'awaiting_fee' OR fee_status = 'paid'),
    ADD CONSTRAINT orders_completed_confirmed CHECK (
        (status = 'completed') = (completed_at IS NOT NULL)
        AND (completed_at IS NULL OR (buyer_confirmed_at IS NOT NULL AND seller_confirmed_at IS NOT NULL)));

DROP TABLE auction_backouts;
DROP INDEX auctions_due_deal_idx;
ALTER TABLE auctions
    DROP CONSTRAINT auctions_deadline_matches_state,
    DROP CONSTRAINT auctions_offer_in_negotiation,
    DROP CONSTRAINT auctions_offer_complete,
    DROP COLUMN deadline_at,
    DROP COLUMN offer_by,
    DROP COLUMN offer_minor;
