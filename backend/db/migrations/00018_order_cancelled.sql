-- Cancelled orders (checkout module): when the buyer backs out (BuyerBackedOut) the order is
-- cancelled and its contacts are hidden again; the paid fee is kept. A second-chance buyer then
-- gets a new order for the same auction, so only one order per auction may be open.

-- +goose Up
ALTER TABLE orders ADD COLUMN cancelled_at timestamptz;

ALTER TABLE orders
    DROP CONSTRAINT orders_status_matches_fee,
    ADD CONSTRAINT orders_status_matches_fee CHECK (status IN ('awaiting_fee', 'cancelled') OR fee_status = 'paid'),
    ADD CONSTRAINT orders_cancelled_has_time CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL));

ALTER TABLE orders DROP CONSTRAINT orders_auction_id_key;
CREATE UNIQUE INDEX orders_auction_open_key ON orders (auction_id) WHERE status <> 'cancelled';
CREATE INDEX orders_auction_idx ON orders (auction_id, created_at);

-- +goose Down
DELETE FROM orders WHERE status = 'cancelled';
DROP INDEX orders_auction_idx;
DROP INDEX orders_auction_open_key;
ALTER TABLE orders ADD CONSTRAINT orders_auction_id_key UNIQUE (auction_id);
ALTER TABLE orders
    DROP CONSTRAINT orders_cancelled_has_time,
    DROP CONSTRAINT orders_status_matches_fee,
    ADD CONSTRAINT orders_status_matches_fee CHECK (status = 'awaiting_fee' OR fee_status = 'paid'),
    DROP COLUMN cancelled_at;
