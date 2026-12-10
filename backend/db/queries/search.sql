-- name: SearchListings :many
-- Approved car listings matching the filters, one page, with the total match count. A filter
-- left NULL (or an empty list) doesn't filter. The card's first photo is position 0.
-- The card CTE joins each listing's auction (none yet right after approval) and its standing
-- high bid, and derives what the tabs filter on:
--   status    upcoming (no auction yet, or scheduled) · live (active/extended) · ending_today
--             (live, ending before the next midnight in Chișinău) · results (every state after
--             the end). Cancelled auctions are left out;
--   price_eur the high bid in EUR, else the start price in EUR. A bid is in the listing's
--             currency, so it is scaled by the same rate as the stored EUR start price
--             (price_eur_minor / start_price_minor): no rates needed in SQL.
WITH card AS (
    SELECT l.id, l.type, l.title, l.currency, l.start_price_minor, l.reviewed_at,
           c.make, c.model, c.year, c.mileage_km, c.fuel, c.gearbox, c.drivetrain,
           c.region, c.sector, c.highlights,
           -- What the header's search box ("Make, model or VIN") looks in, lower-cased.
           lower(c.make || ' ' || c.model || ' ' || l.title || ' ' || c.vin) AS search_text,
           a.id AS auction_id, a.starts_at, a.ends_at,
           coalesce(hb.amount_minor, 0)::bigint AS high_bid_minor, -- 0 = no standing bid
           (CASE
               WHEN a.id IS NULL OR a.state = 'scheduled' THEN 'upcoming'
               WHEN a.state IN ('active', 'extended')
                AND a.ends_at < (date_trunc('day', now() AT TIME ZONE 'Europe/Chisinau') + interval '1 day')
                                AT TIME ZONE 'Europe/Chisinau' THEN 'ending_today'
               WHEN a.state IN ('active', 'extended') THEN 'live'
               ELSE 'results'
           END)::text AS status,
           (CASE
               WHEN hb.amount_minor IS NULL THEN l.price_eur_minor
               ELSE round(hb.amount_minor::numeric * l.price_eur_minor / l.start_price_minor)
           END)::bigint AS price_eur
    FROM listings l
    JOIN cars c ON c.listing_id = l.id
    LEFT JOIN auctions a ON a.listing_id = l.id
    LEFT JOIN LATERAL (
        SELECT b.amount_minor FROM bids b
        WHERE b.auction_id = a.id AND b.retracted_at IS NULL
        ORDER BY b.amount_minor DESC
        LIMIT 1
    ) hb ON true
    WHERE l.status = 'approved' AND (a.state IS NULL OR a.state <> 'cancelled')
)
SELECT card.id, card.type, card.title, card.currency, card.start_price_minor, card.reviewed_at,
       card.region, card.sector, card.highlights,
       card.auction_id, card.starts_at, card.ends_at, card.high_bid_minor, card.status, card.price_eur,
       p.storage_key AS photo_key,
       (sqlc.narg('viewer_id')::uuid IS NOT NULL AND EXISTS (
           SELECT 1 FROM watchlist w WHERE w.listing_id = card.id AND w.user_id = sqlc.narg('viewer_id')
       ))::boolean AS watched,
       count(*) OVER () AS total
