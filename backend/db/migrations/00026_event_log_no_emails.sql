-- user.registered and user.password_reset_requested used to carry the user's email, so the event
-- log kept it after the account was deleted (ADR 0012). The events no longer have it; this
-- removes it from the rows already logged.

-- +goose Up
UPDATE event_log SET payload = payload - 'Email'
WHERE name IN ('user.registered', 'user.password_reset_requested');

-- +goose Down
-- Nothing to undo: the removed emails can't (and mustn't) be restored.
SELECT 1;
