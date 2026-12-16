package bidding

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Command pattern: every change to an auction's bids is a command object.
//
//   - Command: the Command interface. Execute checks the command against the locked auction,
//     applies it to the bid book and returns what it did as a Record.
//   - ConcreteCommands: PlaceBid, RetractBid, BuyNow.
//   - Receiver: Book, the bids of one auction (loaded and saved by the store).
//   - Invoker: Service.Execute. It takes the auction's row lock, runs the command, saves the
//     bids and the command log in the same transaction, and publishes the event after commit.
//   - Client: Handler (handler.go) builds a command from each bid request.
//
// Executed commands are logged to bid_commands as Records, in execution order. A Record is the
// command after it ran (with its bid ID and time), and Record.apply is its effect without the
// checks, so replaying the log (Service.Replay) rebuilds the bids exactly.

// RetractCutoff: a bid can be retracted until this long before the auction's end. A
// placeholder until the business sets it; it stops a bidder from pushing the price up and
// pulling out at the last moment.
const RetractCutoff = time.Hour

var (
	ErrBidNotFound      = errors.New("bidding: bid not found")
	ErrNotYourBid       = errors.New("bidding: you can only retract your own bid")
	ErrAlreadyRetracted = errors.New("bidding: the bid was already retracted")
	ErrRetractClosed    = errors.New("bidding: bids can't be retracted this close to the end")
)

// Bid is one bid of an auction.
type Bid struct {
	ID          string
	BidderID    string
	Amount      money.Money // in the auction's currency
	PlacedAt    time.Time
	RetractedAt time.Time // zero while the bid stands
}

// Standing reports whether the bid counts (it wasn't retracted).
func (b Bid) Standing() bool { return b.RetractedAt.IsZero() }

// Book is the bids of one auction, in the order they were placed: the commands' receiver.
type Book struct {
	AuctionID string
	Currency  money.Currency
	Bids      []Bid
}

// High returns the highest standing bid; on equal amounts the earlier one. ok is false when no
// bid stands.
func (b *Book) High() (high Bid, ok bool) {
	for _, bid := range b.Bids {
		if bid.Standing() && (!ok || bid.Amount.Amount > high.Amount.Amount) {
			high, ok = bid, true
		}
	}
	return high, ok
}

func (b *Book) find(bidID string) (*Bid, error) {
	i := slices.IndexFunc(b.Bids, func(bid Bid) bool { return bid.ID == bidID })
	if i < 0 {
		return nil, fmt.Errorf("%w: %s", ErrBidNotFound, bidID)
	}
	return &b.Bids[i], nil
}

// Kind names a command in the log.
type Kind string

const (
	KindPlaceBid   Kind = "place_bid"
	KindRetractBid Kind = "retract_bid"
	KindBuyNow     Kind = "buy_now"
)

// Record is an executed command as it is logged in bid_commands: what was done, by whom, to
// which bid and when. Seq is its place in the log (0 until stored).
type Record struct {
	Seq       int64
	Kind      Kind
	AuctionID string
	IssuedBy  string
	BidID     string
	Amount    money.Money // place_bid and buy_now only
	At        time.Time
}

// apply is the command's effect on the book, without its checks: Execute calls it after the
// checks pass, and Replay calls it for every logged command.
func (r Record) apply(b *Book) error {
	switch r.Kind {
	case KindPlaceBid, KindBuyNow: // a purchase is the auction's last bid, at the buy-now price
		if slices.ContainsFunc(b.Bids, func(bid Bid) bool { return bid.ID == r.BidID }) {
			return fmt.Errorf("bidding: replay: bid %s placed twice", r.BidID)
		}
		b.Bids = append(b.Bids, Bid{ID: r.BidID, BidderID: r.IssuedBy, Amount: r.Amount, PlacedAt: r.At})
		return nil
	case KindRetractBid:
		bid, err := b.find(r.BidID)
		if err != nil {
			return err
		}
		if !bid.Standing() {
			return fmt.Errorf("%w: %s", ErrAlreadyRetracted, r.BidID)
		}
		bid.RetractedAt = r.At
		return nil
	}
	return fmt.Errorf("bidding: unknown command kind %q", r.Kind)
}

// Command is a change to an auction's bids.
type Command interface {
	AuctionID() string
	// Execute checks the command against the locked auction (ex) and applies it to ex.book.
	// It returns the Record to log and the event to publish after the commit (nil: none).
	Execute(ctx context.Context, ex *Execution) (Record, eventbus.Event, error)
	// lock picks the auction operation the command runs under: a placed bid takes the
	// anti-sniping rule (AcceptBid), a retraction may reopen buy-now (AcceptRetraction), a
	// purchase ends the auction (BuyNow).
	lock(a Auctions) lockFunc
}

type lockFunc func(ctx context.Context, auctionID string, fn auction.PlaceFunc) (auction.Details, error)

// Execution is what a command runs against, all read inside the auction's locked transaction.
type Execution struct {
	Auction      auction.Locked // its details and state, and the time taken after the lock
	StartPrice   money.Money
	CategoryPath []string
	Book         *Book
	Chain        BidHandler // the bid validation chain (PlaceBid)
	BuyNowChain  BidHandler // the purchase validation chain (BuyNow)
	// CheckBidder read-locks the bidder's account in the bid's transaction and tells whether it
	// still exists (not deleted at the same moment), so a deleted account can't lead an auction.
	// A deleted bidder is refused like an unverified one. Nil in tests that keep everything in memory.
	CheckBidder func(ctx context.Context, bidderID string) (bool, error)
}

