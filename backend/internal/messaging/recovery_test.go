package messaging

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/checkout"
)

// lostEvents stands in for auction and checkout: what they report as open and overdue.
type lostEvents struct {
	open    []auction.OpenDeal
	overdue []checkout.DealOverdue
	err     error
}

func (l lostEvents) OpenDeals(context.Context) ([]auction.OpenDeal, error) { return l.open, l.err }
func (l lostEvents) OverdueDeals(context.Context) ([]checkout.DealOverdue, error) {
	return l.overdue, nil
}

// TestRecoveryJob: an open deal without a thread gets one, an overdue deal's thread is flagged,
// and a thread that exists (open, closed or flagged) isn't touched.
func TestRecoveryJob(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	open := []auction.OpenDeal{{Ref: auction.Ref{AuctionID: "a1", ListingID: "l1", SellerID: "seller"}, BuyerID: "buyer"}}
	overdue := []checkout.DealOverdue{{AuctionID: "a1", BuyerID: "buyer", At: at}}
	existing := Thread{ID: "t1", AuctionID: "a1", BuyerID: "buyer", SellerID: "seller", OpenedAt: at}
	previous := Thread{ID: "t0", AuctionID: "a1", BuyerID: "backed-out", SellerID: "seller", OpenedAt: at, ClosedAt: at}
	flagged := existing
	flagged.OverdueAt = at.Add(-time.Hour)

	tests := []struct {
		name        string
		threads     []Thread
		lost        lostEvents
		wantThreads int
		wantOverdue time.Time // of the buyer's thread
	}{
		{"nothing open", nil, lostEvents{}, 0, time.Time{}},
		{"lost AuctionWon", nil, lostEvents{open: open}, 1, time.Time{}},
		{"lost AuctionWon of a second-chance buyer", []Thread{previous}, lostEvents{open: open}, 2, time.Time{}},
		{"thread exists", []Thread{existing}, lostEvents{open: open}, 1, time.Time{}},
		{"lost DealOverdue", []Thread{existing}, lostEvents{open: open, overdue: overdue}, 1, at},
		{"both lost", nil, lostEvents{open: open, overdue: overdue}, 1, at},
		{"flagged already", []Thread{flagged}, lostEvents{open: open, overdue: overdue}, 1, flagged.OverdueAt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			for _, th := range tt.threads {
				repo.threads = append(repo.threads, &th)
			}
			svc := NewService(repo, &fakeDeals{}, &fakeAccounts{}, &recordingBus{}, discardLogger())
			job := NewRecoveryJob(svc, tt.lost, tt.lost, time.Minute)
			for range 2 {
				if err := job.Sweep(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if len(repo.threads) != tt.wantThreads {
				t.Fatalf("%d threads, want %d", len(repo.threads), tt.wantThreads)
			}
			for _, th := range repo.threads {
				if th.BuyerID == "buyer" && (!th.OverdueAt.Equal(tt.wantOverdue) || th.Closed()) {
					t.Errorf("thread = %+v, want open and overdue at %v", th, tt.wantOverdue)
				}
			}
		})
	}

	down := errors.New("down")
	svc := NewService(newFakeRepo(), &fakeDeals{}, &fakeAccounts{}, &recordingBus{}, discardLogger())
	if err := NewRecoveryJob(svc, lostEvents{err: down}, lostEvents{}, time.Minute).Sweep(ctx); !errors.Is(err, down) {
		t.Errorf("err = %v, want it reported", err)
	}
}
