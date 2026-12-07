-- Users and their login sessions (user module).

-- +goose Up
CREATE TYPE user_role AS ENUM ('user', 'admin');

CREATE TABLE users (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Stored normalized (trimmed, lower-case) by the user service; the check keeps it that way.
    email             text        NOT NULL UNIQUE CHECK (email = lower(email)),
    password_hash     text        NOT NULL, -- argon2id, "$argon2id$v=19$m=...,t=...,p=...$salt$hash"
    role              user_role   NOT NULL DEFAULT 'user',
    phone             text,                 -- set by phone verification (later step)
    email_verified_at timestamptz,          -- null = not verified
    phone_verified_at timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now()
);

-- One row per logged-in browser. The cookie holds a random token; only its SHA-256 is stored,
-- so a leaked table can't be used to log in. Logout or ban = delete the rows.
CREATE TABLE sessions (
    token_hash bytea       PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);      -- "log out everywhere", bans
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at); -- cleanup of expired sessions

-- +goose Down
DROP TABLE sessions;
DROP TABLE users;
DROP TYPE user_role;
