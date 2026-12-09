-- Suspensions (user module): a moderator suspends a user until a time (messaging's moderator
-- actions). Until then the user can't log in, and existing sessions are deleted when the
-- suspension starts. NULL or a past time = not suspended.

-- +goose Up
ALTER TABLE users ADD COLUMN suspended_until timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN suspended_until;
