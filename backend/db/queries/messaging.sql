-- name: OpenThread :one
-- Opens the thread for an auction and buyer, or returns the existing one (an accepted
-- negotiation publishes AuctionWon for the same buyer: same thread). The no-op update makes
-- RETURNING give the row in both cases.
INSERT INTO deal_threads (auction_id, listing_id, seller_id, buyer_id, opened_at)
VALUES (@auction_id, @listing_id, @seller_id, @buyer_id, @opened_at)
ON CONFLICT ON CONSTRAINT deal_threads_auction_buyer_key
DO UPDATE SET auction_id = EXCLUDED.auction_id
RETURNING *;

-- name: GetThread :one
SELECT * FROM deal_threads WHERE id = @id;

-- name: ListThreadsForUser :many
-- The user's threads (as buyer or seller), newest first.
SELECT * FROM deal_threads
WHERE seller_id = @user_id OR buyer_id = @user_id
ORDER BY opened_at DESC, id DESC
LIMIT 100;

-- name: ListThreadsForAdmin :many
-- Every thread for moderators, newest first, with how many reports its messages got; optionally
-- only overdue ones or only ones with reports.
SELECT sqlc.embed(t),
       (SELECT count(*) FROM message_reports r JOIN messages m ON m.id = r.message_id
        WHERE m.thread_id = t.id)::int AS report_count
FROM deal_threads t
WHERE (NOT @overdue_only::boolean OR t.overdue_at IS NOT NULL)
  AND (NOT @reported_only::boolean OR EXISTS (
        SELECT 1 FROM message_reports r JOIN messages m ON m.id = r.message_id WHERE m.thread_id = t.id))
ORDER BY t.opened_at DESC, t.id DESC
LIMIT 100;

-- name: ListThreadsOfAuctions :many
-- Every thread of these auctions, closed ones included (RecoveryJob).
SELECT * FROM deal_threads WHERE auction_id = ANY(@auction_ids::uuid[]);

-- name: CloseThreads :exec
-- Makes the auction's open threads read-only: all of them, or only @buyer_id's.
UPDATE deal_threads
SET closed_at = @now
WHERE auction_id = @auction_id AND closed_at IS NULL
  AND (sqlc.narg(buyer_id)::uuid IS NULL OR buyer_id = sqlc.narg(buyer_id));

-- name: FlagThreadOverdue :exec
UPDATE deal_threads
SET overdue_at = @now
WHERE auction_id = @auction_id AND buyer_id = @buyer_id AND overdue_at IS NULL;

-- name: InsertMessage :one
INSERT INTO messages (thread_id, author_id, author_role, body, created_at)
VALUES (@thread_id, @author_id, @author_role, @body, @created_at)
RETURNING *;

-- name: ListMessages :many
-- The thread's newest 500 messages (deal threads are short), newest first so the cap drops the
-- oldest ones, never the latest; the repository reverses them to oldest first. Each comes with
-- how many times it was reported.
SELECT sqlc.embed(m),
       (SELECT count(*) FROM message_reports r WHERE r.message_id = m.id)::int AS report_count
FROM messages m
WHERE m.thread_id = @thread_id
ORDER BY m.created_at DESC, m.id DESC
LIMIT 500;

-- name: GetMessage :one
SELECT * FROM messages WHERE id = @id;

-- name: InsertReport :execrows
-- 0 rows when the user already reported this message.
INSERT INTO message_reports (message_id, reporter_id, reason, reported_at)
VALUES (@message_id, @reporter_id, @reason, @reported_at)
ON CONFLICT DO NOTHING;

-- name: InsertModeratorAction :one
INSERT INTO moderator_actions (thread_id, moderator_id, action, target_user_id, note, until_at, taken_at)
VALUES (@thread_id, @moderator_id, @action, sqlc.narg(target_user_id), @note, sqlc.narg(until_at), @taken_at)
RETURNING *;

-- name: ListModeratorActions :many
SELECT * FROM moderator_actions WHERE thread_id = @thread_id ORDER BY taken_at, id;
