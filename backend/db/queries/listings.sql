-- name: CreateListing :one
INSERT INTO listings (seller_id, category_id, type, title, description, currency,
                      start_price_minor, reserve_minor, buy_now_minor)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetListing :one
SELECT * FROM listings WHERE id = $1;
