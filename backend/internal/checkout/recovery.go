package checkout

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
)

// DefaultRecoveryInterval is how often RecoveryJob compares won auctions with orders.
const DefaultRecoveryInterval = time.Minute

// WonAuctions is what RecoveryJob needs from the auction module; *auction.Service implements it.
type WonAuctions interface {
	// Won returns the auctions waiting for their sale to be completed, without the newest ones,
	// whose AuctionWon may still be on its way.
	Won(ctx context.Context) ([]auction.AuctionWon, error)
	// AnnounceWon publishes AuctionWon again; false if buyerID's deal is over.
	AnnounceWon(ctx context.Context, auctionID, buyerID string) (bool, error)
}

// RecoveryJob opens the order of a won auction whose AuctionWon was lost (the bus delivers at
// most once, ADR 0016). Without it the buyer could never pay the fee or see the seller's
// contact.
type RecoveryJob struct {
	facade   *CheckoutFacade
	auctions WonAuctions
	interval time.Duration
}

func NewRecoveryJob(facade *CheckoutFacade, auctions WonAuctions, interval time.Duration) *RecoveryJob {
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

// Sweep recovers every won auction without an order for its buyer. One that fails is logged and
// tried again by the next sweep; the others go on.
func (j *RecoveryJob) Sweep(ctx context.Context) error {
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