// validate sends bidder's attempt at amount through chain.
func (ex *Execution) validate(ctx context.Context, chain BidHandler, bidder Bidder, amount money.Money) error {
	if ex.CheckBidder != nil {
		ok, err := ex.CheckBidder(ctx, bidder.ID)
		if err != nil {
			return err
		}
		bidder.Verified = bidder.Verified && ok
	}
	high, hasBids := ex.Book.High()
	return chain.Handle(ctx, BidAttempt{
		Bidder: bidder,
		Auction: AuctionSnapshot{
			ID: ex.Auction.ID, SellerID: ex.Auction.SellerID, State: ex.Auction.State,
			EndsAt: ex.Auction.EndsAt, Currency: ex.Auction.Currency, StartPrice: ex.StartPrice,
			HighBid: high.Amount, HasBids: hasBids, CategoryPath: ex.CategoryPath,
		},
		Amount: amount,
		At:     ex.Auction.At,
	})
}

// PlaceBid places Amount on the auction for Bidder. It must pass the validation chain.
type PlaceBid struct {
	Auction string
	Bidder  Bidder
	Amount  money.Money
}

func (c PlaceBid) AuctionID() string        { return c.Auction }
func (c PlaceBid) lock(a Auctions) lockFunc { return a.AcceptBid }

func (c PlaceBid) Execute(ctx context.Context, ex *Execution) (Record, eventbus.Event, error) {
	previous, hadBids := ex.Book.High()
	if err := ex.validate(ctx, ex.Chain, c.Bidder, c.Amount); err != nil {
		return Record{}, nil, err
	}
	// The auction's stored ID, not c.Auction as the client typed it (e.g. in upper case), so
	// records and events match the database and the auction's own events.
	rec := Record{Kind: KindPlaceBid, AuctionID: ex.Auction.ID, IssuedBy: c.Bidder.ID,
		BidID: uuid.NewV7().String(), Amount: c.Amount, At: ex.Auction.At}
	if err := rec.apply(ex.Book); err != nil {
		return Record{}, nil, err
	}
	e := BidPlaced{AuctionID: ex.Auction.ID, ListingID: ex.Auction.ListingID, BidID: rec.BidID,
		BidderID: c.Bidder.ID, Amount: c.Amount, PlacedAt: rec.At, EndsAt: ex.Auction.EndsAt}
	if hadBids && previous.BidderID != c.Bidder.ID {
		e.OutbidBidderID = previous.BidderID
	}
	return rec, e, nil
}

// RetractBid withdraws one of the bidder's own standing bids, while the auction is open and
// until RetractCutoff before its end. If it was the high bid, the next highest standing bid
// becomes the high bid.
type RetractBid struct {
	Auction  string
	BidderID string
	BidID    string
}

func (c RetractBid) AuctionID() string        { return c.Auction }
func (c RetractBid) lock(a Auctions) lockFunc { return a.AcceptRetraction }

func (c RetractBid) Execute(_ context.Context, ex *Execution) (Record, eventbus.Event, error) {
	a := ex.Auction
	if a.State != auction.StateActive && a.State != auction.StateExtended {
		return Record{}, nil, fmt.Errorf("%w: it is %s", ErrAuctionNotOpen, a.State)
	}
	if !a.At.Before(a.EndsAt.Add(-RetractCutoff)) {
		return Record{}, nil, fmt.Errorf("%w: until %s before the end", ErrRetractClosed, RetractCutoff)
	}
	bid, err := ex.Book.find(c.BidID)
	if err != nil {
		return Record{}, nil, err
	}
	if bid.BidderID != c.BidderID {
		return Record{}, nil, ErrNotYourBid
	}
	if !bid.Standing() {
		return Record{}, nil, ErrAlreadyRetracted
	}
	retracted := *bid
	rec := Record{Kind: KindRetractBid, AuctionID: a.ID, IssuedBy: c.BidderID, BidID: c.BidID, At: a.At}
	if err := rec.apply(ex.Book); err != nil {
		return Record{}, nil, err
	}
	e := BidRetracted{AuctionID: a.ID, ListingID: a.ListingID, BidID: c.BidID, BidderID: c.BidderID,
		Amount: retracted.Amount, RetractedAt: a.At}
	if high, ok := ex.Book.High(); ok {
		e.HighBidderID, e.HighBid = high.BidderID, high.Amount
	}
	return rec, e, nil
}

// BuyNow buys the car at its listing's buy-now price, which ends the auction at once. Buyer must
// pass the purchase chain. Whether buy-now is still available (no bid yet) is the auction
// State's decision: auction.Service.BuyNow makes it in the same transaction, after Execute.
type BuyNow struct {
	Auction string
	Buyer   Bidder
}

func (c BuyNow) AuctionID() string { return c.Auction }

func (c BuyNow) lock(a Auctions) lockFunc {
	return func(ctx context.Context, auctionID string, record auction.PlaceFunc) (auction.Details, error) {
		return a.BuyNow(ctx, auctionID, c.Buyer.ID, record)
	}
}

// Execute returns no event: the auction publishes the sale (AuctionEnded with BoughtNow, then
// AuctionWon).
func (c BuyNow) Execute(ctx context.Context, ex *Execution) (Record, eventbus.Event, error) {
	price, ok := ex.Auction.Terms.BuyNowPrice()
	if !ok {
		return Record{}, nil, auction.ErrNoBuyNow
	}
	if err := ex.validate(ctx, ex.BuyNowChain, c.Buyer, price); err != nil {
		return Record{}, nil, err
	}
	rec := Record{Kind: KindBuyNow, AuctionID: ex.Auction.ID, IssuedBy: c.Buyer.ID,
		BidID: uuid.NewV7().String(), Amount: price, At: ex.Auction.At}
	if err := rec.apply(ex.Book); err != nil {
		return Record{}, nil, err
	}
	return rec, nil, nil
}
