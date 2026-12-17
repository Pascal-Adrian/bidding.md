package bidding

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Chain of Responsibility pattern: the checks a bid must pass before it is placed.
//
//   - Handler: BidHandler. Handle checks one rule and either rejects the bid (returns an
//     error, the chain stops) or passes it to the next handler.
//   - ConcreteHandlers: AuctionOpen, BidderVerified, NotBackedOut, NotSeller, MinimumIncrement,
//     BidLimit.
//   - The link to the next handler lives in link, embedded in every handler; Chain wires
//     handlers together in the order given.
//   - Client: PlaceBid.Execute and BuyNow.Execute (command.go) call Handle on their chain's
//     first handler, inside the auction's locked transaction; main builds both chains once
//     (DefaultChain, BuyNowChain) from the same handler types.
//
// Each handler knows only its own rule and that there may be a next one, so rules can be
// added, removed or reordered where the chain is built, without touching the others. The
// order: who is bidding (verified, not banned for backing out, not the seller), then the
// auction (open), then the amount (minimum, limit). When placing a bid, Auction.OnBid (the
// anti-sniping rule in auction.Service.AcceptBid) runs before the chain, so on a scheduled or
// ended auction that check answers first (auction_not_open), whoever is bidding; on a running
// auction the chain's order holds.

// Bidder is who places the bid, as the bidding service knows them from the session and the
// user module.
type Bidder struct {
	ID       string
	Verified bool // email and phone verified (auth.Identity.Verified)
	// CompletedDeals counts sales the bidder completed as a buyer. The new-account bid limit
	// applies until the first one. The handler reads it from checkout (Purchases).
	CompletedDeals int
	// BackedOut: they won an auction once and backed out. Read from the database while the
	// auction is locked (Execution.Account), not set by the handler.
	BackedOut bool
}

// AuctionSnapshot is the auction as the bid sees it, read while its row is locked
// (auction.Service.AcceptBid), so it can't change while the chain runs.
type AuctionSnapshot struct {
	ID           string
	SellerID     string
	State        auction.StateName
	EndsAt       time.Time
	Currency     money.Currency
	StartPrice   money.Money // the first bid must be at least this
	HighBid      money.Money // zero while HasBids is false
	HasBids      bool
	CategoryPath []string // slugs from the root, e.g. vehicles, cars, sedan (increments per category)
}

// BidAttempt is the request the chain checks. Handlers read it and never change it.
type BidAttempt struct {
	Bidder  Bidder
	Auction AuctionSnapshot
	Amount  money.Money // in the auction's currency
	At      time.Time
}

// Why a bid was rejected. Each handler returns one of these, wrapped with details.
var (
	ErrAuctionNotOpen = errors.New("bidding: the auction is not taking bids")
	ErrNotVerified    = errors.New("bidding: verify your email and phone to bid")
	ErrBanned         = errors.New("bidding: you backed out of an auction you won, so you can't bid any more")
	ErrOwnAuction     = errors.New("bidding: you can't bid on your own auction")
	ErrWrongCurrency  = errors.New("bidding: the bid must be in the auction's currency")
	ErrBelowMinimum   = errors.New("bidding: the bid is below the minimum")
	ErrOverLimit      = errors.New("bidding: the bid is above your account's limit")
)

// BidHandler is one link of the chain. The unexported setNext keeps the handlers in this
// package, where Chain wires them.
type BidHandler interface {
	Handle(ctx context.Context, b BidAttempt) error
	setNext(next BidHandler)
}

// link is the part every handler shares: the next handler, and passing the bid on to it.
type link struct {
	next BidHandler
}

func (l *link) setNext(next BidHandler) { l.next = next }

// passOn hands the bid to the next handler; the end of the chain accepts it.
func (l *link) passOn(ctx context.Context, b BidAttempt) error {
	if l.next == nil {
		return nil
	}
	return l.next.Handle(ctx, b)
}

// Chain links the handlers in order and returns the first one. It panics without handlers.
func Chain(handlers ...BidHandler) BidHandler {
	if len(handlers) == 0 {
		panic("bidding: Chain needs at least one handler")
	}
	for i := range len(handlers) - 1 {
		handlers[i].setNext(handlers[i+1])
	}
	return handlers[0]
}

// DefaultNewAccountLimit is the highest bid, in EUR, of a bidder without a completed deal.
// A placeholder until the business sets it.
var DefaultNewAccountLimit = money.Money{Amount: 100_000_00, Currency: money.EUR}

