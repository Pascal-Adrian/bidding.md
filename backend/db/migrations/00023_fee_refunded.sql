-- A buyer fee paid after its order was cancelled (a moderator closed the deal while the buyer
-- was still on the payment page) is refunded at once: 'refunded' records that, so the
-- cancelled order doesn't show a fee the platform kept.

-- +goose Up
-- IF NOT EXISTS: Postgres can't drop an enum value (see Down), so after a down/up the value is
-- still there.
ALTER TYPE fee_status ADD VALUE IF NOT EXISTS 'refunded';

-- +goose Down
-- Removing a value from an enum means recreating the type; an unused value is harmless, so Down
-- only moves the rows that use it back to 'failed' (no money kept, as before).
UPDATE orders SET fee_status = 'failed' WHERE fee_status = 'refunded';
