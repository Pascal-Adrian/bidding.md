package bidding

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

func bid(id, bidder string, amount int64, placed time.Time) Bid {
	return Bid{ID: id, BidderID: bidder, Amount: eur(amount), PlacedAt: placed}
}

func retracted(b Bid, at time.Time) Bid { b.RetractedAt = at; return b }

func TestBookHigh(t *testing.T) {
	t0 := testNow
	tests := []struct {
		name   string
		bids   []Bid
		wantID string // "" = no standing bid
	}{
		{"no bids", nil, ""},
		{"one bid", []Bid{bid("a", "ana", 5_000_00, t0)}, "a"},
		{"the highest wins", []Bid{bid("a", "ana", 5_000_00, t0), bid("b", "bob", 5_100_00, t0.Add(time.Minute))}, "b"},
		{"retracted bids don't count", []Bid{bid("a", "ana", 5_000_00, t0), retracted(bid("b", "bob", 5_100_00, t0), t0)}, "a"},
		{"all retracted", []Bid{retracted(bid("a", "ana", 5_000_00, t0), t0)}, ""},
		{"equal amounts: the earlier one", []Bid{bid("a", "ana", 5_000_00, t0), bid("b", "bob", 5_000_00, t0.Add(time.Second))}, "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			high, ok := (&Book{Bids: tt.bids}).High()
			if ok != (tt.wantID != "") || high.ID != tt.wantID {
				t.Errorf("High = %q, %t; want %q", high.ID, ok, tt.wantID)
			}
		})
	}
}

// execution is a locked active car auction (start €5 000, ends in 3 h) with the given bids.
func execution(bids ...Bid) *Execution {
	return &Execution{
		Auction: auction.Locked{
			Details: auction.Details{ID: "auction", ListingID: "listing", SellerID: "seller",
				Currency: money.EUR, EndsAt: testNow.Add(3 * time.Hour)},
			State: auction.StateActive,
			At:    testNow,
		},
		Sheet: Sheet{
			StartPrice:   eur(5_000_00),
			CategoryPath: []string{"vehicles", "cars", "sedan"},
			Book:         &Book{AuctionID: "auction", Currency: money.EUR, Bids: slices.Clone(bids)},
		},
		Account:     func(context.Context, string) (Account, error) { return Account{Active: true}, nil },
		Chain:       DefaultChain(DefaultIncrementSchedule(), money.PlaceholderRates()),
		BuyNowChain: BuyNowChain(money.PlaceholderRates()),
	}
}

func verified(id string) Bidder { return Bidder{ID: id, Verified: true, CompletedDeals: 1} }

// TestPlaceBid: the command runs the validation chain on the book's high bid, adds the bid,
// and reports who was outbid. A rejected bid changes nothing.
func TestPlaceBid(t *testing.T) {
	earlier := testNow.Add(-time.Hour)
	tests := []struct {
		name       string
		bids       []Bid
		cmd        PlaceBid
		wantErr    error
		wantOutbid string
	}{
		{"first bid at the start price", nil, PlaceBid{"auction", verified("ana"), eur(5_000_00)}, nil, ""},
		{"outbids another bidder", []Bid{bid("a", "ana", 5_000_00, earlier)},
			PlaceBid{"auction", verified("bob"), eur(5_100_00)}, nil, "ana"},
		{"raises their own bid: nobody outbid", []Bid{bid("a", "ana", 5_000_00, earlier)},
			PlaceBid{"auction", verified("ana"), eur(5_100_00)}, nil, ""},
		{"after the high bid was retracted, the minimum falls back", []Bid{
			bid("a", "ana", 5_000_00, earlier), retracted(bid("b", "bob", 6_000_00, earlier), earlier)},
			PlaceBid{"auction", verified("cid"), eur(5_100_00)}, nil, "ana"},
		{"all retracted: the start price again", []Bid{retracted(bid("a", "ana", 6_000_00, earlier), earlier)},
			PlaceBid{"auction", verified("bob"), eur(5_000_00)}, nil, ""},
		{"below the minimum", []Bid{bid("a", "ana", 5_000_00, earlier)},
			PlaceBid{"auction", verified("bob"), eur(5_050_00)}, ErrBelowMinimum, ""},
		{"the seller", nil, PlaceBid{"auction", verified("seller"), eur(5_000_00)}, ErrOwnAuction, ""},
		{"not verified", nil, PlaceBid{"auction", Bidder{ID: "ana"}, eur(5_000_00)}, ErrNotVerified, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex := execution(tt.bids...)
			rec, e, err := tt.cmd.Execute(context.Background(), ex)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if len(ex.Book.Bids) != len(tt.bids) || e != nil || rec != (Record{}) {
					t.Errorf("rejected bid changed something: %d bids, event %v, record %+v", len(ex.Book.Bids), e, rec)
				}
				return
			}
			want := Record{Kind: KindPlaceBid, AuctionID: "auction", IssuedBy: tt.cmd.Bidder.ID,
				BidID: rec.BidID, Amount: tt.cmd.Amount, At: testNow}
			if rec != want || rec.BidID == "" {
				t.Errorf("record = %+v, want %+v with a bid ID", rec, want)
			}
			if got := ex.Book.Bids[len(ex.Book.Bids)-1]; got.ID != rec.BidID || got.Amount != tt.cmd.Amount || !got.Standing() {
				t.Errorf("last bid in the book = %+v, want the new bid", got)
			}
			placed, ok := e.(BidPlaced)
			if !ok || placed.BidID != rec.BidID || placed.OutbidBidderID != tt.wantOutbid || placed.ListingID != "listing" {
				t.Errorf("event = %+v, want BidPlaced for the bid, outbid %q", e, tt.wantOutbid)
			}
		})
	}
}

