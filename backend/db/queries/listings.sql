-- name: CreateListing :one
INSERT INTO listings (seller_id, category_id, type, title, description, currency,
                      start_price_minor, reserve_minor, buy_now_minor, price_eur_minor,
                      auction_starts_at, auction_ends_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: GetListing :one
SELECT * FROM listings WHERE id = $1;

-- name: UpdateListing :one
-- Only the seller, and only while the listing is a draft or was rejected.
UPDATE listings
SET category_id = @category_id, type = @type, title = @title, description = @description,
    currency = @currency, start_price_minor = @start_price_minor, reserve_minor = @reserve_minor,
    buy_now_minor = @buy_now_minor, price_eur_minor = @price_eur_minor,
    auction_starts_at = @auction_starts_at, auction_ends_at = @auction_ends_at, updated_at = now()
WHERE id = @id AND seller_id = @seller_id AND status IN ('draft', 'rejected')
RETURNING *;

-- name: DeleteListing :execrows
DELETE FROM listings
WHERE id = @id AND seller_id = @seller_id AND status IN ('draft', 'rejected');

-- name: SubmitListing :one
-- Draft or rejected → pending_review, if it has at least @min_photos photos. Run it after
-- LockEditableListing in the same transaction: the photo count is read from the statement's
-- snapshot, and a photo delete doesn't change the listings row, so without the lock a delete
-- that commits while this UPDATE waits would still be counted.
UPDATE listings
SET status = 'pending_review', rejection_reason = '', submitted_at = now(), updated_at = now()
WHERE listings.id = @id AND listings.seller_id = @seller_id AND listings.status IN ('draft', 'rejected')
  AND (SELECT count(*) FROM listing_photos p WHERE p.listing_id = listings.id) >= @min_photos::integer
RETURNING *;

-- name: ReviewListing :one
-- pending_review → approved or rejected. No row: the listing isn't waiting for review.
-- Approval passes the confirmed auction window; NULL (reject, buy-it-now) keeps the column.
UPDATE listings
SET status = @status, rejection_reason = @rejection_reason, reviewed_at = now(),
    reviewed_by = @reviewed_by, updated_at = now(),
    auction_starts_at = coalesce(sqlc.narg('auction_starts_at'), auction_starts_at),
    auction_ends_at = coalesce(sqlc.narg('auction_ends_at'), auction_ends_at)
WHERE id = @id AND status = 'pending_review'
RETURNING *;

-- name: ListListingsBySeller :many
SELECT * FROM listings WHERE seller_id = $1 ORDER BY created_at DESC;

-- name: ListListingsByStatus :many
-- Oldest submission first (the review queue); never-submitted drafts by creation time.
SELECT * FROM listings WHERE status = $1
ORDER BY submitted_at NULLS LAST, created_at
LIMIT 200;

-- name: LockEditableListing :one
-- Locks the seller's draft or rejected listing until the transaction ends, so photo changes,
-- submit and delete of one listing run one after another. No row: the listing isn't
-- editable, isn't theirs or doesn't exist.
SELECT id FROM listings
WHERE id = @id AND seller_id = @seller_id AND status IN ('draft', 'rejected')
FOR UPDATE;

-- name: LockSeller :one
-- Read-locks the seller's users row in the submit transaction and tells whether the account
-- still exists (not deleted). Serialized with account deletion like LockBidder (bids.sql).
-- No row: false.
SELECT (u.deleted_at IS NULL)::boolean AS seller_active
FROM users u
WHERE u.id = @id
FOR SHARE;

-- name: ListForeignPrices :many
-- Every listing not priced in EUR, with its stored EUR price (RatesJob converts them again).
SELECT id, currency, start_price_minor, price_eur_minor FROM listings
WHERE currency <> 'EUR' AND start_price_minor IS NOT NULL;

-- name: UpdateEURPrices :execrows
-- Stores new EUR prices in one statement: element i of each array is one listing. A listing
-- whose price was edited since it was read is left alone: the edit converted it already.
UPDATE listings l
SET price_eur_minor = u.eur
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@currencies::text[]) AS currency,
             unnest(@starts::bigint[]) AS start, unnest(@eurs::bigint[]) AS eur) u
WHERE l.id = u.id AND l.currency::text = u.currency AND l.start_price_minor = u.start;
