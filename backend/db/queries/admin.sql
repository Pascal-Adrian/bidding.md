-- Admin read side (docs/adr/0014-admin-read-side-and-event-log.md): read-only queries over the
-- tables of catalog, vehicle, auction, checkout, messaging and user for the moderation screens.
-- The only table admin writes is event_log.

-- name: AdminReviewQueue :many
-- Car listings waiting for review, oldest submission first, with what the review screen shows:
-- the car, the seller and the seller's history. reviewed_at is set on a pending listing only
-- when it was reviewed (rejected) before and resubmitted. The body type is the category.
SELECT l.id, l.title, l.description, l.currency, l.start_price_minor, l.reserve_minor,
       l.buy_now_minor, l.price_eur_minor, l.submitted_at, l.reviewed_at,
       l.auction_starts_at, l.auction_ends_at,
       c.make, c.model, c.year, c.mileage_km, c.fuel, c.gearbox, c.drivetrain,
       c.engine_cc, c.power_hp, c.color, c.vin, c.region, c.sector, c.highlights,
       cat.slug AS body,
       u.id AS seller_id, u.email AS seller_email, u.display_name AS seller_name,
       u.created_at AS seller_since,
       (SELECT count(*) FROM orders o
        WHERE o.seller_id = u.id AND o.status = 'completed')::bigint AS seller_sales
FROM listings l
JOIN cars c ON c.listing_id = l.id
JOIN categories cat ON cat.id = l.category_id
JOIN users u ON u.id = l.seller_id
WHERE l.status = 'pending_review'
ORDER BY l.submitted_at, l.id
LIMIT 200;

-- name: AdminQueuePhotos :many
-- The photos of the listings in the queue, in their order (position 0 is the main photo).
SELECT listing_id, storage_key
FROM listing_photos
WHERE listing_id = ANY(@listing_ids::uuid[])
ORDER BY listing_id, position;

-- name: AdminDeals :many
-- Finished-auction deals (one per deal thread), newest first, with what the moderators' list
-- and the deal's facts strip show: the car, both parties, the auction's state and price, the
-- buyer's latest order (its checklist progress) and the number of reported messages.
SELECT t.id AS thread_id, t.auction_id, t.listing_id, t.opened_at, t.closed_at, t.overdue_at,
       l.title, l.currency, (l.reserve_minor IS NOT NULL)::boolean AS has_reserve,
       a.state, a.ends_at, a.price_minor, a.reserve_met, coalesce(a.buyer_id = t.buyer_id, false)::boolean AS current_buyer,
       t.buyer_id, b.email AS buyer_email, b.display_name AS buyer_name,
       t.seller_id, s.email AS seller_email, s.display_name AS seller_name,
       -- No order yet (negotiation, second-chance offer) = '' and zeros.
       coalesce(o.status::text, '')::text AS order_status,
       coalesce(o.buyer_steps, 0)::smallint AS buyer_steps,
       coalesce(o.seller_steps, 0)::smallint AS seller_steps,
       o.buyer_confirmed_at, o.seller_confirmed_at, o.deadline_at,
       (SELECT count(*) FROM message_reports r JOIN messages m ON m.id = r.message_id
        WHERE m.thread_id = t.id)::bigint AS reports
FROM deal_threads t
JOIN listings l ON l.id = t.listing_id
JOIN auctions a ON a.id = t.auction_id
JOIN users b ON b.id = t.buyer_id
JOIN users s ON s.id = t.seller_id
LEFT JOIN LATERAL (
    SELECT o.status, o.buyer_steps, o.seller_steps, o.buyer_confirmed_at,
           o.seller_confirmed_at, o.deadline_at
    FROM orders o
    WHERE o.auction_id = t.auction_id AND o.buyer_id = t.buyer_id
    ORDER BY o.created_at DESC
    LIMIT 1
) o ON true
ORDER BY t.opened_at DESC, t.id
LIMIT 200;

-- name: AdminDealReports :many
-- The reports on a thread's messages, oldest first, with who reported (buyer or seller).
SELECT r.message_id, r.reporter_id, r.reason, r.reported_at,
       (CASE WHEN r.reporter_id = t.buyer_id THEN 'buyer' ELSE 'seller' END)::text AS reporter_role
FROM message_reports r
JOIN messages m ON m.id = r.message_id
JOIN deal_threads t ON t.id = m.thread_id
WHERE m.thread_id = @thread_id
ORDER BY r.reported_at, r.message_id;

-- name: AdminUsers :many
-- Accounts (deleted ones left out), newest first, one page, optionally filtered by words in
-- the email or display name (LIKE-escaped by the caller), with their deal history: completed
-- purchases and sales, and the auctions they backed out of as the buyer (auction_backouts; not
-- cancelled orders, which also come from a moderator closing the deal for the seller's fault).
SELECT u.id, u.email, u.display_name, u.role, u.created_at, u.email_verified_at,
       u.phone_verified_at, u.suspended_until,
       (SELECT count(*) FROM orders o WHERE o.buyer_id = u.id AND o.status = 'completed')::bigint AS purchases,
       (SELECT count(*) FROM orders o WHERE o.seller_id = u.id AND o.status = 'completed')::bigint AS sales,
       (SELECT count(*) FROM auction_backouts ab WHERE ab.buyer_id = u.id)::bigint AS backed_out,
       count(*) OVER () AS total
FROM users u
WHERE u.deleted_at IS NULL
  AND (sqlc.narg('query')::text IS NULL
       OR lower(u.email) LIKE '%' || sqlc.narg('query') || '%'
       OR lower(u.display_name) LIKE '%' || sqlc.narg('query') || '%')
ORDER BY u.created_at DESC, u.id
LIMIT @page_size OFFSET @page_offset;

-- name: AdminUser :one
-- One account for the suspend/reactivate checks (role, deleted).
SELECT id, role, deleted_at FROM users WHERE id = @id;

-- name: InsertEventLog :exec
INSERT INTO event_log (name, payload, logged_at) VALUES (@name, @payload, @logged_at);

-- name: ListEventLog :many
-- The newest events, before the cursor id (0 = from the newest).
SELECT id, name, payload, logged_at
FROM event_log
WHERE (@before::bigint = 0 OR id < @before::bigint)
ORDER BY id DESC
LIMIT @page_size;
