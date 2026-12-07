-- A phone number proves one account: it can be verified by at most one user.

-- +goose Up
-- users.phone is only set by phone verification, so every non-null value is a verified number.
-- NULLs don't collide in a unique index, so unverified users are unaffected.
CREATE UNIQUE INDEX users_phone_key ON users (phone);

-- +goose Down
DROP INDEX users_phone_key;
