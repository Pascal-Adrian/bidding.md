package checkout

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
)

// DefaultRecoveryInterval is how often RecoveryJob compares the auctions with the orders.
const DefaultRecoveryInterval = time.Minute

// DealAuctions is what RecoveryJob needs from the auction module; *auction.Service implements it.
type DealAuctions interface {
	// Won returns the auctions waiting for their sale to be completed, without the newest ones,
	// whose AuctionWon may still be on its way.
	Won(ctx context.Context) ([]auction.AuctionWon, error)
	// AnnounceWon publishes AuctionWon again; false if buyerID's deal is over.
	AnnounceWon(ctx context.Context, auctionID, buyerID string) (bool, error)
	// EndedDeals returns those of auctionIDs whose deal ended without a sale, without the newest
	// ones, whose event may still be on its way.
	EndedDeals(ctx context.Context, auctionIDs []string) ([]auction.EndedDeal, error)
}

// RecoveryJob repairs the orders that a lost event or an interrupted step left behind (the bus
// delivers at most once, ADR 0016):
//
//   - a won auction without an order gets one (AuctionWon was lost); without it the buyer could
//     never pay the fee or see the seller's contact;
//   - an open order on a deal that ended is cancelled, and its fee refunded unless the buyer
//     backed out (AuctionUnsold or BuyerBackedOut was lost);
//   - an open order that both parties confirmed is completed (closing the sale failed after the
//     second confirmation).
type RecoveryJob struct {
	facade   *CheckoutFacade
	auctions DealAuctions
	interval time.Duration
}

func NewRecoveryJob(facade *CheckoutFacade, auctions DealAuctions, interval time.Duration) *RecoveryJob {
	return &RecoveryJob{facade: facade, auctions: auctions, interval: interval}
}

// Run sweeps at once and then every interval, until ctx ends.
func (j *RecoveryJob) Run(ctx context.Context) {
	t := time.NewTicker(j.interval)
	defer t.Stop()
	for {
		if err := j.Sweep(ctx); err != nil && ctx.Err() == nil {
			j.facade.logger.ErrorContext(ctx, "checkout: recovery sweep", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Sweep does all the repairs once. An order that fails is logged and tried again by the next
// sweep; the others go on, and one kind of repair failing doesn't stop the other.
func (j *RecoveryJob) Sweep(ctx context.Context) error {
	return errors.Join(j.sweepOpenOrders(ctx), j.sweepWon(ctx))
}

// sweepOpenOrders cancels the open orders whose deal ended and completes the confirmed ones.
func (j *RecoveryJob) sweepOpenOrders(ctx context.Context) error {
	open, err := j.facade.orders.OpenOrders(ctx)
	if err != nil || len(open) == 0 {
		return err
	}
	ids := make([]string, len(open))
	for i, o := range open {
		ids[i] = o.AuctionID
	}
	deals, err := j.auctions.EndedDeals(ctx, ids)
	if err != nil {
		return err
	}
	ended := make(map[string]auction.EndedDeal, len(deals))
	for _, d := range deals {
		ended[d.AuctionID] = d
	}
	refund := false
	for _, o := range open {
		log := j.facade.logger.With("auction", o.AuctionID, "order", o.ID)
		d, over := ended[o.AuctionID]
		switch {
		case over && slices.Contains(d.BackedOut, o.BuyerID): // the fee is kept (ADR 0018)
			err = j.facade.cancel(ctx, o.AuctionID, o.BuyerID)
		case over:
			err = j.facade.orders.CancelOpen(ctx, o.AuctionID, j.facade.now().UTC())
			refund = true
		case o.bothConfirmed():
			_, err = j.facade.complete(ctx, o)
		default:
			continue // a deal in progress
		}
		if err != nil {
			log.ErrorContext(ctx, "checkout: recovering an open order", "err", err)
			continue
		}
		log.WarnContext(ctx, "checkout: recovered an open order", "dealEnded", over)
	}
	if refund {
		return j.facade.RefundDue(ctx)
	}
	return nil
}

// sweepWon opens the order of every won auction that has none for its buyer.
func (j *RecoveryJob) sweepWon(ctx context.Context) error {
	won, err := j.auctions.Won(ctx)
	if err != nil || len(won) == 0 {
		return err
	}
	ids := make([]string, len(won))
	for i, e := range won {
		ids[i] = e.AuctionID
	}
	buyers, err := j.facade.orders.OrderBuyers(ctx, ids)
	if err != nil {
		return err
	}
	for _, e := range won {
		holder := buyers[e.AuctionID] // "" = no order
		if holder == e.BuyerID {
			continue
		}
		log := j.facade.logger.With(slog.String("auction", e.AuctionID))
		if err := j.recoverOrder(ctx, e, holder); err != nil {
			log.ErrorContext(ctx, "checkout: recovering the order", "err", err)
			continue
		}
		log.WarnContext(ctx, "checkout: recovered a won auction without an order")
	}
	return nil
}

// recoverOrder opens the order for e. holder is another buyer who still has the auction's order:
// their BuyerBackedOut was lost too, so that order is cancelled first. The order's 7 days run
// from now (e.At), because the buyer couldn't do anything before.
//
// The win is announced again only after the order is stored, so once per recovery: messaging
// opens the thread and notification tells both parties (a second time, if only the order was
// lost). If the deal ended in the meantime, its event may have passed before the order existed,
// so the order is cancelled here.
func (j *RecoveryJob) recoverOrder(ctx context.Context, e auction.AuctionWon, holder string) error {
	if holder != "" {
		if err := j.facade.cancel(ctx, e.AuctionID, holder); err != nil {
			return fmt.Errorf("cancel the previous buyer's order: %w", err)
		}
	}
	if _, err := j.facade.Start(ctx, e); err != nil {
		return err
	}
	current, err := j.auctions.AnnounceWon(ctx, e.AuctionID, e.BuyerID)
	if err != nil {
		return fmt.Errorf("announce the win again: %w", err)
	}
	if !current {
		return j.facade.cancel(ctx, e.AuctionID, e.BuyerID)
	}
	return nil
}
