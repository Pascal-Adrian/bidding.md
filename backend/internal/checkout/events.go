package checkout

import (
	"context"
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// The module consumes three events, on one subscription so they are handled in publish order
// (a second-chance AuctionWon always after the BuyerBackedOut before it; a moderator's
// AuctionUnsold after the AuctionWon it closes). Closing the sale publishes the auction's
// AuctionSold, a back-out the auction's BuyerBackedOut:
//
//	auction.AuctionWon       CheckoutFacade.Start: the order for the buyer and the seller
//	auction.BuyerBackedOut   cancels that buyer's order (a moderator marked it, or the buyer)
//	auction.AuctionUnsold    cancels an open order and refunds its paid fee (a moderator closed
//	                         the deal)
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

// Subscribe registers the facade's handler on the bus. Call it once at startup.
func (f *CheckoutFacade) Subscribe(sub eventbus.Subscriber) error {
	return eventbus.OnAny(sub, subscriberName, func(ctx context.Context, e eventbus.Event) error {
		switch e := e.(type) {
		case auction.AuctionWon:
			return f.withRetry(ctx, "creating the order", e.AuctionID, func() error {
				_, err := f.Start(ctx, e)
				return err
			})
		case auction.BuyerBackedOut:
			return f.withRetry(ctx, "cancelling the order", e.AuctionID, func() error {
				return f.cancel(ctx, e.AuctionID, e.BuyerID)
			})
		case auction.AuctionUnsold:
			err := f.withRetry(ctx, "cancelling the open order", e.AuctionID, func() error {
				return f.orders.CancelOpen(ctx, e.AuctionID, f.now().UTC())
			})
			if err != nil {
				return err
			}
			return f.RefundDue(ctx) // what fails here stays due: RefundJob tries again
		default:
			return fmt.Errorf("checkout: unexpected event %T", e)
		}
	}, auction.AuctionWon{}, auction.BuyerBackedOut{}, auction.AuctionUnsold{})
}

// withRetry runs op (idempotent) with eventbus.Retry: the bus delivers an event once, so a
// short database hiccup must not lose an order or leave one open.
func (f *CheckoutFacade) withRetry(ctx context.Context, what, auctionID string, op func() error) error {
	return eventbus.Retry(ctx, f.logger.With("auction", auctionID), eventbus.DefaultRetryPauses, "checkout: "+what, op)
}
