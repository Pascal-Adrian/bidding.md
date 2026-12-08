package auction

import (
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// State pattern: the auction lifecycle, one type per state.
//
//   - Context: *Auction. Its public methods (Start, OnBid, End, …) hand the call to the
//     current state.
//   - State: the State interface, one method per operation.
//   - ConcreteState: scheduled, active, extended, ended, awaitingCompletion, negotiation,
//     buyerBackedOut, secondChanceOffer, sold, unsold, relisted, cancelled.
//
// Every concrete state embeds refuseAll, which refuses every operation, and defines only the
// operations it allows (Go method promotion: the state's own method shadows the embedded one).
// So the allowed transitions of a state are exactly the methods written on it:
//
//	scheduled           start → active               cancel → cancelled
//	active              onBid → active | extended    end → ended
//	                    buyNow → ended (before the first bid)
//	extended            onBid → extended             end → ended
//	ended               settle → awaitingCompletion | negotiation | unsold
//	awaitingCompletion  sell → sold                  backOut → buyerBackedOut
//	negotiation         sell → sold                  markUnsold → unsold
//	buyerBackedOut      offerSecondChance → secondChanceOffer    markUnsold → unsold
//	secondChanceOffer   sell → sold                  markUnsold → unsold
//	unsold              relist → relisted
//	sold, relisted, cancelled: final, nothing allowed
//
// A state checks its input first and only then changes the auction, so a refused call leaves
// it as it was. The methods are unexported: only this package can implement State, and other
// packages go through *Auction.

// State is one step of the lifecycle.
type State interface {
	Name() StateName
	start(a *Auction, now time.Time) error
	onBid(a *Auction, at time.Time) error
	end(a *Auction, now time.Time, o Outcome) error
	settle(a *Auction, now time.Time) error
	sell(a *Auction, price money.Money, now time.Time) error
	backOut(a *Auction, now time.Time) error
	offerSecondChance(a *Auction, bidderID string, amount money.Money, now time.Time) error
	markUnsold(a *Auction, now time.Time) error
	relist(a *Auction, now time.Time) error
	cancel(a *Auction, now time.Time) error
	buyNow(a *Auction, buyerID string, now time.Time) error
	bidsWithdrawn(a *Auction) error
}

// statesByName maps a stored state name back to its state (Restore).
var statesByName = map[StateName]State{
	StateScheduled: scheduled{}, StateActive: active{}, StateExtended: extended{},
	StateEnded: ended{}, StateAwaitingCompletion: awaitingCompletion{},
	StateNegotiation: negotiation{}, StateBuyerBackedOut: buyerBackedOut{},
	StateSecondChanceOffer: secondChanceOffer{}, StateSold: sold{}, StateUnsold: unsold{},
	StateRelisted: relisted{}, StateCancelled: cancelled{},
}

// refuseAll refuses every operation with ErrInvalidTransition.
type refuseAll struct{}

func (refuseAll) start(a *Auction, _ time.Time) error               { return a.refuse("start") }
func (refuseAll) onBid(a *Auction, _ time.Time) error               { return a.refuse("bid on") }
func (refuseAll) end(a *Auction, _ time.Time, _ Outcome) error      { return a.refuse("end") }
func (refuseAll) settle(a *Auction, _ time.Time) error              { return a.refuse("settle") }
func (refuseAll) backOut(a *Auction, _ time.Time) error             { return a.refuse("back out of") }
func (refuseAll) markUnsold(a *Auction, _ time.Time) error          { return a.refuse("mark unsold") }
func (refuseAll) relist(a *Auction, _ time.Time) error              { return a.refuse("relist") }
func (refuseAll) cancel(a *Auction, _ time.Time) error              { return a.refuse("cancel") }
func (refuseAll) buyNow(a *Auction, _ string, _ time.Time) error    { return a.refuse("buy now") }
func (refuseAll) bidsWithdrawn(a *Auction) error                    { return a.refuse("withdraw the bids of") }
func (refuseAll) sell(a *Auction, _ money.Money, _ time.Time) error { return a.refuse("sell") }
func (refuseAll) offerSecondChance(a *Auction, _ string, _ money.Money, _ time.Time) error {
	return a.refuse("offer a second chance on")
}

// --- Before and during bidding ---

type scheduled struct{ refuseAll }

func (scheduled) Name() StateName { return StateScheduled }

func (scheduled) start(a *Auction, now time.Time) error {
	if now.Before(a.details.StartsAt) {
		return fmt.Errorf("%w: starts at %s", ErrTooEarly, a.details.StartsAt.Format(time.RFC3339))
	}
	a.moveTo(active{}, AuctionStarted{Ref: a.ref(), StartedAt: now, EndsAt: a.details.EndsAt})
	return nil
}

func (scheduled) cancel(a *Auction, now time.Time) error {
	a.moveTo(cancelled{}, AuctionCancelled{Ref: a.ref(), At: now})
	return nil
}

type active struct{ refuseAll }

func (active) Name() StateName { return StateActive }

func (active) onBid(a *Auction, at time.Time) error           { return extendIfLate(a, at) }
func (active) end(a *Auction, now time.Time, o Outcome) error { return endBidding(a, now, o) }

// buyNow is only written on active: extended always has a bid, so there it is refused anyway.
func (active) buyNow(a *Auction, buyerID string, now time.Time) error {
	d := a.details
	switch {
	case d.BuyNow.Amount == 0:
		return fmt.Errorf("%w: the auction has no buy-now price", ErrInvalid)
	case d.HasBids:
		return ErrBuyNowClosed
	case !now.Before(d.EndsAt):
		return ErrBiddingClosed
	case buyerID == "" || buyerID == d.SellerID:
		return fmt.Errorf("%w: the buyer must be another user", ErrInvalid)
	}
	a.details.BuyerID = buyerID
	a.details.Price = d.BuyNow
	a.details.ReserveMet = true // no reserve with a buy-now price
	a.moveTo(ended{}, AuctionEnded{
		Ref: a.ref(), EndedAt: now, HighBidderID: buyerID, HighBid: d.BuyNow, ReserveMet: true, BoughtNow: true,
	})
	return nil
}

// bidsWithdrawn: the last standing bid was retracted, so the auction is again one without
// bids and its buy-now price comes back. Only active: retraction closes long before the end
// (bidding.RetractCutoff), and extended only happens in the last minutes. No event: the
// bidding module publishes BidRetracted.
func (active) bidsWithdrawn(a *Auction) error {
	a.details.HasBids = false
	return nil
}

type extended struct{ refuseAll }

func (extended) Name() StateName { return StateExtended }

func (extended) onBid(a *Auction, at time.Time) error           { return extendIfLate(a, at) }
func (extended) end(a *Auction, now time.Time, o Outcome) error { return endBidding(a, now, o) }

// extendIfLate is the anti-sniping rule shared by active and extended. Every bid closes the
// buy-now price (HasBids); an early bid changes nothing else (active stays active, no event),
// a late one moves the end and the auction to extended.
func extendIfLate(a *Auction, at time.Time) error {
	if !at.Before(a.details.EndsAt) {
		return ErrBiddingClosed
	}
	a.details.HasBids = true
	if a.details.EndsAt.Sub(at) > ExtensionWindow {
		return nil
	}
	a.details.EndsAt = a.details.EndsAt.Add(ExtensionTime)
	a.moveTo(extended{}, AuctionExtended{Ref: a.ref(), BidAt: at, NewEndsAt: a.details.EndsAt})
	return nil
}

// endBidding closes bidding, evaluates the hidden reserve and keeps the outcome for settle.
func endBidding(a *Auction, now time.Time, o Outcome) error {
	if now.Before(a.details.EndsAt) {
		return fmt.Errorf("%w: ends at %s", ErrTooEarly, a.details.EndsAt.Format(time.RFC3339))
	}
	if o.HighBidderID != "" {
		if err := a.checkAmount(o.HighBid); err != nil {
			return err
		}
		a.details.BuyerID = o.HighBidderID
		a.details.Price = o.HighBid
		// No reserve (Amount 0): any bid sells. Same currency, checked above and at creation.
		a.details.ReserveMet = o.HighBid.Amount >= a.details.Reserve.Amount
	}
	a.moveTo(ended{}, AuctionEnded{
		Ref: a.ref(), EndedAt: now,
		HighBidderID: a.details.BuyerID, HighBid: a.details.Price, ReserveMet: a.details.ReserveMet,
	})
	return nil
}

// --- After bidding ---

type ended struct{ refuseAll }

func (ended) Name() StateName { return StateEnded }

func (ended) settle(a *Auction, now time.Time) error {
	d := a.details
	switch {
	case d.BuyerID == "":
		a.moveTo(unsold{}, AuctionUnsold{Ref: a.ref(), At: now})
	case d.ReserveMet:
		a.moveTo(awaitingCompletion{}, AuctionWon{Ref: a.ref(), BuyerID: d.BuyerID, Amount: d.Price, At: now})
	default:
		a.moveTo(negotiation{}, ReserveNotMet{Ref: a.ref(), HighBidderID: d.BuyerID, HighBid: d.Price, At: now})
	}
	return nil
}

type awaitingCompletion struct{ refuseAll }

func (awaitingCompletion) Name() StateName { return StateAwaitingCompletion }

func (awaitingCompletion) sell(a *Auction, price money.Money, now time.Time) error {
	return sellAtAgreedPrice(a, price, now)
}

func (awaitingCompletion) backOut(a *Auction, now time.Time) error {
	a.moveTo(buyerBackedOut{}, BuyerBackedOut{Ref: a.ref(), BuyerID: a.details.BuyerID, At: now})
	return nil
}

type negotiation struct{ refuseAll }

func (negotiation) Name() StateName { return StateNegotiation }

// sell in negotiation takes the price seller and high bidder agreed on: at least the high bid.
func (negotiation) sell(a *Auction, price money.Money, now time.Time) error {
	if err := a.checkAmount(price); err != nil {
		return err
	}
	if price.Amount < a.details.Price.Amount {
		return fmt.Errorf("%w: agreed price %s is below the high bid %s", ErrInvalid, price, a.details.Price)
	}
	sellAt(a, price, now)
	return nil
}

func (negotiation) markUnsold(a *Auction, now time.Time) error { return markUnsold(a, now) }

type buyerBackedOut struct{ refuseAll }

func (buyerBackedOut) Name() StateName { return StateBuyerBackedOut }

func (buyerBackedOut) offerSecondChance(a *Auction, bidderID string, amount money.Money, now time.Time) error {
	if bidderID == "" || bidderID == a.details.BuyerID || bidderID == a.details.SellerID {
		return fmt.Errorf("%w: the offer must go to another bidder", ErrInvalid)
	}
	if err := a.checkAmount(amount); err != nil {
		return err
	}
	a.details.BuyerID = bidderID
	a.details.Price = amount
	a.moveTo(secondChanceOffer{}, SecondChanceOffered{Ref: a.ref(), BidderID: bidderID, Amount: amount, At: now})
	return nil
}

func (buyerBackedOut) markUnsold(a *Auction, now time.Time) error { return markUnsold(a, now) }

type secondChanceOffer struct{ refuseAll }

func (secondChanceOffer) Name() StateName { return StateSecondChanceOffer }

func (secondChanceOffer) sell(a *Auction, price money.Money, now time.Time) error {
	return sellAtAgreedPrice(a, price, now)
}

func (secondChanceOffer) markUnsold(a *Auction, now time.Time) error { return markUnsold(a, now) }

type unsold struct{ refuseAll }

func (unsold) Name() StateName { return StateUnsold }

func (unsold) relist(a *Auction, now time.Time) error {
	a.moveTo(relisted{}, AuctionRelisted{Ref: a.ref(), At: now})
	return nil
}

// --- Final states: refuseAll only ---

type sold struct{ refuseAll }

func (sold) Name() StateName { return StateSold }

type relisted struct{ refuseAll }

func (relisted) Name() StateName { return StateRelisted }

type cancelled struct{ refuseAll }

func (cancelled) Name() StateName { return StateCancelled }

// --- Shared by several states ---

// sellAtAgreedPrice sells at the price already agreed (the high bid or the second-chance offer).
func sellAtAgreedPrice(a *Auction, price money.Money, now time.Time) error {
	if price != a.details.Price {
		return fmt.Errorf("%w: price %s, the agreed price is %s", ErrInvalid, price, a.details.Price)
	}
	sellAt(a, price, now)
	return nil
}

func sellAt(a *Auction, price money.Money, now time.Time) {
	a.details.Price = price
	a.moveTo(sold{}, AuctionSold{Ref: a.ref(), BuyerID: a.details.BuyerID, Amount: price, SoldAt: now})
}

func markUnsold(a *Auction, now time.Time) error {
	a.moveTo(unsold{}, AuctionUnsold{Ref: a.ref(), At: now})
	return nil
}
