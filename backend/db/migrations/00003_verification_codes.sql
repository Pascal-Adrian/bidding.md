-- One-time codes that prove a user owns an email address or phone number (user module).

-- +goose Up
CREATE TYPE verification_channel AS ENUM ('email', 'phone');

-- At most one live code per user and channel: sending a new code replaces the old row.
-- Only a SHA-256 of the code is stored. A 6-digit code has just 10^6 values, so the hash alone
-- would not stop an offline guess; the short expiry and the attempt cap are what protect it.
CREATE TABLE verification_codes (
    user_id    uuid                 NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    channel    verification_channel NOT NULL,
    target     text                 NOT NULL, -- the email address or phone number the code was sent to
    code_hash  bytea                NOT NULL,
    attempts   integer              NOT NULL DEFAULT 0, -- wrong or right guesses used so far
    expires_at timestamptz          NOT NULL,
    created_at timestamptz          NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, channel)
);

-- +goose Down
DROP TABLE verification_codes;
DROP TYPE verification_channel;
