-- name: CreateNotification :one
-- The listing title is read from catalog's listings table, a read-only use of another module's
-- table like search's (ADR 0001). No row = the listing doesn't exist.
INSERT INTO notifications (id, user_id, kind, role, auction_id, listing_id, listing_title,
                           amount_minor, currency, created_at)
SELECT @id, @user_id, @kind, @role, @auction_id, l.id, l.title, sqlc.narg(amount_minor)::bigint, sqlc.narg(currency)::currency_code, @created_at
FROM listings l
WHERE l.id = @listing_id
RETURNING *;

-- name: ListNotifications :many
-- A page of the user's notifications, newest first, older than @before when it is set.
SELECT *
FROM notifications
WHERE user_id = @user_id
  AND (sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)::uuid)
ORDER BY id DESC
LIMIT @page_size::integer;

-- name: CountUnreadNotifications :one
SELECT count(*) FROM notifications WHERE user_id = @user_id AND read_at IS NULL;

-- name: MarkNotificationRead :execrows
-- Keeps the first read time when it is read again. 0 rows = not the user's notification.
UPDATE notifications
SET read_at = COALESCE(read_at, @now)
WHERE id = @id AND user_id = @user_id;

-- name: MarkAllNotificationsRead :execrows
UPDATE notifications
SET read_at = @now
WHERE user_id = @user_id AND read_at IS NULL;

-- name: GetNotificationPrefs :one
-- The recipient's switches (Settings → Notifications), read from the user module's users table:
-- a read-only use of another module's table, like the listing title above. No row = no user.
SELECT notify_outbid, notify_results, (deleted_at IS NOT NULL)::boolean AS deleted
FROM users
WHERE id = @id;
