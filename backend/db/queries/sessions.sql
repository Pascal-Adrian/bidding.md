-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at, user_agent, ip)
VALUES ($1, $2, $3, $4, $5);

-- name: GetUserBySession :one
-- The user owning a session that has not expired at @now, unless the user is suspended (their
-- sessions are deleted when the suspension starts; this also covers a session created in the
-- same moment).
SELECT sqlc.embed(users)
FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = @token_hash AND sessions.expires_at > @now
  AND (users.suspended_until IS NULL OR users.suspended_until <= @now);

-- name: DeleteSession :exec
DELETE FROM sessions
WHERE token_hash = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions
WHERE user_id = $1;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions
WHERE expires_at <= @now;

-- name: TouchSession :exec
-- Records that the session was used (for "Signed-in devices"), only when the last record is
-- older than @stale_before, so most requests write nothing.
UPDATE sessions SET last_seen_at = @now
WHERE token_hash = @token_hash AND last_seen_at < @stale_before;
