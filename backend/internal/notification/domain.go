// Package notification tells users what happened in their auctions. It subscribes to bidding
// and auction events on the bus (Observer) and stores one in-app notification per recipient;
// users list them and mark them read through the HTTP API.
//
// A notification stores its kind, the recipient's role and the facts (listing, amount), not
// rendered text, so the web app can show it in the user's language.
package notification

import (
	"context"
	"errors"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Kind is what happened. The values match the notification_kind enum (migrations
// 00015 and 00030).
type Kind string

const (
	KindOutbid               Kind = "outbid"                 // someone bid more than you
	KindAuctionWon           Kind = "auction_won"            // the auction ended with a buyer
	KindAuctionSold          Kind = "auction_sold"           // the deal was completed
	KindReserveNotMet        Kind = "reserve_not_met"        // ended below the reserve: negotiation
	KindNegotiationOffer     Kind = "negotiation_offer"      // the other party made an offer
	KindSecondChanceOffer    Kind = "second_chance_offer"    // the buyer backed out: the next bidder may buy
	KindSecondChanceAccepted Kind = "second_chance_accepted" // the other party accepted, it's your turn
	KindAuctionUnsold        Kind = "auction_unsold"         // ended with no bids (seller)
	KindDealDeclined         Kind = "deal_declined"          // the other party walked away
	KindDealExpired          Kind = "deal_expired"           // nobody agreed before the deadline
	KindDealClosed           Kind = "deal_closed"            // a moderator closed the deal
)

// Role is what the recipient was in the auction; the same kind reads differently for each.
// The values match the notification_role enum.
type Role string

const (
	RoleBidder Role = "bidder"
	RoleBuyer  Role = "buyer"
	RoleSeller Role = "seller"
)

// Notification is one message to one user. Amount is the bid or price that the kind is about
// (the new high bid for outbid, the sale price for won/sold, the offer), in the listing's
// currency. The kinds about an auction that ended unsold have none (the zero Money).
type Notification struct {
	ID           string
	UserID       string
	Kind         Kind
	Role         Role
	AuctionID    string
	ListingID    string
	ListingTitle string // filled in by the repository from the listing
	Amount       money.Money
	CreatedAt    time.Time // when the event happened
	ReadAt       time.Time // zero while unread
}

// ErrNotFound means the notification (or, on create, its listing) doesn't exist, or belongs
// to another user.
var ErrNotFound = errors.New("notification: not found")

// ErrAlreadyStored means a notification with that ID exists: an earlier attempt to store it
// succeeded although it reported an error. Create's caller treats it as success.
var ErrAlreadyStored = errors.New("notification: already stored")

// Repository stores notifications.
type Repository interface {
	// Create stores n (ID set by the caller) and returns it with ListingTitle filled in.
	// ErrNotFound if the listing doesn't exist, ErrAlreadyStored if the ID is taken.
	Create(ctx context.Context, n Notification) (Notification, error)
	// List returns up to limit of userID's notifications, newest first, older than before
	// (a notification ID) when before isn't empty.
	List(ctx context.Context, userID, before string, limit int) ([]Notification, error)
	// CountUnread counts userID's unread notifications.
	CountUnread(ctx context.Context, userID string) (int, error)
	// MarkRead marks one of userID's notifications read at now (the first read time is kept).
	// ErrNotFound if it isn't theirs.
	MarkRead(ctx context.Context, userID, id string, now time.Time) error
	// MarkAllRead marks every unread notification of userID read at now and returns how many.
	MarkAllRead(ctx context.Context, userID string, now time.Time) (int, error)
	// Prefs returns userID's notification switches. ErrNotFound if there is no such user.
	Prefs(ctx context.Context, userID string) (Prefs, error)
}

// Prefs are the switches in Settings → Notifications that decide what is stored. Only the
// two that have notifications behind them are here; "watched" and "news" are saved by the user
// module but nothing is sent for them yet.
type Prefs struct {
	Outbid  bool // someone outbid you
	Results bool // how your car's auction ended (seller)
	Deleted bool // the account was deleted: nothing is stored any more
}

// Wants reports whether a user with these switches gets n. What a buyer must act on (won,
// second-chance offer, negotiating below the reserve) can't be switched off: missing it would
// break the deal. Nor can an offer that waits for the seller's answer. A seller's results can.
func (p Prefs) Wants(n Notification) bool {
	switch {
	case p.Deleted:
		return false
	case n.Kind == KindOutbid:
		return p.Outbid
	case n.Role == RoleSeller:
		switch n.Kind {
		case KindAuctionSold, KindReserveNotMet, KindAuctionWon,
			KindAuctionUnsold, KindDealDeclined, KindDealExpired, KindDealClosed:
			return p.Results
		}
	}
	return true
}
