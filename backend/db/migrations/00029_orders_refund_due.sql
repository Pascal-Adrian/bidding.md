-- Refunds of a paid buyer fee (see 00028). fee_paid_at stays when the fee is given back, so the
-- order still shows when it was paid. A 'refunded' fee may have none: a charge paid after the
-- cancellation was never recorded as paid (00023).

-- +goose Up
ALTER TABLE orders
    DROP CONSTRAINT orders_paid_has_time,
    ADD CONSTRAINT orders_paid_has_time CHECK (
        CASE
            WHEN fee_status IN ('paid', 'refund_due') THEN fee_paid_at IS NOT NULL
            WHEN fee_status = 'refunded' THEN true
            ELSE fee_paid_at IS NULL
        END),
    -- Only a cancelled order's fee is given back.
    ADD CONSTRAINT orders_refund_needs_cancelled CHECK (
        fee_status NOT IN ('refund_due', 'refunded') OR status = 'cancelled');

-- For the refund job: the few refunds still to make.
CREATE INDEX orders_refund_due_idx ON orders (cancelled_at) WHERE fee_status = 'refund_due';

-- +goose Down
DROP INDEX orders_refund_due_idx;
ALTER TABLE orders DROP CONSTRAINT orders_refund_needs_cancelled, DROP CONSTRAINT orders_paid_has_time;
UPDATE orders SET fee_status = 'paid' WHERE fee_status = 'refund_due';
UPDATE orders SET fee_paid_at = NULL WHERE fee_status = 'refunded';
ALTER TABLE orders
    ADD CONSTRAINT orders_paid_has_time CHECK ((fee_status = 'paid') = (fee_paid_at IS NOT NULL));
