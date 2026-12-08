package notification

import (
	"context"
	"errors"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// The events this module consumes, and who is notified for each. The module publishes none.
//
//	bidding.BidPlaced           outbid               the previous high bidder (bidder)
//	auction.AuctionWon          auction_won          the buyer (buyer) and the seller (seller)
//	auction.AuctionSold         auction_sold         the buyer (buyer) and the seller (seller)
//	auction.ReserveNotMet       reserve_not_met      the seller (seller) and the high bidder (bidder)
//	auction.SecondChanceOffered second_chance_offer  the next bidder (bidder)

// subscriberName names this module's subscriptions in the bus's logs.
const subscriberName = "notification"

// handleTimeout bounds one event's work; the bus gives handlers no deadline.
const handleTimeout = 10 * time.Second

// Subscribe registers the module's handlers on the bus. Call it once at startup.
func (s *Service) Subscribe(sub eventbus.Subscriber) error {
	return errors.Join(
		on(s, sub, fromBidPlaced),
		on(s, sub, fromAuctionWon),
		on(s, sub, fromAuctionSold),
		on(s, sub, fromReserveNotMet),
		on(s, sub, fromSecondChanceOffered),
	)
}

// on subscribes a mapping from event E to the notifications it causes; the service stores them.
func on[E eventbus.Event](s *Service, sub eventbus.Subscriber, notifications func(E) []Notification) error {
	return eventbus.On(sub, subscriberName, func(ctx context.Context, e E) error {
		ctx, cancel := context.WithTimeout(ctx, handleTimeout)
		defer cancel()
		return s.notify(ctx, notifications(e))
	})
}

// The mappings below are pure functions of the event, so they're tested without a database.

func fromBidPlaced(e bidding.BidPlaced) []Notification {
	// Empty for the first bid and when the high bidder raised their own bid.
	if e.OutbidBidderID == "" || e.OutbidBidderID == e.BidderID {
		return nil
	}
	return []Notification{{UserID: e.OutbidBidderID, Kind: KindOutbid, Role: RoleBidder,
		AuctionID: e.AuctionID, ListingID: e.ListingID, Amount: e.Amount, CreatedAt: e.PlacedAt}}
}

func fromAuctionWon(e auction.AuctionWon) []Notification {
	n := Notification{Kind: KindAuctionWon, AuctionID: e.AuctionID, ListingID: e.ListingID,
		Amount: e.Amount, CreatedAt: e.At}
	return []Notification{as(n, e.BuyerID, RoleBuyer), as(n, e.SellerID, RoleSeller)}
}

func fromAuctionSold(e auction.AuctionSold) []Notification {
	n := Notification{Kind: KindAuctionSold, AuctionID: e.AuctionID, ListingID: e.ListingID,
		Amount: e.Amount, CreatedAt: e.SoldAt}
	return []Notification{as(n, e.BuyerID, RoleBuyer), as(n, e.SellerID, RoleSeller)}
}

func fromReserveNotMet(e auction.ReserveNotMet) []Notification {
	n := Notification{Kind: KindReserveNotMet, AuctionID: e.AuctionID, ListingID: e.ListingID,
		Amount: e.HighBid, CreatedAt: e.At}
	return []Notification{as(n, e.SellerID, RoleSeller), as(n, e.HighBidderID, RoleBidder)}
}

func fromSecondChanceOffered(e auction.SecondChanceOffered) []Notification {
	return []Notification{{UserID: e.BidderID, Kind: KindSecondChanceOffer, Role: RoleBidder,
		AuctionID: e.AuctionID, ListingID: e.ListingID, Amount: e.Amount, CreatedAt: e.At}}
}

// as returns a copy of n addressed to userID in role.
func as(n Notification, userID string, role Role) Notification {
	n.UserID, n.Role = userID, role
	return n
}