FROM card
LEFT JOIN listing_photos p ON p.listing_id = card.id AND p.position = 0
WHERE
  -- The search box: every word (lower-cased, LIKE-escaped) appears in the make, model, title
  -- or VIN. A sequential scan over approved listings, which is fine at MVP size (no pg_trgm).
  NOT EXISTS (SELECT 1 FROM unnest(@words::text[]) AS w(word)
              WHERE card.search_text NOT LIKE '%' || w.word || '%')
  AND (sqlc.narg('make')::text IS NULL OR lower(card.make) = lower(sqlc.narg('make')))
  AND (sqlc.narg('model_prefix')::text IS NULL OR lower(card.model) LIKE lower(sqlc.narg('model_prefix')) || '%')
  AND (sqlc.narg('year_min')::integer IS NULL OR card.year >= sqlc.narg('year_min'))
  AND (sqlc.narg('year_max')::integer IS NULL OR card.year <= sqlc.narg('year_max'))
  AND (sqlc.narg('price_min')::bigint IS NULL OR card.price_eur >= sqlc.narg('price_min'))
  AND (sqlc.narg('price_max')::bigint IS NULL OR card.price_eur <= sqlc.narg('price_max'))
  AND (sqlc.narg('mileage_max')::integer IS NULL OR card.mileage_km <= sqlc.narg('mileage_max'))
  AND (cardinality(@fuels::text[]) = 0 OR card.fuel::text = ANY(@fuels::text[]))
  AND (cardinality(@gearboxes::text[]) = 0 OR card.gearbox::text = ANY(@gearboxes::text[]))
  AND (cardinality(@drivetrains::text[]) = 0 OR card.drivetrain::text = ANY(@drivetrains::text[]))
  AND (cardinality(@regions::text[]) = 0 OR card.region = ANY(@regions::text[]))
  AND (sqlc.narg('sector')::text IS NULL OR card.sector = sqlc.narg('sector'))
  AND (NOT @no_reserve::boolean OR card.type <> 'reserve_auction')
  -- My activity → Watching: only the viewer's watchlist.
  AND (NOT @watched_only::boolean OR EXISTS (
      SELECT 1 FROM watchlist w WHERE w.listing_id = card.id AND w.user_id = sqlc.narg('viewer_id')))
  -- The live tab includes the auctions ending today.
  AND (@status::text = '' OR card.status = @status::text
       OR (@status::text = 'live' AND card.status = 'ending_today'))
ORDER BY
  CASE WHEN @sort::text = 'price_asc' THEN card.price_eur END ASC,
  CASE WHEN @sort::text = 'price_desc' THEN card.price_eur END DESC,
  CASE WHEN @sort::text = 'year_desc' THEN card.year END DESC,
  CASE WHEN @sort::text = 'mileage_asc' THEN card.mileage_km END ASC,
  -- ending_soonest: running auctions by end, then upcoming ones by start (approved first while
  -- there is no auction yet), then results, the latest ended first.
  CASE WHEN @sort::text = 'ending_soonest' THEN
      CASE card.status WHEN 'results' THEN 2 WHEN 'upcoming' THEN 1 ELSE 0 END END ASC,
  CASE WHEN @sort::text = 'ending_soonest' AND card.status <> 'results' AND card.status <> 'upcoming'
       THEN card.ends_at END ASC,
  CASE WHEN @sort::text = 'ending_soonest' AND card.status = 'upcoming' THEN card.starts_at END ASC NULLS LAST,
  CASE WHEN @sort::text = 'ending_soonest' AND card.status = 'results' THEN card.ends_at END DESC,
  CASE WHEN @sort::text = 'ending_soonest' THEN card.reviewed_at END ASC,
  card.reviewed_at DESC, -- newest, and the tie-breaker for every sort
  card.id
LIMIT @page_size OFFSET @page_offset;

