package auction

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Outcomes reads the result of bidding. It is called while the auction row is locked, with q
// in that transaction; every bid takes the same lock (AcceptBid), so no bid can be placed
// after the high bid was read. The bidding module implements it; NoBids is the stand-in.
type Outcomes interface {
	// HighBid is the standing high bid (the auction ends, a bid is retracted).
	HighBid(ctx context.Context, q dbgen.DBTX, auctionID string) (Outcome, error)
	// NextBid is the best standing bid from a bidder not in exclude: who a second-chance
	// offer goes to. An empty Outcome if there is none.
	NextBid(ctx context.Context, q dbgen.DBTX, auctionID string, exclude []string) (Outcome, error)
}

// NoBids is an Outcomes for auctions without bids (tests, and before bidding is wired).
type NoBids struct{}

func (NoBids) HighBid(context.Context, dbgen.DBTX, string) (Outcome, error) { return Outcome{}, nil }
func (NoBids) NextBid(context.Context, dbgen.DBTX, string, []string) (Outcome, error) {
	return Outcome{}, nil
}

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
// the publisher and is refused. A repeated event creates nothing. A database hiccup is retried;
// what is lost even so, CreateMissing finds later.
func (s *Service) onListingApproved(ctx context.Context, e catalog.ListingApproved) error {
	if e.AuctionStartsAt.IsZero() || e.AuctionEndsAt.IsZero() {
		return fmt.Errorf("%w: listing %s: approved without an auction window", ErrInvalid, e.ListingID)
	}
	if !e.AuctionEndsAt.After(e.AuctionStartsAt) {
		return fmt.Errorf("%w: listing %s: the end must be after the start", ErrInvalid, e.ListingID)
	}
	var created bool
	err := eventbus.Retry(ctx, s.logger.With("listing", e.ListingID), eventbus.DefaultRetryPauses, "auction: creating the auction", func() error {
		var err error
		created, err = s.repo.Create(ctx, e.ListingID, e.AuctionStartsAt.UTC(), e.AuctionEndsAt.UTC())
		return err
	})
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
// Active/Extended → Ended → settled from EndsAt (the hidden reserve is evaluated by End), and
// Negotiation/SecondChanceOffer → Unsold from DeadlineAt. It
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

// FastForward moves the auction's next deadline to now and advances it: a Scheduled auction
// starts, an Active or Extended one ends and is settled (the same transitions and events as on
// time). Development only, through POST /api/dev/auctions/{id}/fast-forward: end-to-end tests
// and demos can't wait a day. It returns the new state; ErrInvalidTransition in any other
// state, ErrNotFound for no such auction.
func (s *Service) FastForward(ctx context.Context, auctionID string) (StateName, error) {
	a, err := s.repo.Change(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		now := s.now()
		switch a.State() {
		case StateScheduled:
			a.details.StartsAt = now
		case StateActive, StateExtended:
			a.details.EndsAt = now
		default:
			return ErrInvalidTransition
		}
		_, err := advance(a, now, func() (Outcome, error) {
			return s.outcomes.HighBid(ctx, q, a.details.ID)
		})
		return err
	})
	if err != nil {
		return "", err
	}
	s.publish(ctx, a.TakeEvents())
	return a.State(), nil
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
	switch a.State() { // a negotiation (just settled, maybe) or a second-chance offer lapses
	case StateNegotiation, StateSecondChanceOffer:
		if now.Before(a.details.DeadlineAt) {
			return a.details.DeadlineAt, nil
		}
		if err := a.Expire(now); err != nil {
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

// BuyNow sells the auction at its buy-now price to buyerID (the bidding module calls it). Under
// the row lock it takes the time and calls record, which checks the buyer and stores the
// purchase in the same transaction, still seeing the auction open; then it runs Auction.BuyNow
// (refused once there is a bid: ErrBuyNowClosed) and Settle. A refusal from either side rolls
// everything back. It holds the same lock as AcceptBid, so a bid and a
// buy-now at the same moment can't both win: whichever locks first decides.
func (s *Service) BuyNow(ctx context.Context, auctionID, buyerID string, record PlaceFunc) (Details, error) {
	a, err := s.repo.Change(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		at := s.now()
		if err := record(ctx, q, Locked{Details: a.Details(), State: a.State(), At: at}); err != nil {
			return err
		}
		if err := a.BuyNow(buyerID, at); err != nil {
			return err
		}
		return a.Settle(at)
	})
	if err != nil {
		return Details{}, err
	}
	s.publish(ctx, a.TakeEvents())
	return a.Details(), nil
}

// Sell completes the deal with buyerID at price (the checkout module calls it with its order's
// buyer and price once both parties have confirmed the handover): AwaitingCompletion → Sold,
// publishing AuctionSold. A buyer who isn't the auction's current one (a stale order of a
// buyer who backed out) is ErrNotParty; another price is ErrInvalid. Selling an auction that
// is already sold to the same buyer does nothing, so a caller can retry after a failure.
func (s *Service) Sell(ctx context.Context, auctionID, buyerID string, price money.Money) error {
	_, err := s.change(ctx, auctionID, func(_ context.Context, _ dbgen.DBTX, a *Auction) error {
		if buyerID == "" || buyerID != a.details.BuyerID {
			return fmt.Errorf("%w: %s is not the buyer of auction %s", ErrNotParty, buyerID, auctionID)
		}
		if a.State() == StateSold && price == a.details.Price {
			return nil
		}
		return a.Sell(price, s.now())
	})
	return err
}

// Role is a user's side of a deal.
type Role string

const (
	RoleSeller Role = "seller"
	// RoleBuyer is the high bidder in a negotiation, the bidder a second-chance offer went to,
	// and the buyer after a win.
	RoleBuyer Role = "buyer"
)

// Deal is an auction after bidding as one of its parties sees it (Role is empty for a
// moderator's action). Details holds the hidden reserve: callers must not show it.
type Deal struct {
	Details
	State StateName
	Role  Role
}

// Deal returns the deal of an auction whose bidding is over, for its seller or its current
// buyer (ErrNotFound for anyone else, and before the end).
func (s *Service) Deal(ctx context.Context, auctionID, userID string) (Deal, error) {
	a, err := s.repo.ByID(ctx, auctionID)
	if err != nil {
		return Deal{}, err
	}
	d := Deal{Details: a.Details(), State: a.State()}
	switch {
	case !biddingOver(d.State) || userID == "":
		return Deal{}, ErrNotFound
	case userID == d.SellerID:
		d.Role = RoleSeller
	case userID == d.BuyerID:
		d.Role = RoleBuyer
	default:
		return Deal{}, ErrNotFound
	}
	return d, nil
}

// MakeOffer is an offer or counter-offer in a negotiation, by the seller or the high bidder,
// in the listing's currency (ErrInvalid otherwise).
func (s *Service) MakeOffer(ctx context.Context, auctionID, userID string, amount money.Money) (Deal, error) {
	return s.dealChange(ctx, auctionID, userID, func(a *Auction, now time.Time) error {
		return a.MakeOffer(userID, amount, now)
	})
}

// Accept agrees to the standing offer of a negotiation, or to a second-chance offer:
// → AwaitingCompletion (AuctionWon; checkout starts the order).
func (s *Service) Accept(ctx context.Context, auctionID, userID string) (Deal, error) {
	return s.dealChange(ctx, auctionID, userID, func(a *Auction, now time.Time) error {
		return a.Accept(userID, now)
	})
}

// Decline walks away from a negotiation or a second-chance offer: → Unsold.
func (s *Service) Decline(ctx context.Context, auctionID, userID string) (Deal, error) {
	return s.dealChange(ctx, auctionID, userID, func(a *Auction, now time.Time) error {
		return a.Decline(userID, now)
	})
}

// The moderator's operations below are called by the messaging module (moderator actions in a
// deal thread). They return only an error: messaging reloads what it shows.

// BackOut is a moderator marking buyerID as backed out: AwaitingCompletion → BuyerBackedOut.
// ErrNotParty if buyerID is no longer the auction's buyer (the moderator acted from an old
// thread).
func (s *Service) BackOut(ctx context.Context, auctionID, buyerID string) error {
	return s.backOut(ctx, auctionID, buyerID, true)
}

// BuyerBackOut is the buyer withdrawing from a won deal (the checkout module calls it).
// ErrNotParty if buyerID isn't the auction's buyer.
func (s *Service) BuyerBackOut(ctx context.Context, auctionID, buyerID string) error {
	return s.backOut(ctx, auctionID, buyerID, false)
}

// backOut records the back-out with the transition, so the buyer never gets a second-chance
// offer for this auction.
func (s *Service) backOut(ctx context.Context, auctionID, buyerID string, byModerator bool) error {
	_, err := s.change(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		if a.State() != StateAwaitingCompletion {
			return a.refuse("back out of")
		}
		if buyerID != a.details.BuyerID {
			return ErrNotParty
		}
		now := s.now()
		if err := a.BackOut(byModerator, now); err != nil {
			return err
		}
		return s.repo.RecordBackOut(ctx, q, a.details.ID, a.details.BuyerID, byModerator, now)
	})
	return err
}

// OfferSecondChance is a moderator offering the car to the next bidder after a back-out: the
// best standing bid from someone who hasn't backed out of this auction, at that bid.
// ErrNoNextBidder if there is nobody left; the moderator then marks it unsold.
func (s *Service) OfferSecondChance(ctx context.Context, auctionID string) error {
	return s.moderate(ctx, auctionID, func(ctx context.Context, q dbgen.DBTX, a *Auction) error {
		if a.State() != StateBuyerBackedOut {
			return a.refuse("offer a second chance on")
		}
		exclude, err := s.repo.BackedOut(ctx, q, a.details.ID)
		if err != nil {
			return err
		}
		next, err := s.outcomes.NextBid(ctx, q, a.details.ID, append(exclude, a.details.SellerID))
		if err != nil {
			return fmt.Errorf("auction: read the next bid: %w", err)
		}
		if next.HighBidderID == "" {
			return ErrNoNextBidder
		}
		return a.OfferSecondChance(next.HighBidderID, next.HighBid, s.now())
	})
}

// ExtendNegotiation is a moderator giving a negotiation more time.
func (s *Service) ExtendNegotiation(ctx context.Context, auctionID string, by time.Duration) error {
	return s.moderate(ctx, auctionID, func(_ context.Context, _ dbgen.DBTX, a *Auction) error {
		return a.ExtendNegotiation(by, s.now())
	})
}

// MarkUnsold is a moderator closing a deal without a sale (AwaitingCompletion, Negotiation,
// BuyerBackedOut, SecondChanceOffer → Unsold). buyerID is the buyer of the deal the moderator is
// looking at: ErrNotParty if the car has since been won by someone else (the moderator acted
// from an old thread). The other states aren't checked: a second-chance offer has no thread of
// its own until it is accepted, so it is closed from the previous buyer's.
func (s *Service) MarkUnsold(ctx context.Context, auctionID, buyerID string) error {
	return s.moderate(ctx, auctionID, func(_ context.Context, _ dbgen.DBTX, a *Auction) error {
		if a.State() == StateAwaitingCompletion && buyerID != a.details.BuyerID {
			return ErrNotParty
		}
		return a.MarkUnsold(s.now())
	})
}

// Relist records that the seller listed an unsold car again (vehicle's Relist, a Prototype
// clone of the listing): Unsold → Relisted, which publishes AuctionRelisted. Only the seller;
// anyone else gets ErrNotFound. ErrInvalidTransition unless the auction is unsold.
func (s *Service) Relist(ctx context.Context, listingID, sellerID string) error {
	a, err := s.repo.ByListing(ctx, listingID)
	if err != nil {
		return err
	}
	if a.Details().SellerID != sellerID {
		return ErrNotFound
	}
	_, err = s.change(ctx, a.Details().ID, func(_ context.Context, _ dbgen.DBTX, a *Auction) error {
		return a.Relist(s.now())
	})
	return err
}

// dealChange runs a party's deal operation and returns the deal as that party now sees it
// (after accepting a second-chance offer or declining, still the same party).
func (s *Service) dealChange(ctx context.Context, auctionID, userID string, op func(a *Auction, now time.Time) error) (Deal, error) {
	var role Role
	a, err := s.change(ctx, auctionID, func(_ context.Context, _ dbgen.DBTX, a *Auction) error {
		switch userID {
		case "":
			return ErrNotParty
		case a.details.SellerID:
			role = RoleSeller
		default:
			role = RoleBuyer
		}
		return op(a, s.now())
	})
	if err != nil {
		return Deal{}, err
	}
	return Deal{Details: a.Details(), State: a.State(), Role: role}, nil
}

// change runs fn on the locked auction (Repository.Change) and publishes its events after the
// commit.
func (s *Service) change(ctx context.Context, auctionID string, fn ChangeFunc) (*Auction, error) {
	a, err := s.repo.Change(ctx, auctionID, fn)
	if err != nil {
		return nil, err
	}
	s.publish(ctx, a.TakeEvents())
	return a, nil
}

// moderate is change for a moderator's action, which needs no result.
func (s *Service) moderate(ctx context.Context, auctionID string, fn ChangeFunc) error {
	_, err := s.change(ctx, auctionID, fn)
	return err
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
