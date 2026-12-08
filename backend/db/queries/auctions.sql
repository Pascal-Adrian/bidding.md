-- name: CreateAuction :execrows
-- One auction per listing: a second ListingApproved for the same listing (the bus delivers at
-- most once, but a retry could repeat it) inserts nothing.
INSERT INTO auctions (listing_id, starts_at, ends_at)
VALUES (@listing_id, @starts_at, @ends_at)
ON CONFLICT (listing_id) DO NOTHING;

-- name: GetAuctionForUpdate :one
-- Locks the auction row until the transaction ends. Every change of an auction (start, end,
-- a bid and its anti-sniping extension) takes this lock first, so they run one after another.
-- Seller, currency, the hidden reserve and the buy-now price are the listing's.
SELECT sqlc.embed(auctions), listings.seller_id, listings.currency, listings.reserve_minor,
       listings.buy_now_minor
FROM auctions
JOIN listings ON listings.id = auctions.listing_id
WHERE auctions.id = @id
FOR UPDATE OF auctions;

-- name: GetAuctionByListing :one
SELECT sqlc.embed(auctions), listings.seller_id, listings.currency, listings.reserve_minor,
       listings.buy_now_minor
FROM auctions
JOIN listings ON listings.id = auctions.listing_id
WHERE auctions.listing_id = @listing_id;

-- name: UpdateAuction :exec
UPDATE auctions
SET state = @state, ends_at = @ends_at, buyer_id = @buyer_id, price_minor = @price_minor,
    reserve_met = @reserve_met, has_bids = @has_bids, updated_at = now()
WHERE id = @id;

-- name: ListAuctionsDue :many
-- Auctions with a deadline at or before @before: the start of a scheduled one, the end of a
-- running one. The two conditions match the partial indexes auctions_due_to_start_idx and
-- auctions_due_to_end_idx (Postgres combines them with a BitmapOr).
SELECT id,
       (CASE WHEN state = 'scheduled' THEN starts_at ELSE ends_at END)::timestamptz AS due_at
FROM auctions
WHERE (state = 'scheduled' AND starts_at <= @before::timestamptz)
   OR (state IN ('active', 'extended') AND ends_at <= @before::timestamptz);
