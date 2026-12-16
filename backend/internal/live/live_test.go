package live

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

const auctionID = "0193a3c4-5b6d-7e8f-9a0b-1c2d3e4f5a6b"

type broadcast struct {
	topic string
	msg   any
}

// recorder is a Broadcaster that hands every broadcast to the test.
type recorder chan broadcast

func (r recorder) Broadcast(topic string, msg any) error {
	r <- broadcast{topic, msg}
	return nil
}

func TestSubscribe_BroadcastsAuctionEvents(t *testing.T) {
	placed := time.Date(2026, 12, 8, 18, 58, 30, 0, time.UTC)
	ends := placed.Add(2 * time.Minute)
	eur := func(amount int64) money.Money { return money.Money{Amount: amount, Currency: money.EUR} }
	highBid := int64(1_250_000)

	tests := []struct {
		name  string
		event eventbus.Event
		want  any
	}{
		{
			name: "bid placed",
			event: bidding.BidPlaced{AuctionID: auctionID, ListingID: "l1", BidID: "b1", BidderID: "secret-user",
				Amount: eur(1_250_000), PlacedAt: placed, EndsAt: ends, OutbidBidderID: "other-user"},
			want: BidPlacedMessage{Type: TypeBidPlaced, AuctionID: auctionID, BidID: "b1",
				Amount: 1_250_000, Currency: "EUR", PlacedAt: placed, EndsAt: ends},
		},
		{
			name:  "auction started",
			event: auction.AuctionStarted{Ref: auction.Ref{AuctionID: auctionID, SellerID: "secret-user"}, StartedAt: placed, EndsAt: ends},
			want:  AuctionStartedMessage{Type: TypeAuctionStarted, AuctionID: auctionID, EndsAt: ends},
		},
		{
			name: "bid retracted",
			event: bidding.BidRetracted{AuctionID: auctionID, ListingID: "l1", BidID: "b1", BidderID: "secret-user",
				Amount: eur(1_250_000), RetractedAt: placed, HighBidderID: "secret-user", HighBid: eur(1_200_000)},
			want: BidRetractedMessage{Type: TypeBidRetracted, AuctionID: auctionID, BidID: "b1", RetractedAt: placed},
		},
		{
			name:  "auction extended",
			event: auction.AuctionExtended{Ref: auction.Ref{AuctionID: auctionID}, BidAt: placed, NewEndsAt: ends},
			want:  AuctionExtendedMessage{Type: TypeAuctionExtended, AuctionID: auctionID, EndsAt: ends},
		},
		{
			name: "auction ended with a high bid",
			event: auction.AuctionEnded{Ref: auction.Ref{AuctionID: auctionID}, EndedAt: ends,
				HighBidderID: "secret-user", HighBid: eur(highBid), ReserveMet: true},
			want: AuctionEndedMessage{Type: TypeAuctionEnded, AuctionID: auctionID, EndedAt: ends,
				HighBid: &highBid, Currency: "EUR", ReserveMet: true},
		},
		{
			name:  "auction ended without bids",
			event: auction.AuctionEnded{Ref: auction.Ref{AuctionID: auctionID}, EndedAt: ends},
			want:  AuctionEndedMessage{Type: TypeAuctionEnded, AuctionID: auctionID, EndedAt: ends},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bus := eventbus.New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
			t.Cleanup(func() { bus.Shutdown(context.Background()) })
			rec := make(recorder, 1)
			if err := Subscribe(bus, rec); err != nil {
				t.Fatal(err)
			}

			if err := bus.Publish(context.Background(), tt.event); err != nil {
				t.Fatal(err)
			}
			var got broadcast
			select {
			case got = <-rec:
			case <-time.After(2 * time.Second):
				t.Fatal("no broadcast")
			}

			if want := "auction:" + auctionID; got.topic != want {
				t.Errorf("topic = %q, want %q", got.topic, want)
			}
			// Compare the JSON the browser receives.
			gotJSON, _ := json.Marshal(got.msg)
			wantJSON, _ := json.Marshal(tt.want)
			if string(gotJSON) != string(wantJSON) {
				t.Errorf("message =\n  %s\nwant\n  %s", gotJSON, wantJSON)
			}
			if strings.Contains(string(gotJSON), "secret-user") {
				t.Errorf("message leaks a bidder ID: %s", gotJSON)
			}
		})
	}
}

func TestAllowTopic(t *testing.T) {
	tests := []struct {
		topic string
		want  bool
	}{
		{"auction:" + auctionID, true},
		{"auction:" + strings.ToUpper(auctionID), false}, // broadcasts use the lower-case ID
		{"auction:{" + auctionID + "}", false},
		{"auction:urn:uuid:" + auctionID, false},
		{"auction:not-a-uuid", false},
		{"auction:", false},
		{auctionID, false},
		{"user:" + auctionID, false},
		{"", false},
	}
	for _, tt := range tests {
		if got := AllowTopic(context.Background(), tt.topic); got != tt.want {
			t.Errorf("AllowTopic(%q) = %v, want %v", tt.topic, got, tt.want)
		}
	}
}

// Bids, extensions and ends reach the browser in the order they were published.
func TestSubscribe_KeepsPublishOrder(t *testing.T) {
	bus := eventbus.New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	t.Cleanup(func() { bus.Shutdown(context.Background()) })
	rec := make(recorder, 100)
	if err := Subscribe(bus, rec); err != nil {
		t.Fatal(err)
	}

	ref := auction.Ref{AuctionID: auctionID}
	var want []string
	for range 30 {
		for _, e := range []eventbus.Event{
			bidding.BidPlaced{AuctionID: auctionID},
			auction.AuctionExtended{Ref: ref},
			auction.AuctionEnded{Ref: ref},
		} {
			if err := bus.Publish(context.Background(), e); err != nil {
				t.Fatal(err)
			}
		}
		want = append(want, TypeBidPlaced, TypeAuctionExtended, TypeAuctionEnded)
	}
	for i, w := range want {
		var got broadcast
		select {
		case got = <-rec:
		case <-time.After(2 * time.Second):
			t.Fatalf("message %d: no broadcast", i)
		}
		gotJSON, _ := json.Marshal(got.msg)
		var m struct{ Type string }
		json.Unmarshal(gotJSON, &m)
		if m.Type != w {
			t.Fatalf("message %d is %q, want %q", i, m.Type, w)
		}
	}
}
