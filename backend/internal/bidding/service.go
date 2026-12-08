package bidding

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// Auctions is what bidding needs from the auction module: its row lock, with the anti-sniping
// rule for a bid (AcceptBid) or without it (WithLock). auction.Service implements it.
type Auctions interface {
	AcceptBid(ctx context.Context, auctionID string, place auction.PlaceFunc) (auction.Details, error)
	WithLock(ctx context.Context, auctionID string, fn auction.PlaceFunc) (auction.Details, error)
}

// Service is the Invoker of the bid commands.
type Service struct {
	auctions Auctions
	store    *Store
	chain    BidHandler
	bus      eventbus.Publisher
	logger   *slog.Logger
}

// NewService returns the bidding service. chain validates every bid (DefaultChain).
func NewService(auctions Auctions, store *Store, chain BidHandler, bus eventbus.Publisher, logger *slog.Logger) *Service {
	return &Service{auctions: auctions, store: store, chain: chain, bus: bus, logger: logger}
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
	_, err := cmd.lock(s.auctions)(ctx, cmd.AuctionID(), func(ctx context.Context, q dbgen.DBTX, l auction.Locked) error {
		id, err := parseUUIDs(l.ID)
		if err != nil {
			return err
		}
		c, err := s.store.context(ctx, q, id[0])
		if err != nil {
			return err
		}
		book, err := s.store.book(ctx, q, id[0], c.currency)
		if err != nil {
			return err
		}
		ex := &Execution{Auction: l, StartPrice: c.startPrice, CategoryPath: c.categoryPath, Book: book, Chain: s.chain}
		if rec, event, err = cmd.Execute(ctx, ex); err != nil {
			return err
		}
		return s.store.save(ctx, q, rec)
	})
	if errors.Is(err, auction.ErrBiddingClosed) || errors.Is(err, auction.ErrInvalidTransition) {
		// The auction's own check (Auction.OnBid) answered before the chain ran.
		err = fmt.Errorf("%w: %w", ErrAuctionNotOpen, err)
	}
	if err != nil {
		return Record{}, err
	}
	if err := s.bus.Publish(ctx, event); err != nil {
		s.logger.ErrorContext(ctx, "bidding: publish event", "event", event.EventName(), "err", err)
	}
	return rec, nil
}

// Replay rebuilds an auction's bids from its command log alone: every logged command's
// effect, in execution order, starting from an empty book. Its result must equal the stored
// bids (Store.Book); the log is the history, the bids table a view of it.
func (s *Service) Replay(ctx context.Context, auctionID string) (*Book, error) {
	recs, err := s.store.Records(ctx, auctionID)
	if err != nil {
		return nil, err
	}
	stored, err := s.store.Book(ctx, auctionID)
	if err != nil {
		return nil, err
	}
	book := &Book{AuctionID: stored.AuctionID, Currency: stored.Currency}
	for _, r := range recs {
		if err := r.apply(book); err != nil {
			return nil, fmt.Errorf("bidding: replay command %d: %w", r.Seq, err)
		}
	}
	return book, nil
}