// TestRetractBid: the bidder withdraws their own standing bid while retraction is open; the
// next standing bid becomes the high bid.
func TestRetractBid(t *testing.T) {
	earlier := testNow.Add(-time.Hour)
	bids := []Bid{bid("a", "ana", 5_000_00, earlier), bid("b", "bob", 5_100_00, earlier), retracted(bid("c", "cid", 5_200_00, earlier), earlier)}
	tests := []struct {
		name     string
		cmd      RetractBid
		change   func(ex *Execution)
		wantErr  error
		wantHigh string // the high bidder after it
	}{
		{"the high bid: ana leads again", RetractBid{"auction", "bob", "b"}, nil, nil, "ana"},
		{"a lower bid: bob still leads", RetractBid{"auction", "ana", "a"}, nil, nil, "bob"},
		{"one minute before the cutoff", RetractBid{"auction", "bob", "b"}, func(ex *Execution) {
			ex.Auction.At = ex.Auction.EndsAt.Add(-RetractCutoff - time.Minute)
		}, nil, "ana"},
		{"someone else's bid", RetractBid{"auction", "ana", "b"}, nil, ErrNotYourBid, ""},
		{"no such bid", RetractBid{"auction", "ana", "zzz"}, nil, ErrBidNotFound, ""},
		{"already retracted", RetractBid{"auction", "cid", "c"}, nil, ErrAlreadyRetracted, ""},
		{"at the cutoff", RetractBid{"auction", "bob", "b"}, func(ex *Execution) {
			ex.Auction.At = ex.Auction.EndsAt.Add(-RetractCutoff)
		}, ErrRetractClosed, ""},
		{"the auction ended", RetractBid{"auction", "bob", "b"}, func(ex *Execution) {
			ex.Auction.State = auction.StateEnded
		}, ErrAuctionNotOpen, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex := execution(bids...)
			if tt.change != nil {
				tt.change(ex)
			}
			rec, e, err := tt.cmd.Execute(context.Background(), ex)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if !slices.Equal(ex.Book.Bids, bids) || e != nil {
					t.Errorf("rejected retraction changed something: %+v, event %v", ex.Book.Bids, e)
				}
				return
			}
			if rec.Kind != KindRetractBid || rec.BidID != tt.cmd.BidID || !rec.At.Equal(ex.Auction.At) {
				t.Errorf("record = %+v", rec)
			}
			if b, _ := ex.Book.find(tt.cmd.BidID); b.Standing() {
				t.Errorf("bid %s still stands", tt.cmd.BidID)
			}
			r, ok := e.(BidRetracted)
			if !ok || r.HighBidderID != tt.wantHigh || r.BidderID != tt.cmd.BidderID {
				t.Errorf("event = %+v, want BidRetracted with high bidder %q", e, tt.wantHigh)
			}
		})
	}
}

