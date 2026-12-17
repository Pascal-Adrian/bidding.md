package checkout

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
)

// fakeWon is the auction module's side: the won auctions, and whether the deals are still open
// when they are announced again.
type fakeWon struct {
	won       []auction.AuctionWon
	closed    bool
	err       error
	announced []string // "auction buyer"
	ended     []auction.EndedDeal
}

func (f *fakeWon) Won(context.Context) ([]auction.AuctionWon, error) { return f.won, f.err }
func (f *fakeWon) EndedDeals(context.Context, []string) ([]auction.EndedDeal, error) {
	return f.ended, f.err
}
func (f *fakeWon) AnnounceWon(_ context.Context, auctionID, buyerID string) (bool, error) {
	if f.closed {
		return false, nil
	}
	f.announced = append(f.announced, auctionID+" "+buyerID)
	return true, nil
}

// TestRecoveryJob: a won auction without an order for its buyer gets one, and is announced
// again exactly once; one that has its order is left alone.
func TestRecoveryJob(t *testing.T) {
	ctx := context.Background()
	open := func(h *harness) []Order {
		var out []Order
		for _, id := range h.repo.seq {
			if o := h.repo.orders[id]; o.Status != StatusCancelled {
				out = append(out, *o)
			}
		}
		return out
	}

	t.Run("lost AuctionWon", func(t *testing.T) {
		h := newHarness(t)
		w := &fakeWon{won: []auction.AuctionWon{won()}}
		job := NewRecoveryJob(h.f, w, time.Minute)
		for range 2 {
			if err := job.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
		}
		got := open(h)
		if len(got) != 1 || got[0].BuyerID != buyerID || !got[0].DeadlineAt.Equal(won().At.Add(DealDeadline)) {
			t.Errorf("orders = %+v, want one for the buyer", got)
		}
		if len(w.announced) != 1 || w.announced[0] != auctionID+" "+buyerID {
			t.Errorf("announced %v, want once", w.announced)
		}
	})
	t.Run("order exists", func(t *testing.T) {
		h := newHarness(t)
		h.start(t)
		w := &fakeWon{won: []auction.AuctionWon{won()}}
		if err := NewRecoveryJob(h.f, w, time.Minute).Sweep(ctx); err != nil || len(open(h)) != 1 || len(w.announced) != 0 {
			t.Errorf("err %v, orders %+v, announced %v; want nothing done", err, open(h), w.announced)
		}
	})
	t.Run("previous buyer's back-out lost too", func(t *testing.T) {
		h := newHarness(t)
		h.start(t)
		second := won()
		second.BuyerID = "buyer-2"
		w := &fakeWon{won: []auction.AuctionWon{second}}
		if err := NewRecoveryJob(h.f, w, time.Minute).Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if got := open(h); len(got) != 1 || got[0].BuyerID != "buyer-2" {
			t.Errorf("open orders = %+v, want only buyer-2's", got)
		}
	})
	t.Run("deal closed meanwhile", func(t *testing.T) {
		h := newHarness(t)
		w := &fakeWon{won: []auction.AuctionWon{won()}, closed: true}
		if err := NewRecoveryJob(h.f, w, time.Minute).Sweep(ctx); err != nil || len(open(h)) != 0 {
			t.Errorf("err %v, open orders %+v; want none left", err, open(h))
		}
	})
	t.Run("one bad auction doesn't stop the others", func(t *testing.T) {
		h := newHarness(t)
		bad := won()
		bad.AuctionID, bad.SellerID = "auction-0", ""
		w := &fakeWon{won: []auction.AuctionWon{bad, won()}}
		if err := NewRecoveryJob(h.f, w, time.Minute).Sweep(ctx); err != nil || len(open(h)) != 1 {
			t.Errorf("err %v, orders %+v; want the good one", err, open(h))
		}
	})
	t.Run("database down", func(t *testing.T) {
		down := errors.New("down")
		if err := NewRecoveryJob(newHarness(t).f, &fakeWon{err: down}, time.Minute).Sweep(ctx); !errors.Is(err, down) {
			t.Errorf("err = %v, want it reported", err)
		}
	})
}

