-- name: CreateOrder :one
-- One open order per auction: a second AuctionWon for the same buyer inserts nothing (no
-- row). After a back-out the old order is cancelled, so a second-chance buyer gets a new one.
INSERT INTO orders (auction_id, listing_id, buyer_id, seller_id, price_minor, currency,
                    deadline_at, created_at, updated_at)
VALUES (@auction_id, @listing_id, @buyer_id, @seller_id, @price_minor, @currency,
        @deadline_at, @created_at, @created_at)
ON CONFLICT (auction_id) WHERE status <> 'cancelled' DO NOTHING
RETURNING *;

-- name: GetOpenOrderByAuction :one
SELECT * FROM orders WHERE auction_id = @auction_id AND status <> 'cancelled';

-- name: ListOrderBuyers :many
-- Who holds the order (not a cancelled one) of each of these auctions; none = no row.
SELECT auction_id, buyer_id FROM orders
WHERE auction_id = ANY(@auction_ids::uuid[]) AND status <> 'cancelled';

-- name: ListOpenOrders :many
-- Every order still being completed, oldest first (RecoveryJob).
SELECT * FROM orders WHERE status IN ('awaiting_fee', 'in_progress') ORDER BY created_at, id;

-- name: CountCompletedPurchases :one
-- How many sales the user completed as the buyer (bidding's new-account limit).
SELECT count(*) FROM orders WHERE buyer_id = @buyer_id AND status = 'completed';

-- name: GetOrderDetails :one
-- The order with what the checkout page shows around it. The listing's title and category and
-- both parties' contacts are read from catalog's and user's tables, read-only (ADR 0001); the
-- service decides whether the contacts may be shown.
SELECT sqlc.embed(o), l.title AS listing_title, l.category_id,
       b.email AS buyer_email, COALESCE(b.phone, '')::text AS buyer_phone,
       s.email AS seller_email, COALESCE(s.phone, '')::text AS seller_phone
FROM orders o
JOIN listings l ON l.id = o.listing_id
JOIN users b ON b.id = o.buyer_id
JOIN users s ON s.id = o.seller_id
WHERE o.id = @id;

-- name: GetOrderDetailsByAuction :one
-- The newest order of the auction that @user_id is a party to: the seller sees the current
-- one, a buyer who backed out still sees their cancelled order.
SELECT sqlc.embed(o), l.title AS listing_title, l.category_id,
       b.email AS buyer_email, COALESCE(b.phone, '')::text AS buyer_phone,
       s.email AS seller_email, COALESCE(s.phone, '')::text AS seller_phone
FROM orders o
JOIN listings l ON l.id = o.listing_id
JOIN users b ON b.id = o.buyer_id
JOIN users s ON s.id = o.seller_id
WHERE o.auction_id = @auction_id AND (o.buyer_id = @user_id OR o.seller_id = @user_id)
ORDER BY o.created_at DESC, o.id DESC
LIMIT 1;

-- name: GetOrderByFeeRef :one
SELECT * FROM orders WHERE fee_provider = @provider AND fee_ref = @ref;

-- name: StartOrderFee :one
-- Records a new charge: while the fee is unpaid or failed, or replacing a pending charge
-- started before @expired_before (an abandoned payment page). No row = the order changed.
UPDATE orders
SET fee_status = 'pending', fee_minor = @fee_minor, fee_currency = @fee_currency,
    fee_provider = @provider, fee_ref = @ref, fee_redirect_url = @redirect_url,
    fee_charged_at = @now, updated_at = @now
WHERE id = @id AND status = 'awaiting_fee'
  AND (fee_status IN ('unpaid', 'failed')
       OR (fee_status = 'pending' AND fee_charged_at < @expired_before::timestamptz))
RETURNING *;

-- name: SettleOrderFee :one
-- The provider's verdict on a pending charge. Paid opens the order (contacts, checklist).
-- A cancelled order is never marked paid: the facade refunds that charge (RefundOrderFee).
-- No row = no such pending charge (unknown, settled already, or paid on a cancelled order).
UPDATE orders
SET fee_status  = @fee_status::fee_status,
    fee_paid_at = CASE WHEN @fee_status::fee_status = 'paid' THEN @now::timestamptz END,
    status      = CASE WHEN @fee_status::fee_status = 'paid' AND status = 'awaiting_fee'
                       THEN 'in_progress'::order_status ELSE status END,
    updated_at  = @now
WHERE fee_provider = @provider AND fee_ref = @ref AND fee_status = 'pending'
  AND (status <> 'cancelled' OR @fee_status::fee_status <> 'paid')
RETURNING *;

-- name: RefundOrderFee :one
-- The facade gave back a cancelled order's fee: a pending charge that was paid after the
-- cancellation, or a paid fee that was owed back (refund_due).
-- No row = no such charge on a cancelled order (recorded already).
UPDATE orders
SET fee_status = 'refunded', updated_at = @now
WHERE fee_provider = @provider AND fee_ref = @ref AND fee_status IN ('pending', 'refund_due') AND status = 'cancelled'
RETURNING *;

-- name: ListRefundsDue :many
-- Cancelled orders whose paid fee must still be given back, oldest first.
SELECT * FROM orders WHERE fee_status = 'refund_due' ORDER BY cancelled_at;

-- name: SettleLateOrderFee :one
-- A charge that was replaced (StartOrderFee after ChargeExpiry) was paid after all: it becomes
-- the order's fee, as SettleOrderFee would have done, unless the fee is paid already or the
-- order was cancelled. No row = either of those (the facade refunds the late charge).
UPDATE orders
SET fee_status = 'paid', fee_minor = @fee_minor, fee_currency = @fee_currency,
    fee_provider = @provider, fee_ref = @ref, fee_redirect_url = NULL,
    fee_charged_at = COALESCE(fee_charged_at, @now), fee_paid_at = @now,
    status      = CASE WHEN status = 'awaiting_fee' THEN 'in_progress'::order_status ELSE status END,
    updated_at  = @now
WHERE id = @id AND fee_status <> 'paid' AND status <> 'cancelled'
RETURNING *;

-- name: SetBuyerStep :one
-- Sets (or clears) one step bit atomically, so two tabs ticking different steps don't undo
-- each other. Only before the buyer confirmed; no row = the order changed.
UPDATE orders
SET buyer_steps = CASE WHEN @done::boolean THEN buyer_steps | @bit::smallint
                       ELSE buyer_steps & ~sqlc.arg(bit)::smallint END,
    updated_at = @now
WHERE id = @id AND status = 'in_progress' AND buyer_confirmed_at IS NULL
RETURNING *;

-- name: SetSellerStep :one
UPDATE orders
SET seller_steps = CASE WHEN @done::boolean THEN seller_steps | @bit::smallint
                        ELSE seller_steps & ~sqlc.arg(bit)::smallint END,
    updated_at = @now
WHERE id = @id AND status = 'in_progress' AND seller_confirmed_at IS NULL
RETURNING *;

-- name: ConfirmBuyer :one
-- Keeps the first confirmation time. Concurrent confirmations are serialised by the row lock,
-- so exactly one of the two sees both confirmations set.
UPDATE orders
SET buyer_confirmed_at = COALESCE(buyer_confirmed_at, @now), updated_at = @now
WHERE id = @id AND status = 'in_progress' AND buyer_steps = 15
RETURNING *;

-- name: ConfirmSeller :one
UPDATE orders
SET seller_confirmed_at = COALESCE(seller_confirmed_at, @now), updated_at = @now
WHERE id = @id AND status = 'in_progress' AND seller_steps = 15
RETURNING *;

-- name: CompleteOrder :one
UPDATE orders
SET status = 'completed', completed_at = @now, updated_at = @now
WHERE id = @id AND status = 'in_progress'
  AND buyer_confirmed_at IS NOT NULL AND seller_confirmed_at IS NOT NULL
RETURNING *;

-- name: CancelOrder :one
-- The buyer backed out: the open order of @buyer_id for the auction is cancelled (not a
-- completed one). No row = nothing open to cancel.
UPDATE orders
SET status = 'cancelled', cancelled_at = @now, updated_at = @now
WHERE auction_id = @auction_id AND buyer_id = @buyer_id AND status IN ('awaiting_fee', 'in_progress')
RETURNING *;

-- name: CancelOpenOrder :execrows
-- The auction ended unsold while an order was open (a moderator closed the deal): cancel it.
-- The deal didn't fail because of the buyer, so a paid fee is owed back (refund_due).
UPDATE orders
SET status = 'cancelled', cancelled_at = @now, updated_at = @now,
    fee_status = CASE WHEN fee_status = 'paid' THEN 'refund_due'::fee_status ELSE fee_status END
WHERE auction_id = @auction_id AND status IN ('awaiting_fee', 'in_progress');

-- name: MarkOrdersOverdue :many
-- Flags every open order past its deadline, once (overdue_at), and returns them so the job
-- can publish DealOverdue. Matches orders_due_overdue_idx.
UPDATE orders
SET overdue_at = @now, updated_at = @now
WHERE status IN ('awaiting_fee', 'in_progress') AND overdue_at IS NULL AND deadline_at <= @now
RETURNING *;
