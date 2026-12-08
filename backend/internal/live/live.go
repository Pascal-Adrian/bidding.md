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

// AllowTopic reports whether a browser may subscribe to topic: "auction:<uuid>". Anyone may
// watch any auction (bids are public). It doesn't check that the auction exists; an unknown
// ID just never gets a message.
func AllowTopic(topic string) bool {
	id, ok := strings.CutPrefix(topic, auctionTopicPrefix)
	if !ok {
		return false
	}
	_, err := uuid.Parse(id)
	return err == nil
}

// Broadcaster sends a message to every browser subscribed to a topic; *ws.Hub implements it.
type Broadcaster interface {
	Broadcast(topic string, msg any) error
}

// Message types, the "type" field of every message.
const (
	TypeBidPlaced       = "bid_placed"
	TypeAuctionExtended = "auction_extended"
	TypeAuctionEnded    = "auction_ended"
)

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
func Subscribe(sub eventbus.Subscriber, b Broadcaster) error {
	if err := eventbus.On(sub, subscriberName, func(_ context.Context, e bidding.BidPlaced) error {
		return b.Broadcast(AuctionTopic(e.AuctionID), BidPlacedMessage{
			Type:      TypeBidPlaced,
			AuctionID: e.AuctionID,
			BidID:     e.BidID,
			Amount:    e.Amount.Amount,
			Currency:  string(e.Amount.Currency),
			PlacedAt:  e.PlacedAt,
			EndsAt:    e.EndsAt,
		})
	}); err != nil {
		return err
	}
	if err := eventbus.On(sub, subscriberName, func(_ context.Context, e auction.AuctionExtended) error {
		return b.Broadcast(AuctionTopic(e.AuctionID), AuctionExtendedMessage{
			Type:      TypeAuctionExtended,
			AuctionID: e.AuctionID,
			EndsAt:    e.NewEndsAt,
		})
	}); err != nil {
		return err
	}
	return eventbus.On(sub, subscriberName, func(_ context.Context, e auction.AuctionEnded) error {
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
		return b.Broadcast(AuctionTopic(e.AuctionID), m)
	})
}
