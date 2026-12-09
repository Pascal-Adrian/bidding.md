package checkout

import (
	"context"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// The module consumes two events and publishes none (closing the sale publishes the auction's
// AuctionSold, a back-out the auction's BuyerBackedOut):
//
//	auction.AuctionWon       CheckoutFacade.Start: the order for the buyer and the seller
//	auction.BuyerBackedOut   cancels that buyer's order (a moderator marked it, or the buyer)

// subscriberName names the subscription in the bus's logs.
const subscriberName = "checkout"

// startRetries are the pauses before each new attempt when Start fails. The bus delivers an
// event once, so a short database hiccup must not lose the order; each attempt is idempotent
// (one order per auction).
var startRetries = []time.Duration{200 * time.Millisecond, time.Second, 3 * time.Second}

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
	return eventbus.On(sub, subscriberName, func(ctx context.Context, e auction.BuyerBackedOut) error {
		return f.withRetry(ctx, "cancelling the order", e.AuctionID, func() error {
			return f.cancel(ctx, e.AuctionID, e.BuyerID)
		})
	})
}

// withRetry runs op (idempotent) and retries it after each pause in startRetries.
func (f *CheckoutFacade) withRetry(ctx context.Context, what, auctionID string, op func() error) error {
	err := op()
	for _, wait := range startRetries {
		if err == nil {
			return nil
		}
		f.logger.WarnContext(ctx, "checkout: "+what+" failed, retrying", "auction", auctionID, "err", err)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
		err = op()
	}
	return err // the bus logs it
}