// TestReplayRebuildsTheBook: executing commands and replaying their records from an empty book
// give the same bids. That is what makes the log replayable.
func TestReplayRebuildsTheBook(t *testing.T) {
	ex := execution()
	var log []Record
	run := func(cmd Command, at time.Time) {
		t.Helper()
		ex.Auction.At = at
		rec, _, err := cmd.Execute(context.Background(), ex)
		if err != nil {
			t.Fatalf("%T: %v", cmd, err)
		}
		log = append(log, rec)
	}
	run(PlaceBid{"auction", verified("ana"), eur(5_000_00)}, testNow)
	run(PlaceBid{"auction", verified("bob"), eur(5_100_00)}, testNow.Add(time.Minute))
	run(PlaceBid{"auction", verified("ana"), eur(5_300_00)}, testNow.Add(2*time.Minute))
	run(RetractBid{"auction", "ana", ex.Book.Bids[2].ID}, testNow.Add(3*time.Minute))
	run(PlaceBid{"auction", verified("cid"), eur(5_200_00)}, testNow.Add(4*time.Minute))

	replayed := &Book{AuctionID: "auction", Currency: money.EUR}
	for _, r := range log {
		if err := r.apply(replayed); err != nil {
			t.Fatalf("apply %+v: %v", r, err)
		}
	}
	if !slices.Equal(replayed.Bids, ex.Book.Bids) {
		t.Errorf("replayed bids\n%+v\nwant\n%+v", replayed.Bids, ex.Book.Bids)
	}
	if high, _ := replayed.High(); high.BidderID != "cid" {
		t.Errorf("replayed high bidder = %s, want cid", high.BidderID)
	}
}

// TestReplayRejectsABrokenLog: a log that couldn't have been produced stops the replay.
func TestReplayRejectsABrokenLog(t *testing.T) {
	place := Record{Kind: KindPlaceBid, BidID: "a", IssuedBy: "ana", Amount: eur(5_000_00), At: testNow}
	retract := Record{Kind: KindRetractBid, BidID: "a", IssuedBy: "ana", At: testNow}
	tests := []struct {
		name string
		log  []Record
	}{
		{"the same bid placed twice", []Record{place, place}},
		{"retracting a bid never placed", []Record{retract}},
		{"retracting twice", []Record{place, retract, retract}},
		{"unknown kind", []Record{{Kind: "bribe"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := &Book{}
			var err error
			for _, r := range tt.log {
				if err = r.apply(b); err != nil {
					break
				}
			}
			if err == nil {
				t.Error("replay accepted a broken log")
			}
		})
	}
}

// TestBuyNow: the command takes the price from the listing's terms, runs the purchase chain (no
// minimum increment) and records the purchase as a bid. A refused purchase changes nothing.
func TestBuyNow(t *testing.T) {
	listing := func(typ catalog.ListingType, buyNow int64) catalog.Listing {
		l, err := catalog.NewListing(typ, catalog.Core{SellerID: "seller", CategoryID: 1, Title: "Car"},
			catalog.Prices{Start: 5_000_00, BuyNow: buyNow})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	buyItNow := listing(catalog.TypeBuyItNow, 9_000_00)
	newcomer := Bidder{ID: "ana", Verified: true}
	tests := []struct {
		name    string
		terms   catalog.SaleTerms
		buyer   Bidder
		state   auction.StateName
		wantErr error
	}{
		{"at the listing's price", buyItNow, newcomer, auction.StateActive, nil},
		{"no buy-now price", listing(catalog.TypeEnglishAuction, 0), newcomer, auction.StateActive, auction.ErrNoBuyNow},
		{"not verified", buyItNow, Bidder{ID: "ana"}, auction.StateActive, ErrNotVerified},
		{"the seller", buyItNow, verified("seller"), auction.StateActive, ErrOwnAuction},
		{"not started", buyItNow, newcomer, auction.StateScheduled, ErrAuctionNotOpen},
		{"new account over the limit", listing(catalog.TypeBuyItNow, 120_000_00), newcomer, auction.StateActive, ErrOverLimit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex := execution()
			ex.Auction.Terms, ex.Auction.State = tt.terms, tt.state
			rec, e, err := BuyNow{Auction: "auction", Buyer: tt.buyer}.Execute(context.Background(), ex)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if e != nil {
				t.Errorf("event = %v, want none (the auction publishes the sale)", e)
			}
			if tt.wantErr != nil {
				if len(ex.Book.Bids) != 0 || rec != (Record{}) {
					t.Errorf("refused purchase changed something: %+v, %+v", ex.Book.Bids, rec)
				}
				return
			}
			high, _ := ex.Book.High()
			if rec.Kind != KindBuyNow || rec.Amount != eur(9_000_00) || high.ID != rec.BidID || high.BidderID != "ana" {
				t.Errorf("record %+v, high bid %+v; want ana's purchase at the buy-now price", rec, high)
			}
		})
	}
}
