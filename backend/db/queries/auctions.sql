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

-- name: GetAuctionByID :one
SELECT sqlc.embed(auctions), listings.seller_id, listings.currency, listings.reserve_minor,
       listings.buy_now_minor
FROM auctions
JOIN listings ON listings.id = auctions.listing_id
WHERE auctions.id = @id;

-- name: GetAuctionByListing :one
SELECT sqlc.embed(auctions), listings.seller_id, listings.currency, listings.reserve_minor,
       listings.buy_now_minor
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
