-- name: CreateUser :one
-- Returns no row when the email is taken. ON CONFLICT instead of a unique-violation error
-- keeps a surrounding transaction usable.
INSERT INTO users (email, password_hash)
VALUES ($1, $2)
ON CONFLICT (email) DO NOTHING
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users
WHERE email = $1;
