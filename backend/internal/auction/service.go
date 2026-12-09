package auction

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// Outcomes reads the result of bidding when an auction ends. It is called while the auction
// row is locked, with q in that transaction; every bid takes the same lock (AcceptBid), so no
// bid can be placed after the high bid was read. The bidding module implements it; until it
// exists, NoBids does.
type Outcomes interface {
	HighBid(ctx context.Context, q dbgen.DBTX, auctionID string) (Outcome, error)
}

// NoBids is the Outcomes used until the bidding module exists: every auction ends without bids.
type NoBids struct{}

func (NoBids) HighBid(context.Context, dbgen.DBTX, string) (Outcome, error) { return Outcome{}, nil }

// Locked is the auction as a PlaceFunc sees it: its details and state while its row is
// locked, and At, the time taken after the lock.
type Locked struct {
	Details
	State StateName
	At    time.Time
}

// PlaceFunc runs while the auction row is locked (AcceptBid, BuyNow, AcceptRetraction), with q
// in that transaction. If it returns an error, the whole change is rolled back.
type PlaceFunc func(ctx context.Context, q dbgen.DBTX, l Locked) error

// Service runs auctions: it creates them when a listing is approved, moves them past their
// deadlines (Advance, driven by the Scheduler) and accepts bids. Every change runs inside
// Repository.Change, so it holds the auction's row lock, and the events it records are
// published after the commit.
type Service struct {
	repo     Repository
	outcomes Outcomes
	bus      eventbus.Publisher
	logger   *slog.Logger
	now      func() time.Time
}

// NewService returns the auction service. outcomes reads the high bid when an auction ends
// (NoBids until bidding exists); bus receives the lifecycle events.
func NewService(repo Repository, outcomes Outcomes, bus eventbus.Publisher, logger *slog.Logger) *Service {
	return &Service{repo: repo, outcomes: outcomes, bus: bus, logger: logger, now: time.Now}
}

// SubscribeListingApproved makes the service create the auction of every approved listing.
func (s *Service) SubscribeListingApproved(sub eventbus.Subscriber) error {
	return eventbus.On(sub, "auction", s.onListingApproved)
}

// onListingApproved creates the scheduled auction with the window the admin confirmed. Every
// approved listing has a window (buy-it-now included), so an event without one is a bug in
// the publisher and is refused. A repeated event creates nothing.
func (s *Service) onListingApproved(ctx context.Context, e catalog.ListingApproved) error {
	if e.AuctionStartsAt.IsZero() || e.AuctionEndsAt.IsZero() {
		return fmt.Errorf("%w: listing %s: approved without an auction window", ErrInvalid, e.ListingID)
	}
	if !e.AuctionEndsAt.After(e.AuctionStartsAt) {
		return fmt.Errorf("%w: listing %s: the end must be after the start", ErrInvalid, e.ListingID)
	}
	created, err := s.repo.Create(ctx, e.ListingID, e.AuctionStartsAt.UTC(), e.AuctionEndsAt.UTC())
	if err != nil {
		return err
	}
	if !created {
		s.logger.InfoContext(ctx, "auction: listing already has an auction", "listing", e.ListingID)
	}
	return nil
}

// Due returns the auctions whose next deadline is at or before before (the Scheduler's sweep).
func (s *Service) Due(ctx context.Context, before time.Time) ([]Due, error) {
	return s.repo.Due(ctx, before)
}

// Advance moves the auction past a deadline that has come: Scheduled → Active from StartsAt,
// Active/Extended → Ended → settled from EndsAt (the hidden reserve is evaluated by End). It
// returns the auction's next deadline, or the zero time when it has none left. Calling it
// early, or again, changes nothing and returns the deadline, so a timer that fires before an
// anti-sniping extension was known simply re-arms for the new end.
func (s *Service) Advance(ctx context.Context, auctionID string) (time.Time, error) {
	var next time.Time
	a, err := s.repo.Change(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		var err error
		next, err = advance(a, s.now(), func() (Outcome, error) {
			return s.outcomes.HighBid(ctx, q, a.details.ID)
		})
		return err
	})
	if err != nil {
		return time.Time{}, err
	}
	s.publish(ctx, a.TakeEvents())
	return next, nil
}

