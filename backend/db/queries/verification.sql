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

-- name: PhoneTakenByOther :one
-- Whether another user has already verified @phone.
SELECT EXISTS (
    SELECT 1 FROM users WHERE phone = @phone AND id <> @user_id
);

-- name: ConfirmPhone :execrows
-- Deletes the phone code and stores the number it was sent to as the user's verified phone, in
-- one statement. A number verified by someone else in the meantime fails with a unique
-- violation (users_phone_key), and then the code is kept. 0 rows = the code was already used.
WITH used AS (
    DELETE FROM verification_codes
    WHERE verification_codes.user_id = @user_id AND channel = 'phone'
    RETURNING target
)
UPDATE users
SET phone = used.target, phone_verified_at = @now
FROM used
WHERE users.id = @user_id;

-- name: ResetPassword :execrows
-- Deletes the password reset code, sets the new password hash and logs the user out everywhere,
-- in one statement. The update only applies if the code was sent to the user's current email.
-- Receiving the code proves the user owns the address, so an unverified email becomes verified.
-- 0 rows = the code was already used (e.g. by a parallel request).
WITH used AS (
    DELETE FROM verification_codes
    WHERE verification_codes.user_id = @user_id AND channel = 'password_reset'
    RETURNING target
), logged_out AS (
    DELETE FROM sessions
    WHERE sessions.user_id = @user_id AND EXISTS (SELECT 1 FROM used)
)
UPDATE users
SET password_hash     = @password_hash,
    email_verified_at = COALESCE(email_verified_at, @now)
FROM used
WHERE users.id = @user_id AND users.email = used.target;
