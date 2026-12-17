-- 'refund_due': the platform owes the buyer their paid fee back, because a moderator closed the
-- deal. It is set in the UPDATE that cancels the order, so the refund can't be forgotten if the
-- process stops before the provider is called. Used by 00029: a new enum value can't be used in
-- the transaction that adds it.

-- +goose Up
-- IF NOT EXISTS: Down leaves the value in place (Postgres can't drop an enum value).
ALTER TYPE fee_status ADD VALUE IF NOT EXISTS 'refund_due' BEFORE 'refunded';

-- +goose Down
-- 00029's Down already moved the rows that used the value; an unused value is harmless.
SELECT 1;
