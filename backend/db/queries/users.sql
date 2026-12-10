-- name: CreateUser :one
-- Returns no row when the email is taken. ON CONFLICT instead of a unique-violation error
-- keeps a surrounding transaction usable.
INSERT INTO users (email, password_hash)
VALUES ($1, $2)
ON CONFLICT (email) DO NOTHING
RETURNING *;

-- name: GetUserByEmail :one
-- A deleted account is never found: it can't log in or reset its password.
SELECT * FROM users
WHERE email = $1 AND deleted_at IS NULL;

-- name: SetUserRole :execrows
-- Development only (POST /api/dev/users/admin): there is no admin screen for roles yet.
UPDATE users SET role = @role WHERE email = @email AND deleted_at IS NULL;

-- name: SuspendUser :execrows
-- Suspends the user until @until, or keeps a running suspension that lasts longer: a shorter
-- suspension never cuts a longer one.
UPDATE users SET suspended_until = GREATEST(suspended_until, @until::timestamptz) WHERE id = @id;
