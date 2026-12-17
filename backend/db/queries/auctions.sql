-- name: CreateAuction :execrows
-- One auction per listing: a second ListingApproved for the same listing (the bus delivers at
-- most once, but a retry could repeat it) inserts nothing.
INSERT INTO auctions (listing_id, starts_at, ends_at)
VALUES (@listing_id, @starts_at, @ends_at)
ON CONFLICT (listing_id) DO NOTHING;

-- name: GetAuctionForUpdate :one
-- Locks the auction row until the transaction ends. Every change of an auction (start, end,
-- a bid and its anti-sniping extension) takes this lock first, so they run one after another.
-- Seller, currency and sale terms (type, reserve, buy-now price) are the listing's.
SELECT sqlc.embed(auctions), sqlc.embed(listings)
FROM auctions
JOIN listings ON listings.id = auctions.listing_id
WHERE auctions.id = @id
FOR UPDATE OF auctions;

-- name: GetAuctionByID :one
SELECT sqlc.embed(auctions), sqlc.embed(listings)
FROM auctions
JOIN listings ON listings.id = auctions.listing_id
WHERE auctions.id = @id;

-- name: GetAuctionByListing :one
SELECT sqlc.embed(auctions), sqlc.embed(listings)
FROM auctions
JOIN listings ON listings.id = auctions.listing_id
WHERE auctions.listing_id = @listing_id;

-- name: UpdateAuction :exec
UPDATE auctions
SET state = @state, starts_at = @starts_at, ends_at = @ends_at, buyer_id = @buyer_id, price_minor = @price_minor,
    reserve_met = @reserve_met, has_bids = @has_bids, offer_minor = @offer_minor,
    offer_by = @offer_by, deadline_at = @deadline_at, updated_at = now()
WHERE id = @id;

-- name: ListAuctionsDue :many
-- Auctions with a deadline at or before @before: the start of a scheduled one, the end of a
-- running one, the lapse of a negotiation or second-chance offer. The three conditions match
-- the partial indexes auctions_due_to_start_idx, auctions_due_to_end_idx and
-- auctions_due_deal_idx (Postgres combines them with a BitmapOr).
SELECT id,
       (CASE WHEN state = 'scheduled' THEN starts_at
             WHEN state IN ('active', 'extended') THEN ends_at
             ELSE deadline_at END)::timestamptz AS due_at
FROM auctions
WHERE (state = 'scheduled' AND starts_at <= @before::timestamptz)
   OR (state IN ('active', 'extended') AND ends_at <= @before::timestamptz)
   OR (state IN ('negotiation', 'second_chance_offer') AND deadline_at <= @before::timestamptz);

-- name: InsertAuctionBackout :exec
-- Run in the transaction that moves the auction to buyer_backed_out. A buyer backs out of an
-- auction once: they never get the car offered again.
INSERT INTO auction_backouts (auction_id, buyer_id, by_moderator, backed_out_at)
VALUES (@auction_id, @buyer_id, @by_moderator, @backed_out_at);

-- name: ListAuctionBackouts :many
SELECT buyer_id FROM auction_backouts WHERE auction_id = @auction_id;

-- name: CreateMissingAuctions :many
-- The auctions of listings approved by @approved_before that have none: their ListingApproved
-- was lost. A window whose start has passed is moved to start at @now with the same length, so
-- the seller still gets the full time.
INSERT INTO auctions (listing_id, starts_at, ends_at)
SELECT l.id, greatest(l.auction_starts_at, @now::timestamptz),
       l.auction_ends_at + (greatest(l.auction_starts_at, @now::timestamptz) - l.auction_starts_at)
FROM listings l
WHERE l.status = 'approved' AND l.auction_starts_at IS NOT NULL
  AND coalesce(l.reviewed_at, l.updated_at) <= @approved_before::timestamptz
  AND NOT EXISTS (SELECT 1 FROM auctions a WHERE a.listing_id = l.id)
ON CONFLICT (listing_id) DO NOTHING
RETURNING listing_id;

-- name: ListOpenDeals :many
-- Auctions with a buyer whose deal is still open: a negotiation, or a sale to complete. Only
-- those last changed at or before @before.
SELECT sqlc.embed(auctions), sqlc.embed(listings)
FROM auctions
JOIN listings ON listings.id = auctions.listing_id
WHERE auctions.state IN ('negotiation', 'awaiting_completion') AND auctions.updated_at <= @before::timestamptz;

-- name: ListEndedDeals :many
-- Which of these auctions have no deal to complete any more (the buyer backed out, or the car
-- stayed unsold), last changed at or before @before, and who backed out of each.
SELECT a.id,
       ARRAY(SELECT b.buyer_id FROM auction_backouts b WHERE b.auction_id = a.id)::uuid[] AS backed_out
FROM auctions a
WHERE a.id = ANY(@auction_ids::uuid[])
  AND a.state IN ('buyer_backed_out', 'second_chance_offer', 'unsold', 'relisted')
  AND a.updated_at <= @before::timestamptz;
