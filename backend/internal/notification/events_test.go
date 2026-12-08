package notification

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

var (
	at   = time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	ref  = auction.Ref{AuctionID: "auction-1", ListingID: "listing-1", SellerID: "seller"}
	euro = money.Money{Amount: 1_250_000, Currency: money.EUR}
)

// base is the notification every case below starts from, before the recipient is set.
func base(kind Kind) Notification {
	return Notification{Kind: kind, AuctionID: "auction-1", ListingID: "listing-1", Amount: euro, CreatedAt: at}
}

func TestEventMappings(t *testing.T) {
	tests := []struct {
		name string
		got  []Notification
		want []Notification
	}{
		{
			name: "outbid: the previous high bidder",
			got: fromBidPlaced(bidding.BidPlaced{AuctionID: "auction-1", ListingID: "listing-1", BidderID: "ana",
				Amount: euro, PlacedAt: at, OutbidBidderID: "ion"}),
			want: []Notification{as(base(KindOutbid), "ion", RoleBidder)},
		},
		{
			name: "first bid: nobody is outbid",
			got:  fromBidPlaced(bidding.BidPlaced{AuctionID: "auction-1", BidderID: "ana", Amount: euro}),
			want: nil,
		},
		{
			name: "raising your own bid: no notification",
			got:  fromBidPlaced(bidding.BidPlaced{AuctionID: "auction-1", BidderID: "ana", OutbidBidderID: "ana", Amount: euro}),
			want: nil,
		},
		{
			name: "won: buyer and seller",
			got:  fromAuctionWon(auction.AuctionWon{Ref: ref, BuyerID: "ana", Amount: euro, At: at}),
			want: []Notification{as(base(KindAuctionWon), "ana", RoleBuyer), as(base(KindAuctionWon), "seller", RoleSeller)},
		},
		{
			name: "sold: buyer and seller",
			got:  fromAuctionSold(auction.AuctionSold{Ref: ref, BuyerID: "ana", Amount: euro, SoldAt: at}),
			want: []Notification{as(base(KindAuctionSold), "ana", RoleBuyer), as(base(KindAuctionSold), "seller", RoleSeller)},
		},
		{
			name: "reserve not met: seller and high bidder",
			got:  fromReserveNotMet(auction.ReserveNotMet{Ref: ref, HighBidderID: "ana", HighBid: euro, At: at}),
			want: []Notification{as(base(KindReserveNotMet), "seller", RoleSeller), as(base(KindReserveNotMet), "ana", RoleBidder)},
		},
		{
			name: "second chance: the next bidder",
			got:  fromSecondChanceOffered(auction.SecondChanceOffered{Ref: ref, BidderID: "ion", Amount: euro, At: at}),
			want: []Notification{as(base(KindSecondChanceOffer), "ion", RoleBidder)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !reflect.DeepEqual(tt.got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", tt.got, tt.want)
			}
		})
	}
}

// memRepo records created notifications; Create fails for listings in failFor.
type memRepo struct {
	Repository // other methods unused here: calling one panics

	mu      sync.Mutex
	created []Notification
	failFor string
	done    chan struct{} // receives once per Create call
}

func (r *memRepo) Create(_ context.Context, n Notification) (Notification, error) {
	defer func() { r.done <- struct{}{} }()
	if n.UserID == r.failFor {
		return Notification{}, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.created = append(r.created, n)
	return n, nil
}

// TestSubscribe publishes events on a real bus and checks the notifications stored.
func TestSubscribe(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := eventbus.New(discard, 0)
	repo := &memRepo{done: make(chan struct{}, 8)}
	if err := NewService(repo, discard).Subscribe(bus); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	bus.Publish(ctx, bidding.BidPlaced{AuctionID: "auction-1", ListingID: "listing-1", BidderID: "ana",
		Amount: euro, PlacedAt: at, OutbidBidderID: "ion"})
	bus.Publish(ctx, auction.AuctionWon{Ref: ref, BuyerID: "ana", Amount: euro, At: at})
	for range 3 { // one outbid, two won
		select {
		case <-repo.done:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for the notifications")
		}
	}
	if err := bus.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	got := map[string]Kind{}
	for _, n := range repo.created {
		if n.ID == "" {
			t.Errorf("notification %+v has no ID", n)
		}
		got[n.UserID+"/"+string(n.Role)] = n.Kind
	}
	want := map[string]Kind{"ion/bidder": KindOutbid, "ana/buyer": KindAuctionWon, "seller/seller": KindAuctionWon}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("stored %v, want %v", got, want)
	}
}

// One recipient failing doesn't stop the other; the error names the failed one.
func TestNotifyContinuesAfterAFailure(t *testing.T) {
	repo := &memRepo{failFor: "ana", done: make(chan struct{}, 8)}
	s := NewService(repo, nil)
	err := s.notify(context.Background(), fromAuctionWon(auction.AuctionWon{Ref: ref, BuyerID: "ana", Amount: euro, At: at}))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("notify error = %v, want ErrNotFound for the buyer", err)
	}
	if len(repo.created) != 1 || repo.created[0].UserID != "seller" {
		t.Errorf("created %+v, want the seller's notification", repo.created)
	}
}
