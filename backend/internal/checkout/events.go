package checkout

import (
	"context"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// The module consumes three events (closing the sale publishes the auction's AuctionSold, a
// back-out the auction's BuyerBackedOut):
//
//	auction.AuctionWon       CheckoutFacade.Start: the order for the buyer and the seller
//	auction.BuyerBackedOut   cancels that buyer's order (a moderator marked it, or the buyer)
//	auction.AuctionUnsold    cancels an open order (a moderator closed the deal)
//
// and publishes one, from OverdueJob:
//
//	DealOverdue              an open order passed its deadline (7 days after the win)

// DealOverdue: an order was still open (fee unpaid, or not both confirmed) at its deadline.
// Published once per order by OverdueJob. Subscribers: messaging (flags the thread for
// moderators); planned: notification.
type DealOverdue struct {
	OrderID    string
	AuctionID  string
	ListingID  string
	BuyerID    string
	SellerID   string
	DeadlineAt time.Time
	At         time.Time
}

func (DealOverdue) EventName() string { return "checkout.deal_overdue" }

// subscriberName names the subscription in the bus's logs.
const subscriberName = "checkout"

// Subscribe registers the facade's handlers on the bus. Call it once at startup.
func (f *CheckoutFacade) Subscribe(sub eventbus.Subscriber) error {
	if err := eventbus.On(sub, subscriberName, func(ctx context.Context, e auction.AuctionWon) error {
		return f.withRetry(ctx, "creating the order", e.AuctionID, func() error {
			_, err := f.Start(ctx, e)
			return err
		})
	}); err != nil {
		return err
	}
	if err := eventbus.On(sub, subscriberName, func(ctx context.Context, e auction.BuyerBackedOut) error {
		return f.withRetry(ctx, "cancelling the order", e.AuctionID, func() error {
			return f.cancel(ctx, e.AuctionID, e.BuyerID)
		})
	}); err != nil {
		return err
	}
	return eventbus.On(sub, subscriberName, func(ctx context.Context, e auction.AuctionUnsold) error {
		return f.withRetry(ctx, "cancelling the open order", e.AuctionID, func() error {
			return f.orders.CancelOpen(ctx, e.AuctionID, f.now().UTC())
		})
	})
}

// withRetry runs op (idempotent) with eventbus.Retry: the bus delivers an event once, so a
// short database hiccup must not lose an order or leave one open.
func (f *CheckoutFacade) withRetry(ctx context.Context, what, auctionID string, op func() error) error {
	return eventbus.Retry(ctx, f.logger.With("auction", auctionID), eventbus.DefaultRetryPauses, "checkout: "+what, op)
}
