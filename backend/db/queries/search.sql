-- name: SearchListings :many
-- Approved car listings matching the filters, one page, with the total match count. A filter
-- left NULL (or an empty list) doesn't filter. The card's first photo is position 0.
SELECT l.id, l.type, l.title, l.currency, l.start_price_minor, l.buy_now_minor,
       l.price_eur_minor, l.reviewed_at,
       c.make, c.model, c.year, c.mileage_km, c.region, c.sector, c.highlights,
       p.storage_key AS photo_key,
       count(*) OVER () AS total
FROM listings l
JOIN cars c ON c.listing_id = l.id
LEFT JOIN listing_photos p ON p.listing_id = l.id AND p.position = 0
WHERE l.status = 'approved'
  AND (sqlc.narg('make')::text IS NULL OR lower(c.make) = lower(sqlc.narg('make')))
  AND (sqlc.narg('model_prefix')::text IS NULL OR lower(c.model) LIKE lower(sqlc.narg('model_prefix')) || '%')
  AND (sqlc.narg('year_min')::integer IS NULL OR c.year >= sqlc.narg('year_min'))
  AND (sqlc.narg('year_max')::integer IS NULL OR c.year <= sqlc.narg('year_max'))
  AND (sqlc.narg('price_min')::bigint IS NULL OR l.price_eur_minor >= sqlc.narg('price_min'))
  AND (sqlc.narg('price_max')::bigint IS NULL OR l.price_eur_minor <= sqlc.narg('price_max'))
  AND (sqlc.narg('mileage_max')::integer IS NULL OR c.mileage_km <= sqlc.narg('mileage_max'))
  AND (cardinality(@fuels::text[]) = 0 OR c.fuel::text = ANY(@fuels::text[]))
  AND (cardinality(@gearboxes::text[]) = 0 OR c.gearbox::text = ANY(@gearboxes::text[]))
  AND (cardinality(@drivetrains::text[]) = 0 OR c.drivetrain::text = ANY(@drivetrains::text[]))
  AND (cardinality(@regions::text[]) = 0 OR c.region = ANY(@regions::text[]))
  AND (sqlc.narg('sector')::text IS NULL OR c.sector = sqlc.narg('sector'))
  AND (NOT @no_reserve::boolean OR l.type <> 'reserve_auction')
ORDER BY
  CASE WHEN @sort::text = 'price_asc' THEN l.price_eur_minor END ASC,
  CASE WHEN @sort::text = 'price_desc' THEN l.price_eur_minor END DESC,
  CASE WHEN @sort::text = 'year_desc' THEN c.year END DESC,
  CASE WHEN @sort::text = 'mileage_asc' THEN c.mileage_km END ASC,
  -- ending_soonest: approved first, auction first, until auctions have an end time.
  CASE WHEN @sort::text = 'ending_soonest' THEN l.reviewed_at END ASC,
  l.reviewed_at DESC, -- newest, and the tie-breaker for every sort
  l.id
LIMIT @page_size OFFSET @page_offset;
