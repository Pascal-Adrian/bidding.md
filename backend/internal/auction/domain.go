// Package auction owns the selling lifecycle of an approved listing: when it starts, anti-sniping
// extensions, how it ends, and what happens to the deal afterwards. The lifecycle is the State
// pattern (state.go). Review before approval stays in catalog (ADR 0002).
package auction

import (
	"errors"
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// StateName names a lifecycle state. Stored in auctions.state (enum auction_state).
type StateName string

const (
	StateScheduled          StateName = "scheduled"
	StateActive             StateName = "active"
	StateExtended           StateName = "extended" // a late bid moved the end (anti-sniping)
	StateEnded              StateName = "ended"    // time is up; the outcome is not settled yet
	StateAwaitingCompletion StateName = "awaiting_completion"
	StateNegotiation        StateName = "negotiation" // reserve not met: seller and high bidder talk
	StateBuyerBackedOut     StateName = "buyer_backed_out"
	StateSecondChanceOffer  StateName = "second_chance_offer"
	StateSold               StateName = "sold"
	StateUnsold             StateName = "unsold"
	StateRelisted           StateName = "relisted"
	StateCancelled          StateName = "cancelled"
)

// Anti-sniping: a bid placed when at most ExtensionWindow is left moves the end by
// ExtensionTime.
const (
	ExtensionWindow = 2 * time.Minute
	ExtensionTime   = 2 * time.Minute
)

// Deal windows: a negotiation (reserve not met) and a second-chance offer lapse to Unsold
// when nobody accepted in time.
const (
	NegotiationWindow  = 72 * time.Hour
	SecondChanceWindow = 48 * time.Hour
	// MaxNegotiationExtension caps one moderator extension of a negotiation.
	MaxNegotiationExtension = 7 * 24 * time.Hour
)

var (
	// ErrInvalidTransition: the operation is not allowed in the auction's current state.
	ErrInvalidTransition = errors.New("auction: not allowed in this state")
	// ErrTooEarly: starting before StartsAt or ending before EndsAt.
	ErrTooEarly = errors.New("auction: too early")
	// ErrBiddingClosed: a bid at or after EndsAt, before the auction was ended.
	ErrBiddingClosed = errors.New("auction: bidding has closed")
	// ErrInvalid: bad input for a new auction or a transition (missing IDs, wrong currency,
	// wrong price, …). The state did not change.
	ErrInvalid = errors.New("auction: invalid")
	// ErrBuyNowClosed: the buy-now price is gone because the auction has a bid.
	ErrBuyNowClosed = errors.New("auction: buy-now is no longer available")
	// ErrNotFound: no auction with that ID.
	ErrNotFound = errors.New("auction: not found")
	// ErrNotParty: the user isn't the seller or the buyer this deal operation is for.
	ErrNotParty = errors.New("auction: not a party to this deal")
	// ErrNoNextBidder: a second-chance offer needs a bidder who hasn't backed out yet.
	ErrNoNextBidder = errors.New("auction: no other bidder to offer the car to")
	// ErrDealExpired: a negotiation or second-chance offer is past its deadline; only the
	// scheduler's Expire may still move it (to Unsold).
	ErrDealExpired = errors.New("auction: the deal has lapsed")
)

// Details is the plain data of an auction, everything but its state. Seller and currency are
// the listing's.
type Details struct {
	ID        string // UUID; empty until stored
	ListingID string
	SellerID  string
	Currency  money.Currency
	StartsAt  time.Time
	EndsAt    time.Time // moves later with each extension
	// Reserve is the listing's hidden reserve; zero Amount = no reserve. It never leaves this
	// module: events and buyers only learn ReserveMet.
	Reserve money.Money
	// BuyNow is the listing's buy-now price; zero Amount = none. Never together with a reserve.
	BuyNow money.Money
	// HasBids is set by the first accepted bid; from then on the buy-now price is gone.
	HasBids bool

	// Set when the auction ends with bids.
	BuyerID    string      // the high bidder; the next bidder after a second-chance offer
	Price      money.Money // the high bid, then the agreed price; zero without a buyer
	ReserveMet bool        // false without bids

	// The deal after bidding.
	// Offer is a negotiation's standing offer, or in a second-chance offer below the reserve
	// the offered price once one of the two parties accepted it; zero Amount = none.
	Offer      money.Money
	OfferBy    string    // who made (or accepted) it: the seller or the buyer (BuyerID)
	DeadlineAt time.Time // negotiation or second-chance offer: when it lapses to Unsold
}

// SellerMustAccept reports whether a second-chance offer needs the seller's acceptance as well
// as the bidder's: its price (the next bidder's bid) is below the hidden reserve. A seller
// who set no reserve, or whose reserve the bid meets, is bound to sell.
func (d Details) SellerMustAccept() bool {
	return d.Reserve.Amount > 0 && d.Price.Amount < d.Reserve.Amount
}

// Outcome is what bidding reports when an auction ends. The auction module doesn't read bids
// itself; the caller passes the result in. Whether the hidden reserve was met is decided by
// the auction (End), which is the only one that knows the reserve.
type Outcome struct {
	HighBidderID string      // "" = there were no bids
	HighBid      money.Money // in the auction's currency
}

// Auction is the State pattern's Context. Every operation is handed to the current state,
// which either refuses it with ErrInvalidTransition or changes the auction and moves it to the
// next state. Each transition records a domain event; the service publishes them after it has
// saved the auction (TakeEvents).
type Auction struct {
	details Details
	state   State
	events  []eventbus.Event
}

// NewScheduled returns an auction for an approved listing, in the Scheduled state. d gives the
// listing, seller, currency, window and the optional Reserve or BuyNow price (a zero Money
// means none; its currency is set to d.Currency). Nothing can have happened yet, so the
// outcome fields (BuyerID, Price, ReserveMet, HasBids) must be empty.
func NewScheduled(d Details) (*Auction, error) {
	if d.BuyerID != "" || d.Price != (money.Money{}) || d.ReserveMet || d.HasBids {
		return nil, fmt.Errorf("%w: a new auction has no outcome", ErrInvalid)
	}
	d.StartsAt, d.EndsAt = d.StartsAt.UTC(), d.EndsAt.UTC()
	if d.Reserve.Amount == 0 {
		d.Reserve = money.Money{Currency: d.Currency}
	}
	if d.BuyNow.Amount == 0 {
		d.BuyNow = money.Money{Currency: d.Currency}
	}
	if err := checkDetails(d); err != nil {
		return nil, err
	}
	return &Auction{details: d, state: scheduled{}}, nil
}

// Restore rebuilds a stored auction in its saved state (the repository uses it). It records
// no event: nothing happened, it was only loaded.
func Restore(d Details, name StateName) (*Auction, error) {
	st, ok := statesByName[name]
	if !ok {
		return nil, fmt.Errorf("%w: unknown state %q", ErrInvalid, name)
	}
	if d.ID == "" {
		return nil, fmt.Errorf("%w: a stored auction needs its ID", ErrInvalid)
	}
	if err := checkDetails(d); err != nil {
		return nil, err
	}
	return &Auction{details: d, state: st}, nil
}

// checkDetails checks what every auction needs, new or stored.
func checkDetails(d Details) error {
	switch {
	case d.ListingID == "" || d.SellerID == "":
		return fmt.Errorf("%w: listing and seller are required", ErrInvalid)
	case !d.Currency.Valid():
		return fmt.Errorf("%w: currency %q", ErrInvalid, d.Currency)
	case d.StartsAt.IsZero() || !d.EndsAt.After(d.StartsAt):
		return fmt.Errorf("%w: the end must be after the start", ErrInvalid)
	case d.Reserve.Amount < 0 || d.Reserve.Currency != d.Currency:
		return fmt.Errorf("%w: reserve %s", ErrInvalid, d.Reserve)
	case d.BuyNow.Amount < 0 || d.BuyNow.Currency != d.Currency:
		return fmt.Errorf("%w: buy-now price %s", ErrInvalid, d.BuyNow)
	case d.Reserve.Amount > 0 && d.BuyNow.Amount > 0:
		// A public buy-now price would cap the hidden reserve (catalog refuses it too).
		return fmt.Errorf("%w: a reserve or a buy-now price, not both", ErrInvalid)
	}
	return nil
}

// Details returns a copy of the auction's data.
func (a *Auction) Details() Details { return a.details }

// State returns the name of the current state.
func (a *Auction) State() StateName { return a.state.Name() }

// TakeEvents returns the events recorded since the last call and forgets them.
func (a *Auction) TakeEvents() []eventbus.Event {
	events := a.events
	a.events = nil
	return events
}

// Start opens bidding: Scheduled → Active, from StartsAt on.
func (a *Auction) Start(now time.Time) error { return a.state.start(a, now.UTC()) }

// OnBid is called for every accepted bid. A bid in the last ExtensionWindow moves the end by
// ExtensionTime: Active → Extended, or Extended again.
func (a *Auction) OnBid(at time.Time) error { return a.state.onBid(a, at.UTC()) }

// BuyNow sells at the buy-now price at once, before the first bid and before EndsAt:
// Active → Ended (AuctionEnded with BoughtNow); Settle then moves it to AwaitingCompletion.
func (a *Auction) BuyNow(buyerID string, now time.Time) error {
	return a.state.buyNow(a, buyerID, now.UTC())
}

// End closes bidding with the result from bidding: Active/Extended → Ended, from EndsAt on.
func (a *Auction) End(now time.Time, o Outcome) error { return a.state.end(a, now.UTC(), o) }

// Settle decides what happens after the end: Ended → AwaitingCompletion (reserve met or no
// reserve), Negotiation (reserve not met) or Unsold (no bids).
func (a *Auction) Settle(now time.Time) error { return a.state.settle(a, now.UTC()) }

// Sell completes the deal at the agreed price, once the handover is done (checkout):
// AwaitingCompletion → Sold.
func (a *Auction) Sell(price money.Money, now time.Time) error {
	return a.state.sell(a, price, now.UTC())
}

// BackOut records that the buyer didn't complete, marked by a moderator or by the buyer:
// AwaitingCompletion → BuyerBackedOut.
func (a *Auction) BackOut(byModerator bool, now time.Time) error {
	return a.state.backOut(a, byModerator, now.UTC())
}

// OfferSecondChance offers the car to the next bidder at their bid:
// BuyerBackedOut → SecondChanceOffer.
func (a *Auction) OfferSecondChance(bidderID string, amount money.Money, now time.Time) error {
	return a.state.offerSecondChance(a, bidderID, amount, now.UTC())
}

// MarkUnsold is a moderator closing a deal without a sale: AwaitingCompletion, Negotiation,
// BuyerBackedOut or SecondChanceOffer → Unsold.
func (a *Auction) MarkUnsold(now time.Time) error { return a.state.markUnsold(a, now.UTC()) }

// MakeOffer proposes a price in a negotiation, by the seller or the high bidder; it replaces
// the standing offer: Negotiation → Negotiation.
func (a *Auction) MakeOffer(byID string, amount money.Money, now time.Time) error {
	return a.state.makeOffer(a, byID, amount, now.UTC())
}

// Accept agrees to the deal: in a negotiation the standing offer (by the other party) or, for
// the seller without an offer, the high bid; a second-chance offer by its bidder.
// → AwaitingCompletion (AuctionWon), and checkout takes over.
func (a *Auction) Accept(userID string, now time.Time) error {
	return a.state.accept(a, userID, now.UTC())
}

// Decline walks away from a negotiation (either party) or a second-chance offer (its bidder):
// → Unsold.
func (a *Auction) Decline(userID string, now time.Time) error {
	return a.state.decline(a, userID, now.UTC())
}

// Expire closes a negotiation or second-chance offer past its DeadlineAt: → Unsold.
func (a *Auction) Expire(now time.Time) error { return a.state.expire(a, now.UTC()) }

// ExtendNegotiation moves a negotiation's deadline later by by (a moderator, at most
// MaxNegotiationExtension at a time): Negotiation → Negotiation.
func (a *Auction) ExtendNegotiation(by time.Duration, now time.Time) error {
	return a.state.extend(a, by, now.UTC())
}

// OnBidsWithdrawn records that no bid stands any more (all were retracted): buy-now is open again.
func (a *Auction) OnBidsWithdrawn() error { return a.state.bidsWithdrawn(a) }

// Relist records that the unsold car was listed again (a clone of the listing):
// Unsold → Relisted.

func (a *Auction) Relist(now time.Time) error { return a.state.relist(a, now.UTC()) }

// Cancel withdraws an auction before it started: Scheduled → Cancelled.
func (a *Auction) Cancel(now time.Time) error { return a.state.cancel(a, now.UTC()) }

// moveTo is how a state changes the context: the next state and the event for it.
func (a *Auction) moveTo(next State, e eventbus.Event) {
	a.state = next
	a.events = append(a.events, e)
}

// refuse is the error for an operation the current state doesn't allow.
func (a *Auction) refuse(op string) error {
	return fmt.Errorf("%w: can't %s an auction that is %s", ErrInvalidTransition, op, a.state.Name())
}

// ref is the part every event carries.
func (a *Auction) ref() Ref {
	return Ref{AuctionID: a.details.ID, ListingID: a.details.ListingID, SellerID: a.details.SellerID}
}

// checkParty checks that userID is the seller or the high bidder.
func (a *Auction) checkParty(userID string) error {
	if userID == "" || (userID != a.details.SellerID && userID != a.details.BuyerID) {
		return ErrNotParty
	}
	return nil
}

// checkAmount checks that m is a positive amount in the auction's currency.
func (a *Auction) checkAmount(m money.Money) error {
	if m.Currency != a.details.Currency || m.Amount <= 0 {
		return fmt.Errorf("%w: amount %s, want a positive %s amount", ErrInvalid, m, a.details.Currency)
	}
	return nil
}
