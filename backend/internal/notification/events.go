package notification

import (
	"context"
	"errors"
	"slices"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// The events this module consumes, and who is notified for each. The module publishes none.
//
//	bidding.BidPlaced             outbid                  the previous high bidder (bidder)
//	auction.AuctionWon            auction_won             the buyer (buyer) and the seller (seller)
//	auction.AuctionSold           auction_sold            the buyer (buyer) and the seller (seller)
//	auction.ReserveNotMet         reserve_not_met         the seller (seller) and the high bidder (bidder)
//	auction.NegotiationOfferMade  negotiation_offer       the party who didn't make the offer
//	auction.SecondChanceOffered   second_chance_offer     the next bidder (bidder), and the seller
//	                                                      (seller) when they must accept too
//	auction.SecondChanceAccepted  second_chance_accepted  the party who hasn't accepted yet
//	auction.AuctionUnsold         by Reason:              the seller (seller) and the deal's other party
//	  no_bids                     auction_unsold          (bidder; buyer if they had won), except
//	  declined                    deal_declined           whoever declined
//	  expired                     deal_expired
//	  closed                      deal_closed

// subscriberName names this module's subscriptions in the bus's logs.
const subscriberName = "notification"

// Subscribe registers the module's handlers on the bus. Call it once at startup.
func (s *Service) Subscribe(sub eventbus.Subscriber) error {
	return errors.Join(
		on(s, sub, fromBidPlaced),
		on(s, sub, fromAuctionWon),
		on(s, sub, fromAuctionSold),
		on(s, sub, fromReserveNotMet),
		on(s, sub, fromNegotiationOfferMade),
		on(s, sub, fromSecondChanceOffered),
		on(s, sub, fromSecondChanceAccepted),
		on(s, sub, fromAuctionUnsold),
	)
}

// on subscribes a mapping from event E to the notifications it causes; the service stores
// them in the background (Service.handle), so the handler itself returns at once.
func on[E eventbus.Event](s *Service, sub eventbus.Subscriber, notifications func(E) []Notification) error {
	return eventbus.On(sub, subscriberName, func(ctx context.Context, e E) error {
		s.handle(ctx, notifications(e))
		return nil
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

func fromNegotiationOfferMade(e auction.NegotiationOfferMade) []Notification {
	n := Notification{Kind: KindNegotiationOffer, AuctionID: e.AuctionID, ListingID: e.ListingID,
		Amount: e.Amount, CreatedAt: e.At}
	return except(e.ByID, as(n, e.SellerID, RoleSeller), as(n, e.HighBidderID, RoleBidder))
}

func fromSecondChanceOffered(e auction.SecondChanceOffered) []Notification {
	n := Notification{Kind: KindSecondChanceOffer, AuctionID: e.AuctionID, ListingID: e.ListingID,
		Amount: e.Amount, CreatedAt: e.At}
	ns := []Notification{as(n, e.BidderID, RoleBidder)}
	if e.SellerMustAccept {
		ns = append(ns, as(n, e.SellerID, RoleSeller))
	}
	return ns
}

func fromSecondChanceAccepted(e auction.SecondChanceAccepted) []Notification {
	n := Notification{Kind: KindSecondChanceAccepted, AuctionID: e.AuctionID, ListingID: e.ListingID,
		Amount: e.Amount, CreatedAt: e.At}
	return except(e.ByID, as(n, e.SellerID, RoleSeller), as(n, e.BidderID, RoleBidder))
}

// unsoldKinds is what each reason for ending unsold is called in a notification.
var unsoldKinds = map[auction.UnsoldReason]Kind{
	auction.UnsoldNoBids:   KindAuctionUnsold,
	auction.UnsoldDeclined: KindDealDeclined,
	auction.UnsoldExpired:  KindDealExpired,
	auction.UnsoldClosed:   KindDealClosed,
}

func fromAuctionUnsold(e auction.AuctionUnsold) []Notification {
	kind, ok := unsoldKinds[e.Reason]
	if !ok {
		return nil
	}
	n := Notification{Kind: kind, AuctionID: e.AuctionID, ListingID: e.ListingID, CreatedAt: e.At}
	ns := []Notification{as(n, e.SellerID, RoleSeller)}
	if e.BuyerID != "" {
		role := RoleBidder
		if e.Won {
			role = RoleBuyer
		}
		ns = append(ns, as(n, e.BuyerID, role))
	}
	return except(e.ByID, ns...)
}

// except drops the notification to userID, who caused the event and knows about it.
func except(userID string, ns ...Notification) []Notification {
	return slices.DeleteFunc(ns, func(n Notification) bool { return n.UserID == userID })
}

// as returns a copy of n addressed to userID in role.
func as(n Notification, userID string, role Role) Notification {
	n.UserID, n.Role = userID, role
	return n
}
