package bidding

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

var testNow = time.Date(2027, 1, 12, 15, 0, 0, 0, time.UTC)

// validAttempt is a bid every handler accepts: a verified bidder with a completed deal bids
// €12 100 on someone else's active car auction whose high bid is €12 000 (step €100).
func validAttempt() BidAttempt {
	return BidAttempt{
		Bidder: Bidder{ID: "bidder", Verified: true, CompletedDeals: 1},
		Auction: AuctionSnapshot{
			ID: "auction", SellerID: "seller", State: auction.StateActive,
			EndsAt: testNow.Add(time.Hour), Currency: money.EUR,
			StartPrice: eur(5_000_00), HighBid: eur(12_000_00), HasBids: true,
			CategoryPath: []string{"vehicles", "cars", "sedan"},
		},
		Amount: eur(12_100_00),
		At:     testNow,
	}
}

// spy is a handler that records whether the bid reached it. Put after a handler, it shows
// whether that handler passed the bid on.
type spy struct{ called int }

func (s *spy) Handle(context.Context, BidAttempt) error { s.called++; return nil }
func (s *spy) setNext(BidHandler)                       {}

// newBidLimit is the limit handler with the default limit and the placeholder rates.
func newBidLimit() BidHandler {
	return &BidLimit{Rates: money.PlaceholderRates(), NewAccountMax: DefaultNewAccountLimit}
}

// TestHandlersAlone runs each handler on its own, with a spy as its next: a valid bid must be
// passed on, a rejected one must stop there with that handler's error.
func TestHandlersAlone(t *testing.T) {
	increments := DefaultIncrementSchedule()
	tests := []struct {
		name    string
		handler func() BidHandler
		change  func(b *BidAttempt)
		wantErr error // nil = passed on to the next handler
	}{
		// AuctionOpen
		{"open: active", func() BidHandler { return &AuctionOpen{} }, nil, nil},
		{"open: extended", func() BidHandler { return &AuctionOpen{} }, func(b *BidAttempt) { b.Auction.State = auction.StateExtended }, nil},
		{"open: one second before the end", func() BidHandler { return &AuctionOpen{} }, func(b *BidAttempt) { b.At = b.Auction.EndsAt.Add(-time.Second) }, nil},
		{"open: scheduled", func() BidHandler { return &AuctionOpen{} }, func(b *BidAttempt) { b.Auction.State = auction.StateScheduled }, ErrAuctionNotOpen},
		{"open: ended", func() BidHandler { return &AuctionOpen{} }, func(b *BidAttempt) { b.Auction.State = auction.StateEnded }, ErrAuctionNotOpen},
		{"open: at the end time", func() BidHandler { return &AuctionOpen{} }, func(b *BidAttempt) { b.At = b.Auction.EndsAt }, ErrAuctionNotOpen},

		// BidderVerified
		{"verified", func() BidHandler { return &BidderVerified{} }, nil, nil},
		{"not verified", func() BidHandler { return &BidderVerified{} }, func(b *BidAttempt) { b.Bidder.Verified = false }, ErrNotVerified},

		// NotBackedOut
		{"never backed out", func() BidHandler { return &NotBackedOut{} }, nil, nil},
		{"backed out once", func() BidHandler { return &NotBackedOut{} }, func(b *BidAttempt) { b.Bidder.BackedOut = true }, ErrBanned},

		// NotSeller
		{"not the seller", func() BidHandler { return &NotSeller{} }, nil, nil},
		{"the seller", func() BidHandler { return &NotSeller{} }, func(b *BidAttempt) { b.Bidder.ID = "seller" }, ErrOwnAuction},

		// MinimumIncrement
		{"min: high + €100 exactly", func() BidHandler { return &MinimumIncrement{Increments: increments} }, nil, nil},
		{"min: above the minimum", func() BidHandler { return &MinimumIncrement{Increments: increments} }, func(b *BidAttempt) { b.Amount = eur(15_000_00) }, nil},
		{"min: one cent short", func() BidHandler { return &MinimumIncrement{Increments: increments} }, func(b *BidAttempt) { b.Amount = eur(12_099_99) }, ErrBelowMinimum},
		{"min: equal to the high bid", func() BidHandler { return &MinimumIncrement{Increments: increments} }, func(b *BidAttempt) { b.Amount = eur(12_000_00) }, ErrBelowMinimum},
		{"min: first bid at the start price", func() BidHandler { return &MinimumIncrement{Increments: increments} }, func(b *BidAttempt) {
			b.Auction.HasBids, b.Auction.HighBid, b.Amount = false, money.Money{}, eur(5_000_00)
		}, nil},
		{"min: first bid below the start price", func() BidHandler { return &MinimumIncrement{Increments: increments} }, func(b *BidAttempt) {
			b.Auction.HasBids, b.Auction.HighBid, b.Amount = false, money.Money{}, eur(4_999_00)
		}, ErrBelowMinimum},
		{"min: wrong currency", func() BidHandler { return &MinimumIncrement{Increments: increments} }, func(b *BidAttempt) {
			b.Amount = money.Money{Amount: 20_000_00, Currency: money.USD}
		}, ErrWrongCurrency},

		// BidLimit
		{"limit: experienced buyer, any amount", newBidLimit, func(b *BidAttempt) { b.Amount = eur(90_000_00) }, nil},
		{"limit: new account at the limit", newBidLimit, func(b *BidAttempt) { b.Bidder.CompletedDeals, b.Amount = 0, eur(100_000_00) }, nil},
		{"limit: new account above the limit", newBidLimit, func(b *BidAttempt) { b.Bidder.CompletedDeals, b.Amount = 0, eur(100_000_01) }, ErrOverLimit},
		// 2 000 000 lei ≈ €102 564 at the placeholder rate: over the EUR limit.
		// So large the conversion to EUR overflows: certainly over the limit, not a server error.
		{"limit: too large to convert", newBidLimit, func(b *BidAttempt) {
			b.Bidder.CompletedDeals, b.Amount = 0, money.Money{Amount: math.MaxInt64, Currency: money.USD}
		}, ErrOverLimit},
		{"limit: new account in MDL", newBidLimit, func(b *BidAttempt) {
			b.Bidder.CompletedDeals, b.Amount = 0, money.Money{Amount: 2_000_000_00, Currency: money.MDL}
		}, ErrOverLimit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := validAttempt()
			if tt.change != nil {
				tt.change(&b)
			}
			h, next := tt.handler(), &spy{}
			h.setNext(next)

			err := h.Handle(context.Background(), b)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if wantNext := tt.wantErr == nil; (next.called == 1) != wantNext {
				t.Errorf("next handler called %d times, want passed on = %t", next.called, wantNext)
			}
		})
	}
}

