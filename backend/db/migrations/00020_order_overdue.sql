-- Overdue deals (checkout module): an order still open (awaiting_fee or in_progress) at its
-- deadline (7 days after the win) is marked overdue once, by checkout's overdue job, which then
-- publishes DealOverdue (messaging flags the thread for moderators).

-- +goose Up
ALTER TABLE orders ADD COLUMN overdue_at timestamptz;

-- For the overdue job: open orders not flagged yet, by deadline.
CREATE INDEX orders_due_overdue_idx ON orders (deadline_at)
    WHERE status IN ('awaiting_fee', 'in_progress') AND overdue_at IS NULL;

-- +goose Down
DROP INDEX orders_due_overdue_idx;
ALTER TABLE orders DROP COLUMN overdue_at;
