package checkout

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
)

// fakeWon is the auction module's side: the won auctions, and whether the deals are still open
// when they are announced again.
type fakeWon struct {
	won       []auction.AuctionWon
	closed    bool
	err       error
	announced []string // "auction buyer"
}

func (f *fakeWon) Won(context.Context) ([]auction.AuctionWon, error) { return f.won, f.err }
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
