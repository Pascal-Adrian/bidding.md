-- Placeholder so `sqlc generate` has at least one query (it refuses to run without any).
-- Remove once the first real module adds its queries.

-- name: Ping :one
SELECT 1::int AS ok;
