-- name: UpsertVerificationCode :exec
-- A new code replaces the user's previous one for the channel and resets the attempts.
INSERT INTO verification_codes (user_id, channel, target, code_hash, expires_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, channel) DO UPDATE
SET target     = EXCLUDED.target,
    code_hash  = EXCLUDED.code_hash,
    attempts   = 0,
    expires_at = EXCLUDED.expires_at,
    created_at = now();

-- name: UseVerificationAttempt :one
-- Spends one attempt on a code that is still valid at @now and under @max_attempts, and returns
-- it. One statement, so two parallel guesses can't both slip under the cap. No row = no usable code.
UPDATE verification_codes
SET attempts = attempts + 1
WHERE user_id = @user_id AND channel = @channel
  AND expires_at > @now AND attempts < @max_attempts::integer
RETURNING *;

-- name: ConfirmEmail :execrows
-- Deletes the email code and marks the address verified, in one statement. The update only
-- applies if the code was sent to the user's current email. 0 rows = the code was already used.
WITH used AS (
    DELETE FROM verification_codes
    WHERE verification_codes.user_id = @user_id AND channel = 'email'
    RETURNING target
)
UPDATE users
SET email_verified_at = @now
FROM used
WHERE users.id = @user_id AND users.email = used.target;
