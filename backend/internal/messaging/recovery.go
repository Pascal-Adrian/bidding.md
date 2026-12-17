package messaging

import (
	"context"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/checkout"
)

// DefaultRecoveryInterval is how often RecoveryJob compares the open deals with the threads.
const DefaultRecoveryInterval = time.Minute

// OpenDeals is what RecoveryJob needs from the auction module; *auction.Service implements it.
type OpenDeals interface {
	// OpenDeals returns the auctions whose seller and buyer still have a deal to settle, without
	// the newest ones, whose event may still be on its way.
	OpenDeals(ctx context.Context) ([]auction.OpenDeal, error)
}

// OverdueDeals is what it needs from checkout; *checkout.CheckoutFacade implements it.
type OverdueDeals interface {
	// OverdueDeals returns the deals past their deadline, without the newest ones.
	OverdueDeals(ctx context.Context) ([]checkout.DealOverdue, error)
}

// RecoveryJob does the work of events that messaging missed (the bus delivers at most once,
// ADR 0016): it opens the thread of every open deal without one (AuctionWon or ReserveNotMet was
// lost) and flags the threads of overdue deals (DealOverdue was lost). Without a thread the
// parties can't talk, and moderators neither see the deal nor act on it.
type RecoveryJob struct {
	svc      *Service
	deals    OpenDeals
	overdue  OverdueDeals
	interval time.Duration
}

func NewRecoveryJob(svc *Service, deals OpenDeals, overdue OverdueDeals, interval time.Duration) *RecoveryJob {
	return &RecoveryJob{svc: svc, deals: deals, overdue: overdue, interval: interval}
}

// Run sweeps at once and then every interval, until ctx ends.
func (j *RecoveryJob) Run(ctx context.Context) {
	t := time.NewTicker(j.interval)
	defer t.Stop()
	for {
		if err := j.Sweep(ctx); err != nil && ctx.Err() == nil {
			j.svc.logger.ErrorContext(ctx, "messaging: recovery sweep", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// deal identifies a thread: there is one per auction and buyer.
type deal struct{ auctionID, buyerID string }

// Sweep opens the missing threads, then sets the missing overdue flags. A deal that fails is
// logged and tried again by the next sweep; the others go on.
func (j *RecoveryJob) Sweep(ctx context.Context) error {
	open, err := j.deals.OpenDeals(ctx)
	if err != nil {
		return err
	}
	overdue, err := j.overdue.OverdueDeals(ctx)
	if err != nil {
		return err
	}
	var ids []string
	for _, d := range open {
		ids = append(ids, d.AuctionID)
	}
	for _, d := range overdue {
		ids = append(ids, d.AuctionID)
	}
	if len(ids) == 0 {
		return nil
	}
	threads, err := j.svc.repo.ThreadsOfAuctions(ctx, ids)
	if err != nil {
		return err
	}
	flagged := make(map[deal]bool, len(threads)) // every existing thread → is it overdue
	for _, t := range threads {
		flagged[deal{t.AuctionID, t.BuyerID}] = !t.OverdueAt.IsZero()
	}

	for _, d := range open {
		key := deal{d.AuctionID, d.BuyerID}
		if _, ok := flagged[key]; ok {
			continue
		}
		log := j.svc.logger.With("auction", d.AuctionID)
		if err := j.svc.open(ctx, d.Ref, d.BuyerID, j.svc.now().UTC()); err != nil {
			log.ErrorContext(ctx, "messaging: opening a missing thread", "err", err)
			continue
		}
		flagged[key] = false
		log.WarnContext(ctx, "messaging: opened the missing thread of a deal")
	}
	for _, d := range overdue {
		isFlagged, ok := flagged[deal{d.AuctionID, d.BuyerID}]
		if !ok || isFlagged { // without a thread yet: the next sweep
			continue
		}
		log := j.svc.logger.With("auction", d.AuctionID)
		if err := j.svc.repo.FlagOverdue(ctx, d.AuctionID, d.BuyerID, d.At); err != nil {
			log.ErrorContext(ctx, "messaging: flagging an overdue thread", "err", err)
			continue
		}
		log.WarnContext(ctx, "messaging: flagged the thread of an overdue deal")
	}
	return nil
}
