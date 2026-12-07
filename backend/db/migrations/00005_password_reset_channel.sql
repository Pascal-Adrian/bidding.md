-- Password reset codes reuse verification_codes: same 6 digits, expiry and attempt cap, one live
-- code per user, and hashCode binds each code to its channel so it can't be used elsewhere.

-- +goose Up
-- IF NOT EXISTS: Postgres can't drop an enum value (see Down), so after a down/up the value is
-- still there.
ALTER TYPE verification_channel ADD VALUE IF NOT EXISTS 'password_reset';

-- +goose Down
-- Removing a value from an enum means recreating the type; an unused value is harmless, so Down
-- only removes the rows that use it.
DELETE FROM verification_codes WHERE channel = 'password_reset';
