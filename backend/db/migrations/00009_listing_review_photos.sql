-- Listing review status and photos (catalog module).
-- The status is a plain column for now; it moves into the auction module's State pattern when
-- that is built (developer's decision, 2026-12-07). draft → pending_review → approved, or
-- → rejected → (seller edits) → pending_review again.

-- +goose Up
CREATE TYPE listing_status AS ENUM ('draft', 'pending_review', 'approved', 'rejected');

ALTER TABLE listings
    ADD COLUMN status           listing_status NOT NULL DEFAULT 'draft',
    ADD COLUMN rejection_reason text           NOT NULL DEFAULT '' CHECK (char_length(rejection_reason) <= 1000),
    ADD COLUMN submitted_at     timestamptz,                       -- last time it went to review
    ADD COLUMN reviewed_at      timestamptz,
    ADD COLUMN reviewed_by      uuid           REFERENCES users (id) ON DELETE RESTRICT,
    ADD COLUMN updated_at       timestamptz    NOT NULL DEFAULT now(),
    ADD CONSTRAINT listings_rejection_has_reason CHECK ((status = 'rejected') = (rejection_reason <> ''));

-- The admin review queue reads only pending listings, oldest first.
CREATE INDEX listings_pending_review_idx ON listings (submitted_at) WHERE status = 'pending_review';

-- Photos of a listing. The file is in Storage (local disk today) under storage_key; position
-- orders them, 0 = main photo.
CREATE TABLE listing_photos (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id   uuid        NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    storage_key  text        NOT NULL UNIQUE,
    position     integer     NOT NULL CHECK (position >= 0),
    content_type text        NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png')),
    width        integer     NOT NULL CHECK (width > 0),
    height       integer     NOT NULL CHECK (height > 0),
    size_bytes   integer     NOT NULL CHECK (size_bytes > 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    -- Checked at commit, so a reorder can move positions through each other in one transaction.
    CONSTRAINT listing_photos_position_key UNIQUE (listing_id, position) DEFERRABLE INITIALLY DEFERRED
);

-- +goose Down
DROP TABLE listing_photos;
DROP INDEX listings_pending_review_idx;
ALTER TABLE listings
    DROP CONSTRAINT listings_rejection_has_reason,
    DROP COLUMN updated_at,
    DROP COLUMN reviewed_by,
    DROP COLUMN reviewed_at,
    DROP COLUMN submitted_at,
    DROP COLUMN rejection_reason,
    DROP COLUMN status;
DROP TYPE listing_status;