// DefaultChain is the platform's bid validation, in order: the bidder is verified, never
// backed out of a won auction and isn't the seller, the auction is open, the amount reaches the minimum, and it is within the
// bidder's limit.
func DefaultChain(increments *IncrementSchedule, rates money.Rates) BidHandler {
	return Chain(
		&BidderVerified{},
		&NotBackedOut{},
		&NotSeller{},
		&AuctionOpen{},
		&MinimumIncrement{Increments: increments},
		&BidLimit{Rates: rates, NewAccountMax: DefaultNewAccountLimit},
	)
}

// BuyNowChain validates a purchase at the buy-now price: the same handlers as a bid, without
// the minimum (the price is the seller's, not the buyer's).
func BuyNowChain(rates money.Rates) BidHandler {
	return Chain(
		&BidderVerified{},
		&NotBackedOut{},
		&NotSeller{},
		&AuctionOpen{},
		&BidLimit{Rates: rates, NewAccountMax: DefaultNewAccountLimit},
	)
}

// AuctionOpen: the auction takes bids (active or extended) and the bid is before the end.
type AuctionOpen struct{ link }

func (h *AuctionOpen) Handle(ctx context.Context, b BidAttempt) error {
	a := b.Auction
	if a.State != auction.StateActive && a.State != auction.StateExtended {
		return fmt.Errorf("%w: it is %s", ErrAuctionNotOpen, a.State)
	}
	if !b.At.Before(a.EndsAt) {
		return fmt.Errorf("%w: it ended at %s", ErrAuctionNotOpen, a.EndsAt.Format(time.RFC3339))
	}
	return h.passOn(ctx, b)
}

// BidderVerified: the bidder verified their email and phone.
type BidderVerified struct{ link }

func (h *BidderVerified) Handle(ctx context.Context, b BidAttempt) error {
	if !b.Bidder.Verified {
		return ErrNotVerified
	}
	return h.passOn(ctx, b)
}

// NotBackedOut: a buyer who backed out of an auction they had won is banned from bidding and
// buying (ADR 0019).
type NotBackedOut struct{ link }

func (h *NotBackedOut) Handle(ctx context.Context, b BidAttempt) error {
	if b.Bidder.BackedOut {
		return ErrBanned
	}
	return h.passOn(ctx, b)
}

// NotSeller: sellers can't bid their own car up (shill bidding).
type NotSeller struct{ link }

func (h *NotSeller) Handle(ctx context.Context, b BidAttempt) error {
	if b.Bidder.ID == b.Auction.SellerID {
		return ErrOwnAuction
	}
	return h.passOn(ctx, b)
}

// MinimumIncrement: the bid is in the auction's currency and at least MinimumBid: the start
// price for the first bid, then the high bid plus the category's increment (Strategy).
type MinimumIncrement struct {
	link
	Increments *IncrementSchedule
}

func (h *MinimumIncrement) Handle(ctx context.Context, b BidAttempt) error {
	a := b.Auction
	if b.Amount.Currency != a.Currency {
		return fmt.Errorf("%w: %s, not %s", ErrWrongCurrency, a.Currency, b.Amount.Currency)
	}
	minimum, err := MinimumBid(h.Increments.For(a.CategoryPath), a.StartPrice, a.HighBid, a.HasBids)
	if err != nil {
		return err
	}
	if b.Amount.Amount < minimum.Amount {
		return fmt.Errorf("%w: at least %s", ErrBelowMinimum, minimum)
	}
	return h.passOn(ctx, b)
}

// BidLimit: a bidder without a completed deal may bid at most NewAccountMax (in EUR, so the
// limit is the same for listings in any currency). After the first completed deal there is
// no limit. There is no balance or deposit to check: the platform doesn't take payments.
type BidLimit struct {
	link
	Rates         money.Rates
	NewAccountMax money.Money // EUR
}

func (h *BidLimit) Handle(ctx context.Context, b BidAttempt) error {
	if b.Bidder.CompletedDeals > 0 {
		return h.passOn(ctx, b)
	}
	eur, err := h.Rates.ToEUR(ctx, b.Amount)
	if errors.Is(err, money.ErrTooLarge) { // too large to convert: certainly above the limit
		return fmt.Errorf("%w: new accounts can bid up to %s until their first completed purchase", ErrOverLimit, h.NewAccountMax)
	}
	if err != nil {
		return fmt.Errorf("bidding: bid limit: %w", err)
	}
	if eur.Amount > h.NewAccountMax.Amount {
		return fmt.Errorf("%w: new accounts can bid up to %s until their first completed purchase", ErrOverLimit, h.NewAccountMax)
	}
	return h.passOn(ctx, b)
}