// advance is Advance's decision on an auction that is already locked; the Scheduler's tests
// use it too, on auctions kept in memory. highBid is only called when bidding ends.
func advance(a *Auction, now time.Time, highBid func() (Outcome, error)) (time.Time, error) {
	if a.State() == StateScheduled {
		if now.Before(a.details.StartsAt) {
			return a.details.StartsAt, nil
		}
		if err := a.Start(now); err != nil {
			return time.Time{}, err
		}
		// Falls through: after downtime longer than the whole auction, it also ends now.
	}
	switch a.State() {
	case StateActive, StateExtended:
		if now.Before(a.details.EndsAt) {
			return a.details.EndsAt, nil
		}
		o, err := highBid()
		if err != nil {
			return time.Time{}, fmt.Errorf("auction: read the high bid: %w", err)
		}
		if err := a.End(now, o); err != nil {
			return time.Time{}, err
		}
		if err := a.Settle(now); err != nil {
			return time.Time{}, err
		}
	}
	return time.Time{}, nil
}

// AcceptBid is how a bid is placed (the bidding module calls it). With the auction row locked
// it takes the bid's time, applies the anti-sniping rule (Auction.OnBid: refused once EndsAt
// has passed, the end moved by 2 minutes for a bid in the last 2) and calls place to store
// the bid in the same transaction. If place fails, nothing is saved.
//
// Because Advance takes the same lock, a bid and the end can't overlap: a bid locked first
// moves EndsAt before the end looks at it, and a bid locked after the end finds the auction
// ended. That is why the extension isn't done by a BidPlaced subscriber: an event handled
// after the end timer has fired would come too late.
func (s *Service) AcceptBid(ctx context.Context, auctionID string, place PlaceFunc) (Details, error) {
	a, err := s.repo.Change(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		at := s.now() // after the lock, so the order of bids and the end is the order of the lock
		if err := a.OnBid(at); err != nil {
			return err
		}
		return place(ctx, q, Locked{Details: a.Details(), State: a.State(), At: at})
	})
	if err != nil {
		return Details{}, err
	}
	s.publish(ctx, a.TakeEvents())
	return a.Details(), nil
}

// BuyNow sells the auction at its buy-now price to buyerID (the bidding module calls it, after
// its own checks on the buyer). Under the row lock it takes the time, runs Auction.BuyNow
// (refused once there is a bid: ErrBuyNowClosed) and Settle, and calls record to store the
// purchase in the same transaction. It holds the same lock as AcceptBid, so a bid and a
// buy-now at the same moment can't both win: whichever locks first decides.
func (s *Service) BuyNow(ctx context.Context, auctionID, buyerID string, record PlaceFunc) (Details, error) {
	a, err := s.repo.Change(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		at := s.now()
		if err := a.BuyNow(buyerID, at); err != nil {
			return err
		}
		if err := a.Settle(at); err != nil {
			return err
		}
		return record(ctx, q, Locked{Details: a.Details(), State: a.State(), At: at})
	})
	if err != nil {
		return Details{}, err
	}
	s.publish(ctx, a.TakeEvents())
	return a.Details(), nil
}

// Sell completes the deal at the agreed price (the checkout module calls it once buyer and
// seller have both confirmed the handover): AwaitingCompletion → Sold, publishing AuctionSold.
// Selling an auction that is already sold does nothing, so a caller can retry after a failure.
func (s *Service) Sell(ctx context.Context, auctionID string) error {
	a, err := s.repo.Change(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		if a.State() == StateSold {
			return nil
		}
		return a.Sell(a.details.Price, s.now())
	})
	if err != nil {
		return err
	}
	s.publish(ctx, a.TakeEvents())
	return nil
}

// AcceptRetraction is how a bid is retracted (the bidding module calls it). With the auction
// row locked it calls retract, which withdraws the bid in the same transaction; then it reads
// the standing high bid (Outcomes) in that transaction too. When no bid stands any more, the
// auction is again one without bids (Auction.OnBidsWithdrawn), so a buy-now price is available
// again: otherwise anyone could switch buy-now off for good by bidding and retracting.
func (s *Service) AcceptRetraction(ctx context.Context, auctionID string, retract PlaceFunc) (Details, error) {
	a, err := s.repo.Change(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		if err := retract(ctx, q, Locked{Details: a.Details(), State: a.State(), At: s.now()}); err != nil {
			return err
		}
		o, err := s.outcomes.HighBid(ctx, q, a.details.ID)
		if err != nil {
			return fmt.Errorf("auction: read the high bid: %w", err)
		}
		if o.HighBidderID == "" {
			return a.OnBidsWithdrawn()
		}
		return nil
	})
	if err != nil {
		return Details{}, err
	}
	return a.Details(), nil
}

// publish sends the events of a committed change. Delivery is best effort (see the event
// catalog): a failure is logged and doesn't undo the change.
func (s *Service) publish(ctx context.Context, events []eventbus.Event) {
	for _, e := range events {
		if err := s.bus.Publish(ctx, e); err != nil {
			s.logger.ErrorContext(ctx, "auction: publish event", "event", e.EventName(), "err", err)
		}
	}
}
