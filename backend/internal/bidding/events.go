package bidding

import (
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Events published by the bidding service after a command's transaction commits. Times are
// UTC; amounts are in the listing's currency. Bids are public, so amounts may be shown; the
// hidden reserve never appears (only the auction knows it).

// BidPlaced: a PlaceBid command executed. EndsAt is the auction's end after the bid (moved
// when the bid was in the last 2 minutes; the auction publishes AuctionExtended for that).
// OutbidBidderID is the previous high bidder, empty when there was none or they raised their
// own bid. Subscribers: live (ws hub, live price); planned: notification (UserOutbid), search.
type BidPlaced struct {
	AuctionID      string
	ListingID      string
	BidID          string
	BidderID       string
	Amount         money.Money
	PlacedAt       time.Time
	EndsAt         time.Time
	OutbidBidderID string
}

func (BidPlaced) EventName() string { return "bidding.bid_placed" }

// BidRetracted: a RetractBid command executed. HighBidderID and HighBid are the high bid
// after the retraction (empty and zero when no bid stands). Planned subscribers: live (ws hub),
// notification (the new high bidder), admin (retractions are watched for abuse).
type BidRetracted struct {
	AuctionID    string
	ListingID    string
	BidID        string
	BidderID     string
	Amount       money.Money
	RetractedAt  time.Time
	HighBidderID string
	HighBid      money.Money
}

func (BidRetracted) EventName() string { return "bidding.bid_retracted" }
