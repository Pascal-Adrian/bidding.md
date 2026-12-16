-- Notifications about deals after bidding: offers, and auctions that ended without a sale. Some
-- of them have no amount (nobody bid), so amount and currency become optional, together.

-- +goose Up
-- IF NOT EXISTS: Down leaves the values in place (Postgres can't drop an enum value).
ALTER TYPE notification_kind ADD VALUE IF NOT EXISTS 'negotiation_offer';      -- the other party made an offer
ALTER TYPE notification_kind ADD VALUE IF NOT EXISTS 'second_chance_accepted'; -- the other party accepted, your turn
ALTER TYPE notification_kind ADD VALUE IF NOT EXISTS 'auction_unsold';         -- ended with no bids (seller)
ALTER TYPE notification_kind ADD VALUE IF NOT EXISTS 'deal_declined';          -- the other party walked away
ALTER TYPE notification_kind ADD VALUE IF NOT EXISTS 'deal_expired';           -- nobody agreed in time
ALTER TYPE notification_kind ADD VALUE IF NOT EXISTS 'deal_closed';            -- a moderator closed the deal

ALTER TABLE notifications
    ALTER COLUMN amount_minor DROP NOT NULL,
    ALTER COLUMN currency DROP NOT NULL,
    ADD CONSTRAINT notifications_amount_has_currency CHECK ((amount_minor IS NULL) = (currency IS NULL));

-- +goose Down
DELETE FROM notifications
WHERE kind IN ('negotiation_offer', 'second_chance_accepted', 'auction_unsold', 'deal_declined', 'deal_expired', 'deal_closed');
ALTER TABLE notifications
    DROP CONSTRAINT notifications_amount_has_currency,
    ALTER COLUMN amount_minor SET NOT NULL,
    ALTER COLUMN currency SET NOT NULL;