// TestHandlerAtTheEndAccepts: the last handler of a chain has no next and accepts the bid.
func TestHandlerAtTheEndAccepts(t *testing.T) {
	if err := (&NotSeller{}).Handle(context.Background(), validAttempt()); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}

// TestChainOrder runs the whole chain in DefaultChain's order (verified → not the seller →
// auction open → minimum → limit). A valid bid gets to the end; with several problems the
// first handler in the order rejects it and the later ones never run.
func TestChainOrder(t *testing.T) {
	tests := []struct {
		name    string
		change  func(b *BidAttempt)
		wantErr error
	}{
		{"valid bid", nil, nil},
		{"everything wrong: verification comes first", func(b *BidAttempt) {
			b.Auction.State, b.Bidder.Verified, b.Bidder.ID, b.Amount = auction.StateEnded, false, "seller", eur(1)
		}, ErrNotVerified},
		{"ended auction, too low: the auction before the amount", func(b *BidAttempt) {
			b.Auction.State, b.Amount = auction.StateEnded, eur(1)
		}, ErrAuctionNotOpen},
		{"unverified seller, too low: verification first", func(b *BidAttempt) {
			b.Bidder.Verified, b.Bidder.ID, b.Amount = false, "seller", eur(1)
		}, ErrNotVerified},
		{"seller bidding too low: own auction first", func(b *BidAttempt) {
			b.Bidder.ID, b.Amount = "seller", eur(1)
		}, ErrOwnAuction},
		{"new account, too low: minimum before limit", func(b *BidAttempt) {
			b.Bidder.CompletedDeals, b.Auction.HighBid, b.Amount = 0, eur(125_000_00), eur(125_250_00)
		}, ErrBelowMinimum},
		{"new account, valid amount over the limit", func(b *BidAttempt) {
			b.Bidder.CompletedDeals, b.Auction.HighBid, b.Amount = 0, eur(125_000_00), eur(125_500_00)
		}, ErrOverLimit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := validAttempt()
			if tt.change != nil {
				tt.change(&b)
			}
			end := &spy{}
			chain := Chain(&BidderVerified{}, &NotSeller{}, &AuctionOpen{},
				&MinimumIncrement{Increments: DefaultIncrementSchedule()}, newBidLimit(), end)

			err := chain.Handle(context.Background(), b)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if reached := end.called == 1; reached != (tt.wantErr == nil) {
				t.Errorf("end of the chain reached = %t, want %t", reached, tt.wantErr == nil)
			}
		})
	}
}

// TestDefaultChain: the chain the service will use accepts a valid bid and tells a too-low
// bidder the minimum.
func TestDefaultChain(t *testing.T) {
	chain := DefaultChain(DefaultIncrementSchedule(), money.PlaceholderRates())
	if err := chain.Handle(context.Background(), validAttempt()); err != nil {
		t.Fatalf("valid bid: %v", err)
	}
	b := validAttempt()
	b.Amount = eur(12_050_00)
	err := chain.Handle(context.Background(), b)
	if !errors.Is(err, ErrBelowMinimum) || !strings.Contains(err.Error(), "12100.00 EUR") {
		t.Errorf("err = %v, want ErrBelowMinimum naming the minimum 12100.00 EUR", err)
	}
}

// TestChainCanBeReordered: the order is decided where the chain is built, not in the handlers.
func TestChainCanBeReordered(t *testing.T) {
	b := validAttempt()
	b.Bidder.Verified, b.Bidder.ID = false, "seller"
	chain := Chain(&NotSeller{}, &BidderVerified{})
	if err := chain.Handle(context.Background(), b); !errors.Is(err, ErrOwnAuction) {
		t.Errorf("err = %v, want ErrOwnAuction (NotSeller is first here)", err)
	}
}

func TestChainNeedsHandlers(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Chain() didn't panic")
		}
	}()
	Chain()
}
