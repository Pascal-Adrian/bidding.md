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

// AuctionStarted: Scheduled → Active. Subscribers: live (ws hub, bidding opens); planned:
// notification (watchers), search.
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
// notification (buyer and seller), checkout (creates the order), messaging (opens the deal thread).
type AuctionWon struct {
	Ref
	BuyerID string
	Amount  money.Money
	At      time.Time
}

func (AuctionWon) EventName() string { return "auction.won" }

// AuctionWon is also recorded when a negotiation or a second-chance offer is accepted
// (Negotiation/SecondChanceOffer → AwaitingCompletion), with that buyer and the agreed price;
// checkout then starts a new order.

// ReserveNotMet: Ended → Negotiation, open until DeadlineAt. Subscribers: notification
// (seller and high bidder), messaging (opens the thread between them).
type ReserveNotMet struct {
	Ref
	HighBidderID string
	HighBid      money.Money
	DeadlineAt   time.Time
	At           time.Time
}

func (ReserveNotMet) EventName() string { return "auction.reserve_not_met" }

// NegotiationOfferMade: an offer or counter-offer in a negotiation (ByID is the seller or the
// high bidder). Subscribers: notification (to the other party); planned: messaging.
type NegotiationOfferMade struct {
	Ref
	HighBidderID string
	ByID         string
	Amount       money.Money
	DeadlineAt   time.Time
	At           time.Time
}

func (NegotiationOfferMade) EventName() string { return "auction.negotiation_offer_made" }

// NegotiationExtended: a moderator moved a negotiation's deadline to DeadlineAt. Planned
// subscribers: notification (both parties).
type NegotiationExtended struct {
	Ref
	DeadlineAt time.Time
	At         time.Time
}

func (NegotiationExtended) EventName() string { return "auction.negotiation_extended" }

// BuyerBackedOut: AwaitingCompletion → BuyerBackedOut, marked by a moderator or by the buyer
// (ByModerator). Subscribers: checkout (cancels the order), messaging (closes the thread);
// planned: notification. The buyer's ban from bidding needs no subscriber: bidding reads
// auction_backouts (ADR 0019).
type BuyerBackedOut struct {
	Ref
	BuyerID     string
	ByModerator bool
	At          time.Time
}

func (BuyerBackedOut) EventName() string { return "auction.buyer_backed_out" }

// SecondChanceOffered: BuyerBackedOut → SecondChanceOffer, open until DeadlineAt.
// SellerMustAccept: the price is below the hidden reserve, so the seller must accept too.
// Subscriber: notification (to the next bidder, and to a seller who must accept).
type SecondChanceOffered struct {
	Ref
	BidderID         string
	Amount           money.Money
	SellerMustAccept bool
	DeadlineAt       time.Time
	At               time.Time
}

func (SecondChanceOffered) EventName() string { return "auction.second_chance_offered" }

// SecondChanceAccepted: SecondChanceOffer → SecondChanceOffer, the first of the bidder and the
// seller accepted an offer below the reserve (ByID); the deal is won when the other accepts.
// Subscriber: notification (to the other party).
type SecondChanceAccepted struct {
	Ref
	BidderID   string
	ByID       string
	Amount     money.Money
	DeadlineAt time.Time
	At         time.Time
}

func (SecondChanceAccepted) EventName() string { return "auction.second_chance_accepted" }

// AuctionSold: AwaitingCompletion → Sold, when both parties confirmed the handover. Subscribers:
// notification (buyer and seller); planned: messaging, user (lifts the new-account bid limit).
type AuctionSold struct {
	Ref
	BuyerID string
	Amount  money.Money
	SoldAt  time.Time
}

func (AuctionSold) EventName() string { return "auction.sold" }

// UnsoldReason says why an auction ended without a sale.
type UnsoldReason string

const (
	UnsoldNoBids   UnsoldReason = "no_bids"  // Ended with no bids
	UnsoldDeclined UnsoldReason = "declined" // a party walked away (ByID)
	UnsoldExpired  UnsoldReason = "expired"  // the negotiation or second-chance offer lapsed
	UnsoldClosed   UnsoldReason = "closed"   // a moderator closed the deal
)

// AuctionUnsold: Ended (no bids), AwaitingCompletion (closed by a moderator), Negotiation,
// BuyerBackedOut or SecondChanceOffer → Unsold. BuyerID is the other party of the deal that
// ended: empty without bids, and when the buyer had backed out already. ByID is set when Reason
// is declined. Won: the buyer had won (AwaitingCompletion), so there is an order. Subscribers:
// checkout (cancels the order, refunds its fee), messaging (closes the threads), notification
// (the parties; the one who declined knows already); planned: search.
type AuctionUnsold struct {
	Ref
	Reason  UnsoldReason
	BuyerID string
	ByID    string
	Won     bool
	At      time.Time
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
