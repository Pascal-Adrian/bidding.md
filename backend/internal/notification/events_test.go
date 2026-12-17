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

// unsoldBase is base for the kinds without an amount.
func unsoldBase(kind Kind) Notification {
	n := base(kind)
	n.Amount = money.Money{}
	return n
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
		{
			name: "second chance below the reserve: the seller must accept too",
			got: fromSecondChanceOffered(auction.SecondChanceOffered{Ref: ref, BidderID: "ion", Amount: euro,
				SellerMustAccept: true, At: at}),
			want: []Notification{as(base(KindSecondChanceOffer), "ion", RoleBidder), as(base(KindSecondChanceOffer), "seller", RoleSeller)},
		},
		{
			name: "second chance accepted by the bidder: the seller's turn",
			got:  fromSecondChanceAccepted(auction.SecondChanceAccepted{Ref: ref, BidderID: "ion", ByID: "ion", Amount: euro, At: at}),
			want: []Notification{as(base(KindSecondChanceAccepted), "seller", RoleSeller)},
		},
		{
			name: "second chance accepted by the seller: the bidder's turn",
			got:  fromSecondChanceAccepted(auction.SecondChanceAccepted{Ref: ref, BidderID: "ion", ByID: "seller", Amount: euro, At: at}),
			want: []Notification{as(base(KindSecondChanceAccepted), "ion", RoleBidder)},
		},
		{
			name: "offer by the high bidder: the seller",
			got:  fromNegotiationOfferMade(auction.NegotiationOfferMade{Ref: ref, HighBidderID: "ana", ByID: "ana", Amount: euro, At: at}),
			want: []Notification{as(base(KindNegotiationOffer), "seller", RoleSeller)},
		},
		{
			name: "counter-offer by the seller: the high bidder",
			got:  fromNegotiationOfferMade(auction.NegotiationOfferMade{Ref: ref, HighBidderID: "ana", ByID: "seller", Amount: euro, At: at}),
			want: []Notification{as(base(KindNegotiationOffer), "ana", RoleBidder)},
		},
		{
			name: "no bids: the seller",
			got:  fromAuctionUnsold(auction.AuctionUnsold{Ref: ref, Reason: auction.UnsoldNoBids, At: at}),
			want: []Notification{as(unsoldBase(KindAuctionUnsold), "seller", RoleSeller)},
		},
		{
			name: "declined by the bidder: only the seller",
			got:  fromAuctionUnsold(auction.AuctionUnsold{Ref: ref, Reason: auction.UnsoldDeclined, BuyerID: "ana", ByID: "ana", At: at}),
			want: []Notification{as(unsoldBase(KindDealDeclined), "seller", RoleSeller)},
		},
		{
			name: "declined by the seller: only the bidder",
			got:  fromAuctionUnsold(auction.AuctionUnsold{Ref: ref, Reason: auction.UnsoldDeclined, BuyerID: "ana", ByID: "seller", At: at}),
			want: []Notification{as(unsoldBase(KindDealDeclined), "ana", RoleBidder)},
		},
		{
			name: "expired: both",
			got:  fromAuctionUnsold(auction.AuctionUnsold{Ref: ref, Reason: auction.UnsoldExpired, BuyerID: "ana", At: at}),
			want: []Notification{as(unsoldBase(KindDealExpired), "seller", RoleSeller), as(unsoldBase(KindDealExpired), "ana", RoleBidder)},
		},
		{
			name: "a won deal closed: both, the buyer as the buyer",
			got:  fromAuctionUnsold(auction.AuctionUnsold{Ref: ref, Reason: auction.UnsoldClosed, BuyerID: "ana", Won: true, At: at}),
			want: []Notification{as(unsoldBase(KindDealClosed), "seller", RoleSeller), as(unsoldBase(KindDealClosed), "ana", RoleBuyer)},
		},
		{
			name: "closed after the buyer backed out: the seller",
			got:  fromAuctionUnsold(auction.AuctionUnsold{Ref: ref, Reason: auction.UnsoldClosed, At: at}),
			want: []Notification{as(unsoldBase(KindDealClosed), "seller", RoleSeller)},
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
	s := NewService(repo, discard)
	if err := s.Subscribe(bus); err != nil {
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
	if err := s.Wait(ctx); err != nil {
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

// flakyRepo fails Create with a temporary error for the first `failures` calls, or always
// with err when it is set.
type flakyRepo struct {
	Repository
	failures int
	err      error
	calls    int
	ids      []string
}

func (r *flakyRepo) Create(_ context.Context, n Notification) (Notification, error) {
	r.calls++
	r.ids = append(r.ids, n.ID)
	if r.err != nil {
		return Notification{}, r.err
	}
	if r.calls <= r.failures {
		return Notification{}, errors.New("connection refused")
	}
	return n, nil
}

func TestCreateRetries(t *testing.T) {
	old := createBackoff
	createBackoff = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { createBackoff = old })
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	n := as(base(KindOutbid), "ana", RoleBidder)
	n.ID = "id-1"

	tests := []struct {
		name      string
		repo      *flakyRepo
		wantErr   bool
		wantCalls int
	}{
		{"succeeds first time", &flakyRepo{}, false, 1},
		{"recovers from a short outage", &flakyRepo{failures: 2}, false, 3},
		{"gives up after the last retry", &flakyRepo{failures: 10}, true, 4},
		{"doesn't retry a missing listing", &flakyRepo{err: ErrNotFound}, true, 1},
		{"an earlier attempt was stored", &flakyRepo{err: ErrAlreadyStored}, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := NewService(tt.repo, discard).create(context.Background(), n)
			if (err != nil) != tt.wantErr {
				t.Errorf("create error = %v, want error: %v", err, tt.wantErr)
			}
			if tt.repo.calls != tt.wantCalls {
				t.Errorf("Create called %d times, want %d", tt.repo.calls, tt.wantCalls)
			}
			for _, id := range tt.repo.ids {
				if id != n.ID {
					t.Errorf("retry used ID %q, want the same ID %q every time", id, n.ID)
				}
			}
		})
	}
}

// A cancelled context stops the retries at once.
func TestCreateStopsRetryingWhenContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo := &flakyRepo{failures: 10}
	err := NewService(repo, slog.New(slog.NewTextHandler(io.Discard, nil))).create(ctx, Notification{ID: "id-1"})
	if !errors.Is(err, context.Canceled) || repo.calls != 1 {
		t.Errorf("create = %v after %d calls, want context.Canceled after 1", err, repo.calls)
	}
}

// blockingRepo blocks Create for the users in block until ctx ends (a hung database) and
// stores the others.
type blockingRepo struct {
	Repository
	block   map[string]bool
	mu      sync.Mutex
	created []string
}

func (r *blockingRepo) Create(ctx context.Context, n Notification) (Notification, error) {
	if r.block[n.UserID] {
		<-ctx.Done()
		return Notification{}, ctx.Err()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.created = append(r.created, n.UserID)
	return n, nil
}

// The first recipient hanging until its timeout doesn't use up the second recipient's time.
func TestNotifyTimeoutPerRecipient(t *testing.T) {
	old := createTimeout
	createTimeout = 50 * time.Millisecond
	t.Cleanup(func() { createTimeout = old })
	repo := &blockingRepo{block: map[string]bool{"ana": true}}
	s := NewService(repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Millisecond) // < 2 × createTimeout
	defer cancel()

	err := s.notify(ctx, fromAuctionWon(auction.AuctionWon{Ref: ref, BuyerID: "ana", Amount: euro, At: at}))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("notify error = %v, want the buyer's deadline", err)
	}
	if !reflect.DeepEqual(repo.created, []string{"seller"}) {
		t.Errorf("stored %v, want the seller's notification", repo.created)
	}
}

// A hung database doesn't hold up the bus: the handler returns at once and the notifications
// are stored in the background, which Wait waits for.
func TestHandlerDoesNotWaitForTheDatabase(t *testing.T) {
	old := createTimeout
	createTimeout = 100 * time.Millisecond
	t.Cleanup(func() { createTimeout = old })
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := eventbus.New(discard, 1) // a one-slot queue: a handler that waited would fill it
	repo := &blockingRepo{block: map[string]bool{"ion": true}}
	s := NewService(repo, discard)
	if err := s.Subscribe(bus); err != nil {
		t.Fatal(err)
	}

	for i := range 10 {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		err := bus.Publish(ctx, bidding.BidPlaced{AuctionID: "auction-1", ListingID: "listing-1",
			BidderID: "ana", Amount: euro, PlacedAt: at, OutbidBidderID: "ion"})
		cancel()
		if err != nil {
			t.Fatalf("Publish %d waited for the database: %v", i+1, err)
		}
	}
	ctx := context.Background()
	if err := bus.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

// Every switch on: these fakes test storing, not the switches (TestPrefsWants does).
func (*memRepo) Prefs(context.Context, string) (Prefs, error)      { return allOn, nil }
func (*flakyRepo) Prefs(context.Context, string) (Prefs, error)    { return allOn, nil }
func (*blockingRepo) Prefs(context.Context, string) (Prefs, error) { return allOn, nil }

var allOn = Prefs{Outbid: true, Results: true}

func TestPrefsWants(t *testing.T) {
	tests := []struct {
		name  string
		prefs Prefs
		kind  Kind
		role  Role
		want  bool
	}{
		{"outbid on", allOn, KindOutbid, RoleBidder, true},
		{"outbid off", Prefs{Results: true}, KindOutbid, RoleBidder, false},
		{"seller results off: sold", Prefs{Outbid: true}, KindAuctionSold, RoleSeller, false},
		{"seller results off: reserve not met", Prefs{Outbid: true}, KindReserveNotMet, RoleSeller, false},
		{"seller results on", allOn, KindAuctionWon, RoleSeller, true},
		{"buyer won can't be switched off", Prefs{}, KindAuctionWon, RoleBuyer, true},
		{"second chance can't be switched off", Prefs{}, KindSecondChanceOffer, RoleBidder, true},
		{"bidder below reserve can't be switched off", Prefs{}, KindReserveNotMet, RoleBidder, true},
		{"seller results off: unsold", Prefs{Outbid: true}, KindAuctionUnsold, RoleSeller, false},
		{"seller results off: deal closed", Prefs{Outbid: true}, KindDealClosed, RoleSeller, false},
		{"buyer is told the deal closed", Prefs{}, KindDealClosed, RoleBuyer, true},
		{"an offer to the seller can't be switched off", Prefs{}, KindNegotiationOffer, RoleSeller, true},
		{"deleted account gets nothing", Prefs{Outbid: true, Results: true, Deleted: true}, KindAuctionWon, RoleBuyer, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.prefs.Wants(Notification{Kind: tt.kind, Role: tt.role}); got != tt.want {
				t.Errorf("Wants = %v, want %v", got, tt.want)
			}
		})
	}
}
