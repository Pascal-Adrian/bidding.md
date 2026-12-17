// Package live pushes auction updates to browsers. It subscribes to the bidding and auction
// events on the event bus (Observer) and broadcasts each one, as a small JSON message, to the
// WebSocket topic of its auction ("auction:<id>"), where the ws hub delivers it to every
// browser watching that auction.
//
// Messages carry only public facts: no bidder IDs (the bid history shows bidder numbers;
// the browser refetches it on bid_placed) and never the reserve price.
package live

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// subscriberName names this module's subscriptions in the bus's logs.
const subscriberName = "live"

const auctionTopicPrefix = "auction:"

// AuctionTopic is the WebSocket topic for one auction's live updates.
func AuctionTopic(auctionID string) string { return auctionTopicPrefix + auctionID }

// AllowTopic reports whether a browser may subscribe to topic: "auction:<uuid>", with the ID in
// its canonical lower-case form, the one broadcasts use (an upper-case ID would be accepted
// and then never match). Anyone may watch any auction (bids are public). It doesn't check that
// the auction exists; an unknown ID just never gets a message. The context is unused: auction
// topics are public.
func AllowTopic(_ context.Context, topic string) bool {
	id, ok := strings.CutPrefix(topic, auctionTopicPrefix)
	if !ok {
		return false
	}
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

// Broadcaster sends a message to every browser subscribed to a topic; *ws.Hub implements it.
type Broadcaster interface {
	Broadcast(topic string, msg any) error
}

// Message types, the "type" field of every message.
const (
	TypeAuctionStarted  = "auction_started"
	TypeBidPlaced       = "bid_placed"
	TypeBidRetracted    = "bid_retracted"
	TypeAuctionExtended = "auction_extended"
	TypeAuctionEnded    = "auction_ended"
)

// AuctionStartedMessage: bidding is open until EndsAt.
type AuctionStartedMessage struct {
	Type      string    `json:"type"`
	AuctionID string    `json:"auctionId"`
	EndsAt    time.Time `json:"endsAt"`
}

// BidPlacedMessage: a new high bid. Amounts are minor units of Currency. EndsAt is the end
// after the bid (moved when the bid was in the last 2 minutes).
type BidPlacedMessage struct {
	Type      string    `json:"type"`
	AuctionID string    `json:"auctionId"`
	BidID     string    `json:"bidId"`
	Amount    int64     `json:"amount"`
	Currency  string    `json:"currency"`
	PlacedAt  time.Time `json:"placedAt"`
	EndsAt    time.Time `json:"endsAt"`
}

// BidRetractedMessage: a bid was withdrawn. It carries no new high bid on purpose: the price goes
// down here, so a message that arrives after a newer bid_placed (the two are published by
// different requests) would show a price that is too low. The browser refetches instead.
type BidRetractedMessage struct {
	Type        string    `json:"type"`
	AuctionID   string    `json:"auctionId"`
	BidID       string    `json:"bidId"`
	RetractedAt time.Time `json:"retractedAt"`
}

// AuctionExtendedMessage: anti-sniping moved the end; the browser restarts its countdown.
type AuctionExtendedMessage struct {
	Type      string    `json:"type"`
	AuctionID string    `json:"auctionId"`
	EndsAt    time.Time `json:"endsAt"`
}

// AuctionEndedMessage: bidding is over. HighBid is null when nobody bid. ReserveMet is shown
// after the end anyway ("reserve met / not met"); the reserve amount never is.
type AuctionEndedMessage struct {
	Type       string    `json:"type"`
	AuctionID  string    `json:"auctionId"`
	EndedAt    time.Time `json:"endedAt"`
	HighBid    *int64    `json:"highBid"`
	Currency   string    `json:"currency,omitempty"`
	ReserveMet bool      `json:"reserveMet"`
	BoughtNow  bool      `json:"boughtNow"`
}

// Subscribe registers the live updates on the bus. Call it once at startup.
//
// The five events share one subscription (eventbus.OnAny), so browsers get them in publish
// order. That isn't always commit order: the bid request publishes BidPlaced after its commit,
// the scheduler AuctionEnded after its own, so a bid accepted just before the end can arrive
// after auction_ended. auction_ended's highBid already includes it (the end is read under the
// auction's row lock), so browsers treat auction_ended as final and ignore what follows it.
func Subscribe(sub eventbus.Subscriber, b Broadcaster) error {
	return eventbus.OnAny(sub, subscriberName, func(_ context.Context, e eventbus.Event) error {
		switch e := e.(type) {
		case auction.AuctionStarted:
			return b.Broadcast(AuctionTopic(e.AuctionID), AuctionStartedMessage{
				Type:      TypeAuctionStarted,
				AuctionID: e.AuctionID,
				EndsAt:    e.EndsAt,
			})
		case bidding.BidPlaced:
			return b.Broadcast(AuctionTopic(e.AuctionID), bidPlacedMessage(e))
		case bidding.BidRetracted:
			return b.Broadcast(AuctionTopic(e.AuctionID), BidRetractedMessage{
				Type:        TypeBidRetracted,
				AuctionID:   e.AuctionID,
				BidID:       e.BidID,
				RetractedAt: e.RetractedAt,
			})
		case auction.AuctionExtended:
			return b.Broadcast(AuctionTopic(e.AuctionID), AuctionExtendedMessage{
				Type:      TypeAuctionExtended,
				AuctionID: e.AuctionID,
				EndsAt:    e.NewEndsAt,
			})
		case auction.AuctionEnded:
			return b.Broadcast(AuctionTopic(e.AuctionID), auctionEndedMessage(e))
		default:
			return fmt.Errorf("live: unexpected event %T", e)
		}
	}, auction.AuctionStarted{}, bidding.BidPlaced{}, bidding.BidRetracted{},
		auction.AuctionExtended{}, auction.AuctionEnded{})
}

func bidPlacedMessage(e bidding.BidPlaced) BidPlacedMessage {
	return BidPlacedMessage{
		Type:      TypeBidPlaced,
		AuctionID: e.AuctionID,
		BidID:     e.BidID,
		Amount:    e.Amount.Amount,
		Currency:  string(e.Amount.Currency),
		PlacedAt:  e.PlacedAt,
		EndsAt:    e.EndsAt,
	}
}

func auctionEndedMessage(e auction.AuctionEnded) AuctionEndedMessage {
	m := AuctionEndedMessage{
		Type:       TypeAuctionEnded,
		AuctionID:  e.AuctionID,
		EndedAt:    e.EndedAt,
		ReserveMet: e.ReserveMet,
		BoughtNow:  e.BoughtNow,
	}
	if e.HighBidderID != "" {
		amount := e.HighBid.Amount
		m.HighBid = &amount
		m.Currency = string(e.HighBid.Currency)
	}
	return m
}