-- name: GetAuctionView :one
-- The public auction page: the auction, its listing and car, the seller's verification, and
-- the bids in short. Read-only, like the search above (ADR 0001). The hidden reserve never
-- leaves the query: only whether there is one (has_reserve) and whether the high bid reached it
-- (reserve_met; after the end, the auction's own reserve_met). Cancelled auctions are not public.
SELECT a.id, a.listing_id, a.state, a.starts_at, a.ends_at,
       l.type, l.title, l.description, l.currency, l.start_price_minor, l.buy_now_minor,
       c.make, c.model, c.year, c.mileage_km, c.fuel, c.gearbox, c.drivetrain, c.engine_cc,
       c.power_hp, c.color, c.vin, c.steering, c.region, c.sector, c.highlights,
       cat.name AS body,
       (u.email_verified_at IS NOT NULL)::boolean AS seller_email_verified,
       (u.phone_verified_at IS NOT NULL)::boolean AS seller_phone_verified,
       u.created_at AS seller_since,
       coalesce(hb.amount_minor, 0)::bigint AS high_bid_minor, -- 0 = no standing bid
       (l.reserve_minor IS NOT NULL)::boolean AS has_reserve,
       (CASE
           WHEN l.reserve_minor IS NULL THEN false
           WHEN a.reserve_met IS NOT NULL THEN a.reserve_met
           ELSE coalesce(hb.amount_minor >= l.reserve_minor, false)
       END)::boolean AS reserve_met,
       (SELECT count(*) FROM bids b WHERE b.auction_id = a.id AND b.retracted_at IS NULL) AS bid_count,
       (SELECT count(DISTINCT b.bidder_id) FROM bids b WHERE b.auction_id = a.id AND b.retracted_at IS NULL) AS bidder_count
FROM auctions a
JOIN listings l ON l.id = a.listing_id
JOIN cars c ON c.listing_id = l.id
JOIN categories cat ON cat.id = l.category_id
JOIN users u ON u.id = l.seller_id
LEFT JOIN LATERAL (
    SELECT b.amount_minor FROM bids b
    WHERE b.auction_id = a.id AND b.retracted_at IS NULL
    ORDER BY b.amount_minor DESC
    LIMIT 1
) hb ON true
WHERE a.id = @id AND a.state <> 'cancelled';

-- name: MyBids :many
-- My activity → My bids: every auction the user has a standing (not retracted) bid on, with
-- the user's highest bid, the auction's high bid and whether the user holds it, newest
-- activity first: running auctions by end, then the ended ones, latest first. At most 200.
WITH mine AS (
    SELECT b.auction_id, max(b.amount_minor)::bigint AS my_bid_minor, max(b.placed_at)::timestamptz AS last_bid_at
    FROM bids b
    WHERE b.bidder_id = @user_id AND b.retracted_at IS NULL
    GROUP BY b.auction_id
)
SELECT a.id AS auction_id, a.listing_id, a.state, a.starts_at, a.ends_at,
       (a.buyer_id IS NOT NULL AND a.buyer_id = @user_id)::boolean AS is_buyer,
       coalesce(a.price_minor, 0)::bigint AS price_minor,
       l.title, l.currency, c.highlights,
       m.my_bid_minor, m.last_bid_at,
       coalesce(hb.amount_minor, 0)::bigint AS high_bid_minor,
       (hb.bidder_id IS NOT NULL AND hb.bidder_id = @user_id)::boolean AS leading,
       coalesce(p.storage_key, '')::text AS photo_key
FROM mine m
JOIN auctions a ON a.id = m.auction_id
JOIN listings l ON l.id = a.listing_id
JOIN cars c ON c.listing_id = l.id
LEFT JOIN LATERAL (
    SELECT b.amount_minor, b.bidder_id FROM bids b
    WHERE b.auction_id = a.id AND b.retracted_at IS NULL
    ORDER BY b.amount_minor DESC, b.placed_at
    LIMIT 1
) hb ON true
LEFT JOIN listing_photos p ON p.listing_id = l.id AND p.position = 0
ORDER BY (a.state IN ('scheduled', 'active', 'extended')) DESC,
         CASE WHEN a.state IN ('scheduled', 'active', 'extended') THEN a.ends_at END ASC,
         a.ends_at DESC
LIMIT 200;

-- name: MyCars :many
-- My activity → My cars: every listing of the seller, any status, with its auction (if one
-- exists) and the auction's high bid and bid count; newest first. At most 200.
SELECT l.id AS listing_id, l.status, l.rejection_reason, l.title, l.currency, l.start_price_minor,
       l.created_at, c.highlights,
       a.id AS auction_id, a.state AS auction_state, a.starts_at, a.ends_at,
       coalesce(a.price_minor, 0)::bigint AS price_minor,
       coalesce(hb.amount_minor, 0)::bigint AS high_bid_minor,
       coalesce(hb.bids, 0)::int AS bid_count,
       coalesce(p.storage_key, '')::text AS photo_key
FROM listings l
JOIN cars c ON c.listing_id = l.id
LEFT JOIN auctions a ON a.listing_id = l.id
LEFT JOIN LATERAL (
    SELECT max(b.amount_minor) AS amount_minor, count(*) AS bids FROM bids b
    WHERE b.auction_id = a.id AND b.retracted_at IS NULL
) hb ON true
LEFT JOIN listing_photos p ON p.listing_id = l.id AND p.position = 0
WHERE l.seller_id = @seller_id
ORDER BY l.created_at DESC
LIMIT 200;

-- name: SitemapAuctions :many
-- sitemap.xml: every public auction page (the same rule as GetAuctionView: not cancelled),
-- most recently changed first, at most @max_rows.
SELECT a.id, a.updated_at
FROM auctions a
WHERE a.state <> 'cancelled'
ORDER BY a.updated_at DESC
LIMIT @max_rows;
