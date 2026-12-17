-- name: GetBidContext :one
-- What a bid is checked against, besides the auction itself: the listing's currency, start
-- price and its category's slug path from the root (increments are per category).
WITH RECURSIVE path AS (
    SELECT c.id, c.parent_id, c.slug, 0 AS depth
    FROM categories c
    WHERE c.id = (SELECT l.category_id FROM auctions a JOIN listings l ON l.id = a.listing_id WHERE a.id = @auction_id)
  UNION ALL
    SELECT c.id, c.parent_id, c.slug, p.depth + 1
    FROM categories c
    JOIN path p ON c.id = p.parent_id
)
SELECT l.currency, l.start_price_minor,
       (SELECT array_agg(path.slug ORDER BY path.depth DESC) FROM path)::text[] AS category_path
FROM auctions a
JOIN listings l ON l.id = a.listing_id
WHERE a.id = @auction_id;

-- name: ListAuctionBids :many
-- Every bid of an auction, retracted ones included, in the order they were placed.
SELECT * FROM bids WHERE auction_id = @auction_id ORDER BY placed_at, id;

-- name: InsertBid :exec
-- The ID comes from the PlaceBid command (a UUIDv7), so the log and replay know it.
INSERT INTO bids (id, auction_id, bidder_id, amount_minor, placed_at)
VALUES (@id, @auction_id, @bidder_id, @amount_minor, @placed_at);

-- name: RetractBid :execrows
UPDATE bids SET retracted_at = @retracted_at WHERE id = @id AND retracted_at IS NULL;

-- name: InsertBidCommand :exec
INSERT INTO bid_commands (auction_id, kind, issued_by, bid_id, amount_minor, executed_at)
VALUES (@auction_id, @kind, @issued_by, @bid_id, sqlc.narg(amount_minor), @executed_at);

-- name: ListBidCommands :many
-- The command log of an auction, in execution order (Replay).
SELECT * FROM bid_commands WHERE auction_id = @auction_id ORDER BY seq;

-- name: GetHighBid :one
-- The auction's high bid when it ends: the highest bid not retracted; the earlier one on a tie.
SELECT bidder_id, amount_minor FROM bids
WHERE auction_id = @auction_id AND retracted_at IS NULL
ORDER BY amount_minor DESC, placed_at, id
LIMIT 1;

-- name: GetNextBid :one
-- The best standing bid from a bidder not in @exclude (buyers who backed out, the seller): who
-- a second-chance offer goes to, at their highest bid. The earlier one on a tie. Nobody banned
-- from bidding either: a bidder who backed out of any auction (ADR 0019).
SELECT bidder_id, amount_minor FROM bids
WHERE bids.auction_id = @auction_id AND retracted_at IS NULL
  AND NOT (bidder_id = ANY (@exclude::uuid[]))
  AND NOT EXISTS (SELECT 1 FROM auction_backouts b WHERE b.buyer_id = bids.bidder_id)
ORDER BY amount_minor DESC, placed_at, id
LIMIT 1;

-- name: LockBidder :one
-- Read-locks the bidder's users row for the bid's transaction and tells whether the account
-- still exists (not deleted; verification comes from the session). Account deletion locks the
-- same row FOR UPDATE and then counts leading bids, so the two are serialized: a bid either commits
-- first (and blocks the deletion) or waits and sees the deleted account (and is refused).
-- Also tells whether they ever backed out of a won auction (auction_backouts, written by the
-- auction module): such a buyer is banned from bidding (ADR 0019). No row: unknown bidder.
SELECT (u.deleted_at IS NULL)::boolean AS active,
       EXISTS (SELECT 1 FROM auction_backouts b WHERE b.buyer_id = u.id)::boolean AS backed_out
FROM users u
WHERE u.id = @id
FOR SHARE;
