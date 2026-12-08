package auction

import (
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Every lifecycle transition records one of these events (Auction.TakeEvents); the service
// publishes them after saving. Times are UTC; amounts are in the listing's currency.

// Ref identifies the auction in every event.
type Ref struct {
	AuctionID string
	ListingID string
	SellerID  string
}

// AuctionStarted: Scheduled → Active. Planned subscribers: notification (watchers), ws hub,
// search.
type AuctionStarted struct {
	Ref
	StartedAt time.Time
	EndsAt    time.Time
}

func (AuctionStarted) EventName() string { return "auction.started" }

// AuctionExtended: a bid in the last 2 minutes moved the end (Active/Extended → Extended).
// Subscribers: live (ws hub, new countdown); planned: notification.
type AuctionExtended struct {
	Ref
	BidAt     time.Time
	NewEndsAt time.Time
}

func (AuctionExtended) EventName() string { return "auction.extended" }

// AuctionEnded: Active/Extended → Ended, at EndsAt or by a buy-now (BoughtNow: the buyer is
// in HighBidderID and the buy-now price in HighBid). HighBidderID is empty when nobody bid.
// Subscribers: live (ws hub); planned: notification, search.
type AuctionEnded struct {
	Ref
	EndedAt      time.Time
	HighBidderID string
	HighBid      money.Money
	ReserveMet   bool
	BoughtNow    bool
}

func (AuctionEnded) EventName() string { return "auction.ended" }

// AuctionWon: Ended → AwaitingCompletion (reserve met or no reserve). Subscribers:
// notification (buyer and seller); planned: messaging (opens the deal thread).
type AuctionWon struct {
	Ref
	BuyerID string
	Amount  money.Money
	At      time.Time
}

func (AuctionWon) EventName() string { return "auction.won" }

// ReserveNotMet: Ended → Negotiation. Subscribers: notification (seller and high bidder);
// planned: messaging (opens the thread between them).
type ReserveNotMet struct {
	Ref
	HighBidderID string
	HighBid      money.Money
	At           time.Time
}

func (ReserveNotMet) EventName() string { return "auction.reserve_not_met" }

// BuyerBackedOut: AwaitingCompletion → BuyerBackedOut. Planned subscribers: user (ban),
// notification.
type BuyerBackedOut struct {
	Ref
	BuyerID string
	At      time.Time
}

func (BuyerBackedOut) EventName() string { return "auction.buyer_backed_out" }

// SecondChanceOffered: BuyerBackedOut → SecondChanceOffer. Subscriber: notification
// (to the next bidder).
type SecondChanceOffered struct {
	Ref
	BidderID string
	Amount   money.Money
	At       time.Time
}

func (SecondChanceOffered) EventName() string { return "auction.second_chance_offered" }

// AuctionSold: AwaitingCompletion/Negotiation/SecondChanceOffer → Sold. Subscribers:
// notification (buyer and seller); planned: messaging, user (lifts the new-account bid limit).
type AuctionSold struct {
	Ref
	BuyerID string
	Amount  money.Money
	SoldAt  time.Time
}

func (AuctionSold) EventName() string { return "auction.sold" }

// AuctionUnsold: Ended (no bids), Negotiation, BuyerBackedOut or SecondChanceOffer → Unsold.
// Planned subscribers: notification (offer to relist), search.
type AuctionUnsold struct {
	Ref
	At time.Time
}

func (AuctionUnsold) EventName() string { return "auction.unsold" }

// AuctionRelisted: Unsold → Relisted. Planned subscriber: search.
type AuctionRelisted struct {
	Ref
	At time.Time
}

func (AuctionRelisted) EventName() string { return "auction.relisted" }

// AuctionCancelled: Scheduled → Cancelled. Planned subscribers: notification (watchers), search.
type AuctionCancelled struct {
	Ref
	At time.Time
}

func (AuctionCancelled) EventName() string { return "auction.cancelled" }
