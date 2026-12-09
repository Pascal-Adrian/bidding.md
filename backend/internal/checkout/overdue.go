package checkout

import (
	"context"
	"log/slog"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// DefaultOverdueInterval is how often OverdueJob looks for orders past their deadline. A deal
// flagged up to a minute late is fine: the deadline is a week.
const DefaultOverdueInterval = time.Minute

// OverdueJob flags open orders past their deadline (DealDeadline after the win) and publishes
// DealOverdue for each, once: the flag (orders.overdue_at) is set in the same UPDATE that
// finds them, so two sweeps (or two instances) never report one order twice.
type OverdueJob struct {
	orders   Repository
	bus      eventbus.Publisher
	logger   *slog.Logger
	interval time.Duration
	now      func() time.Time
}

func NewOverdueJob(orders Repository, bus eventbus.Publisher, interval time.Duration, logger *slog.Logger) *OverdueJob {
	return &OverdueJob{orders: orders, bus: bus, logger: logger, interval: interval, now: time.Now}
}

// Run sweeps at once and then every interval, until ctx ends.
func (j *OverdueJob) Run(ctx context.Context) {
	t := time.NewTicker(j.interval)
	defer t.Stop()
	for {
		j.Sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Sweep flags the overdue orders and publishes DealOverdue for each. A failed publish is
// logged and not retried (the order stays flagged): delivery is at most once, like every
// event on the bus.
func (j *OverdueJob) Sweep(ctx context.Context) {
	now := j.now().UTC()
	overdue, err := j.orders.MarkOverdue(ctx, now)
	if err != nil {
		j.logger.ErrorContext(ctx, "checkout: overdue sweep", "err", err)
		return
	}
	for _, o := range overdue {
		e := DealOverdue{OrderID: o.ID, AuctionID: o.AuctionID, ListingID: o.ListingID, BuyerID: o.BuyerID,
			SellerID: o.SellerID, DeadlineAt: o.DeadlineAt, At: now}
		if err := j.bus.Publish(ctx, e); err != nil {
			j.logger.ErrorContext(ctx, "checkout: publish DealOverdue", "order", o.ID, "err", err)
		}
	}
}