// TestRecoveryJobOpenOrders: an open order whose AuctionUnsold or BuyerBackedOut was lost is
// cancelled, with the fee refunded or kept; one that both confirmed, but whose closing failed,
// is completed; a deal in progress is left alone.
func TestRecoveryJobOpenOrders(t *testing.T) {
	ctx := context.Background()
	confirmBoth := func(t *testing.T, h *harness, o Order) {
		t.Helper()
		for _, user := range []string{buyerID, sellerID} {
			for n := 1; n <= ChecklistSteps; n++ {
				if _, err := h.f.SetStep(ctx, o.ID, user, n, true); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := h.f.Confirm(ctx, o.ID, buyerID); err != nil {
			t.Fatal(err)
		}
		h.sales.err = errors.New("database down")
		if _, err := h.f.Confirm(ctx, o.ID, sellerID); err == nil {
			t.Fatal("Confirm succeeded although the auction couldn't be closed")
		}
		h.sales.err = nil
	}
	tests := []struct {
		name       string
		ended      []auction.EndedDeal
		confirmed  bool
		wantStatus Status
		wantFee    FeeStatus
		wantSold   int
	}{
		{"in progress", nil, false, StatusInProgress, FeePaid, 0},
		{"closed by a moderator", []auction.EndedDeal{{AuctionID: auctionID}}, false, StatusCancelled, FeeRefunded, 0},
		{"buyer backed out", []auction.EndedDeal{{AuctionID: auctionID, BackedOut: []string{buyerID}}}, false, StatusCancelled, FeePaid, 0},
		{"another buyer had backed out", []auction.EndedDeal{{AuctionID: auctionID, BackedOut: []string{"buyer-0"}}}, false, StatusCancelled, FeeRefunded, 0},
		{"both confirmed, closing failed", nil, true, StatusCompleted, FeePaid, 1},
		{"both confirmed, but closed by a moderator", []auction.EndedDeal{{AuctionID: auctionID}}, true, StatusCancelled, FeeRefunded, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			o := h.start(t)
			h.pay(t, o.ID, payment.MAIB, true)
			if tt.confirmed {
				confirmBoth(t, h, o)
			}
			w := &fakeWon{ended: tt.ended}
			if len(tt.ended) == 0 {
				w.won = []auction.AuctionWon{won()}
			}
			job := NewRecoveryJob(h.f, w, time.Minute)
			for range 2 { // the second sweep finds nothing to do
				if err := job.Sweep(ctx); err != nil {
					t.Fatal(err)
				}
			}
			got := h.repo.orders[o.ID]
			if got.Status != tt.wantStatus || got.Fee.Status != tt.wantFee || len(h.sales.sold) != tt.wantSold {
				t.Errorf("order %s, fee %s, sold %v; want %s, %s, %d", got.Status, got.Fee.Status, h.sales.sold,
					tt.wantStatus, tt.wantFee, tt.wantSold)
			}
		})
	}
}

// TestOverdueDeals: only open orders flagged longer ago than the grace are reported.
func TestOverdueDeals(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	o := h.start(t)
	count := func() int {
		t.Helper()
		deals, err := h.f.OverdueDeals(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(deals)
	}
	if n := count(); n != 0 {
		t.Errorf("%d overdue before the deadline, want none", n)
	}
	h.repo.orders[o.ID].OverdueAt = h.now
	if n := count(); n != 0 {
		t.Errorf("%d overdue right after the flag, want none (the event may still arrive)", n)
	}
	h.now = h.now.Add(auction.RecoveryGrace)
	if deals, _ := h.f.OverdueDeals(ctx); len(deals) != 1 || deals[0].BuyerID != buyerID || deals[0].OrderID != o.ID {
		t.Errorf("OverdueDeals = %+v, want the order", deals)
	}
}
