package checkout

import (
	"context"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// The module consumes one event and publishes none (closing the sale publishes the auction's
// AuctionSold):
//
//	auction.AuctionWon   CheckoutFacade.Start: the order for the buyer and the seller

// subscriberName names the subscription in the bus's logs.
const subscriberName = "checkout"

// startRetries are the pauses before each new attempt when Start fails. The bus delivers an
// event once, so a short database hiccup must not lose the order; each attempt is idempotent
// (one order per auction).
var startRetries = []time.Duration{200 * time.Millisecond, time.Second, 3 * time.Second}

// Subscribe registers the facade's AuctionWon handler on the bus. Call it once at startup.
func (f *CheckoutFacade) Subscribe(sub eventbus.Subscriber) error {
	return eventbus.On(sub, subscriberName, func(ctx context.Context, e auction.AuctionWon) error {
		return f.startWithRetry(ctx, e)
	})
}

func (f *CheckoutFacade) startWithRetry(ctx context.Context, e auction.AuctionWon) error {
	_, err := f.Start(ctx, e)
	for _, wait := range startRetries {
		if err == nil {
			return nil
		}
		f.logger.WarnContext(ctx, "checkout: creating the order failed, retrying", "auction", e.AuctionID, "err", err)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
		_, err = f.Start(ctx, e)
	}
	return err // the bus logs it
}
