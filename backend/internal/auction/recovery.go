package auction

import (
	"context"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// The event bus delivers at most once: an event still queued when the process dies is gone.
// The methods here find, in the database, the work such an event should have done (ADR 0016).

// RecoveryGrace is how long an event gets to arrive, retries included, before its work counts
// as lost.
const RecoveryGrace = 2 * time.Minute

// announceTimeout limits how long AnnounceWon may hold the auction's row lock.
const announceTimeout = 5 * time.Second

// CreateMissing creates the auction of every approved listing that has none because its
// ListingApproved was lost. The Scheduler calls it before each sweep, so the new auctions are
// then started on time like any other.
func (s *Service) CreateMissing(ctx context.Context) error {
	now := s.now().UTC()
	ids, err := s.repo.CreateMissing(ctx, now.Add(-RecoveryGrace), now)
	if err != nil {
		return err
	}
	for _, id := range ids {
		s.logger.WarnContext(ctx, "auction: created the missing auction of an approved listing", "listing", id)
	}
	return nil
}

// Won returns the AuctionWon of every auction that has been waiting for its sale to be
// completed for longer than RecoveryGrace. Nothing is published: checkout compares them with
// its orders.
func (s *Service) Won(ctx context.Context) ([]AuctionWon, error) {
	now := s.now().UTC()
	auctions, err := s.repo.AwaitingCompletion(ctx, now.Add(-RecoveryGrace))
	if err != nil {
		return nil, err
	}
	won := make([]AuctionWon, len(auctions))
	for i, a := range auctions {
		won[i] = a.won(now)
	}
	return won, nil
}

// AnnounceWon publishes AuctionWon again, for the subscribers that missed it, if buyerID's deal
// is still the auction's current one; otherwise it reports false. It publishes while the row is
// locked: a moderator closing the deal at the same moment waits for the lock, so their
// AuctionUnsold always comes after this AuctionWon.
func (s *Service) AnnounceWon(ctx context.Context, auctionID, buyerID string) (bool, error) {
	current := false
	_, err := s.repo.Change(ctx, auctionID, func(ctx context.Context, _ dbgen.DBTX, a *Auction) error {
		if a.State() != StateAwaitingCompletion || a.details.BuyerID != buyerID {
			return nil
		}
		current = true
		// Publish waits while a subscriber's queue is full; don't keep the row locked for that.
		ctx, cancel := context.WithTimeout(ctx, announceTimeout)
		defer cancel()
		return s.bus.Publish(ctx, a.won(s.now().UTC()))
	})
	return current, err
}

// won is the AuctionWon of an auction in AwaitingCompletion, dated at.
func (a *Auction) won(at time.Time) AuctionWon {
	return AuctionWon{Ref: a.ref(), BuyerID: a.details.BuyerID, Amount: a.details.Price, At: at}
}
