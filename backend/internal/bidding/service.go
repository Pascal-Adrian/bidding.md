package bidding

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/uow"
)

// Auctions is what bidding needs from the auction module: its row lock, with the anti-sniping
// rule for a bid (AcceptBid), with the "no bid stands any more" check for a retraction
// (AcceptRetraction), or ending the auction for a purchase (BuyNow). auction.Service implements it.
type Auctions interface {
	AcceptBid(ctx context.Context, auctionID string, place auction.PlaceFunc) (auction.Details, error)
	AcceptRetraction(ctx context.Context, auctionID string, retract auction.PlaceFunc) (auction.Details, error)
	BuyNow(ctx context.Context, auctionID, buyerID string, record auction.PlaceFunc) (auction.Details, error)
}

// Service is the Invoker of the bid commands.
type Service struct {
	auctions    Auctions
	repo        Repository
	chain       BidHandler
	buyNowChain BidHandler
	increments  *IncrementSchedule
	bus         eventbus.Publisher
	logger      *slog.Logger
}

// NewService returns the bidding service. chain validates every bid (DefaultChain)
// and buyNowChain every purchase (BuyNowChain); increments gives the minimum next bid in History (the same schedule as the chain's).
func NewService(auctions Auctions, repo Repository, chain, buyNowChain BidHandler, increments *IncrementSchedule,
	bus eventbus.Publisher, logger *slog.Logger) *Service {
	return &Service{auctions: auctions, repo: repo, chain: chain, buyNowChain: buyNowChain, increments: increments, bus: bus, logger: logger}
}

// Execute runs a command: with the auction row locked (SELECT … FOR UPDATE, through the
// auction module) it loads the bids, lets the command check and apply itself, and writes the
// bids and the command log in that one transaction. A rejected command changes nothing and
// isn't logged. The event is published after the commit.
func (s *Service) Execute(ctx context.Context, cmd Command) (Record, error) {
	var (
		rec   Record
		event eventbus.Event
	)
	_, err := cmd.lock(s.auctions)(ctx, cmd.AuctionID(), func(ctx context.Context, tx uow.Tx, l auction.Locked) error {
		sheet, err := s.repo.LockedSheet(ctx, tx, l.ID)
		if err != nil {
			return err
		}
		ex := &Execution{Auction: l, Sheet: sheet, Chain: s.chain, BuyNowChain: s.buyNowChain,
			Account: func(ctx context.Context, bidderID string) (Account, error) {
				return s.repo.LockBidder(ctx, tx, bidderID)
			}}
		if rec, event, err = cmd.Execute(ctx, ex); err != nil {
			return err
		}
		return s.repo.Save(ctx, tx, rec)
	})
	if errors.Is(err, auction.ErrBiddingClosed) || errors.Is(err, auction.ErrInvalidTransition) {
		// The auction's own check (Auction.OnBid) answered before the chain ran.
		err = fmt.Errorf("%w: %w", ErrAuctionNotOpen, err)
	}
	if err != nil {
		return Record{}, err
	}
	if event == nil {
		return rec, nil
	}
	if err := s.bus.Publish(ctx, event); err != nil {
		s.logger.ErrorContext(ctx, "bidding: publish event", "event", event.EventName(), "err", err)
	}
	return rec, nil
}

// Replay rebuilds an auction's bids from its command log alone: every logged command's
// effect, in execution order, starting from an empty book. Its result must equal the stored
// bids (Repository.Sheet); the log is the history, the bids table a view of it.
func (s *Service) Replay(ctx context.Context, auctionID string) (*Book, error) {
	recs, err := s.repo.Records(ctx, auctionID)
	if err != nil {
		return nil, err
	}
	stored, err := s.repo.Sheet(ctx, auctionID)
	if err != nil {
		return nil, err
	}
	book := &Book{AuctionID: stored.Book.AuctionID, Currency: stored.Book.Currency}
	for _, r := range recs {
		if err := r.apply(book); err != nil {
			return nil, fmt.Errorf("bidding: replay command %d: %w", r.Seq, err)
		}
	}
	return book, nil
}

// History is an auction's bids as the bid panel shows them.
type History struct {
	Book
	High       Bid // the standing high bid; zero when HasHigh is false
	HasHigh    bool
	MinimumBid money.Money
}

// History returns the auction's bids, retracted ones included, its high bid and the minimum
// next bid (the same rule the validation chain applies). It reads without the auction's lock:
// a bid placed a moment later only makes the answer a moment old.
func (s *Service) History(ctx context.Context, auctionID string) (History, error) {
	sheet, err := s.repo.Sheet(ctx, auctionID)
	if err != nil {
		return History{}, err
	}
	h := History{Book: *sheet.Book}
	h.High, h.HasHigh = h.Book.High()
	h.MinimumBid, err = MinimumBid(s.increments.For(sheet.CategoryPath), sheet.StartPrice, h.High.Amount, h.HasHigh)
	if err != nil {
		return History{}, fmt.Errorf("bidding: minimum bid: %w", err)
	}
	return h, nil
}
