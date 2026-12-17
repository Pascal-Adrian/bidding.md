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
//	                    markUnsold → unsold (a moderator closes the deal)
//	negotiation         makeOffer, extend → negotiation      accept → awaitingCompletion
//	                    decline, expire, markUnsold → unsold
//	buyerBackedOut      offerSecondChance → secondChanceOffer    markUnsold → unsold
//	secondChanceOffer   accept → awaitingCompletion (below the reserve: the first of bidder
//	                      and seller to accept → secondChanceOffer, the second → awaitingCompletion)
//	                    decline, expire, markUnsold → unsold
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
	backOut(a *Auction, byModerator bool, now time.Time) error
	offerSecondChance(a *Auction, bidderID string, amount money.Money, now time.Time) error
	makeOffer(a *Auction, byID string, amount money.Money, now time.Time) error
	accept(a *Auction, userID string, now time.Time) error
	decline(a *Auction, userID string, now time.Time) error
	expire(a *Auction, now time.Time) error
	extend(a *Auction, by time.Duration, now time.Time) error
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
func (refuseAll) backOut(a *Auction, _ bool, _ time.Time) error     { return a.refuse("back out of") }
func (refuseAll) markUnsold(a *Auction, _ time.Time) error          { return a.refuse("mark unsold") }
func (refuseAll) relist(a *Auction, _ time.Time) error              { return a.refuse("relist") }
func (refuseAll) cancel(a *Auction, _ time.Time) error              { return a.refuse("cancel") }
func (refuseAll) buyNow(a *Auction, _ string, _ time.Time) error    { return a.refuse("buy now") }
func (refuseAll) bidsWithdrawn(a *Auction) error                    { return a.refuse("withdraw the bids of") }
func (refuseAll) sell(a *Auction, _ money.Money, _ time.Time) error { return a.refuse("sell") }
func (refuseAll) makeOffer(a *Auction, _ string, _ money.Money, _ time.Time) error {
	return a.refuse("make an offer on")
}
func (refuseAll) accept(a *Auction, _ string, _ time.Time) error { return a.refuse("accept a deal on") }
func (refuseAll) decline(a *Auction, _ string, _ time.Time) error {
	return a.refuse("decline a deal on")
}
func (refuseAll) expire(a *Auction, _ time.Time) error { return a.refuse("expire") }
func (refuseAll) extend(a *Auction, _ time.Duration, _ time.Time) error {
	return a.refuse("extend the negotiation of")
}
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
	price, ok := d.Terms.BuyNowPrice()
	switch {
	case !ok:
		return ErrNoBuyNow
	case d.HasBids:
		return ErrBuyNowClosed
	case !now.Before(d.EndsAt):
		return ErrBiddingClosed
	case buyerID == "" || buyerID == d.SellerID:
		return fmt.Errorf("%w: the buyer must be another user", ErrInvalid)
	}
	a.details.BuyerID = buyerID
	a.details.Price = price
	a.details.ReserveMet = true // no reserve with a buy-now price
	a.moveTo(ended{}, AuctionEnded{
		Ref: a.ref(), EndedAt: now, HighBidderID: buyerID, HighBid: price, ReserveMet: true, BoughtNow: true,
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
		met, err := a.details.Terms.ReserveMet(o.HighBid) // the listing type's rule
		if err != nil {
			return fmt.Errorf("auction: reserve: %w", err)
		}
		a.details.ReserveMet = met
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
		markUnsold(a, now, AuctionUnsold{Reason: UnsoldNoBids})
	case d.ReserveMet:
		a.moveTo(awaitingCompletion{}, AuctionWon{Ref: a.ref(), BuyerID: d.BuyerID, Amount: d.Price, At: now})
	default:
		a.details.DeadlineAt = now.Add(NegotiationWindow)
		a.moveTo(negotiation{}, ReserveNotMet{Ref: a.ref(), HighBidderID: d.BuyerID, HighBid: d.Price,
			DeadlineAt: a.details.DeadlineAt, At: now})
	}
	return nil
}

type awaitingCompletion struct{ refuseAll }

func (awaitingCompletion) Name() StateName { return StateAwaitingCompletion }

func (awaitingCompletion) sell(a *Auction, price money.Money, now time.Time) error {
	return sellAtAgreedPrice(a, price, now)
}

// markUnsold: a moderator closes a deal that fell through without anyone backing out (checkout
// cancels the order on AuctionUnsold).
func (awaitingCompletion) markUnsold(a *Auction, now time.Time) error {
	markUnsold(a, now, AuctionUnsold{Reason: UnsoldClosed, BuyerID: a.details.BuyerID, Won: true})
	return nil
}

func (awaitingCompletion) backOut(a *Auction, byModerator bool, now time.Time) error {
	a.moveTo(buyerBackedOut{}, BuyerBackedOut{Ref: a.ref(), BuyerID: a.details.BuyerID, ByModerator: byModerator, At: now})
	return nil
}

type negotiation struct{ refuseAll }

func (negotiation) Name() StateName { return StateNegotiation }

// makeOffer: the seller or the high bidder proposes a price of at least the high bid. It
// replaces the standing offer, whoever made it (a counter-offer, or a changed offer).
func (negotiation) makeOffer(a *Auction, byID string, amount money.Money, now time.Time) error {
	if err := a.checkParty(byID); err != nil {
		return err
	}
	if err := checkDeadline(a, now); err != nil {
		return err
	}
	if err := a.checkAmount(amount); err != nil {
		return err
	}
	if amount.Amount < a.details.Price.Amount {
		return fmt.Errorf("%w: offer %s is below the high bid %s", ErrInvalid, amount, a.details.Price)
	}
	a.details.Offer, a.details.OfferBy = amount, byID
	a.moveTo(negotiation{}, NegotiationOfferMade{Ref: a.ref(), HighBidderID: a.details.BuyerID, ByID: byID,
		Amount: amount, DeadlineAt: a.details.DeadlineAt, At: now})
	return nil
}

// accept: the party who didn't make the standing offer accepts it. Without an offer, the
// seller may accept the high bid itself. The deal then goes to checkout like any win.
func (negotiation) accept(a *Auction, userID string, now time.Time) error {
	d := a.details
	if err := a.checkParty(userID); err != nil {
		return err
	}
	if err := checkDeadline(a, now); err != nil {
		return err
	}
	price := d.Offer
	switch {
	case d.OfferBy == "" && userID != d.SellerID:
		return fmt.Errorf("%w: there is no offer to accept", ErrInvalid)
	case d.OfferBy == "":
		price = d.Price // the seller accepts the high bid
	case d.OfferBy == userID:
		return fmt.Errorf("%w: you can't accept your own offer", ErrInvalid)
	}
	win(a, price, now)
	return nil
}

// decline: either party walks away.
func (negotiation) decline(a *Auction, userID string, now time.Time) error {
	if err := a.checkParty(userID); err != nil {
		return err
	}
	if err := checkDeadline(a, now); err != nil {
		return err
	}
	markUnsold(a, now, AuctionUnsold{Reason: UnsoldDeclined, BuyerID: a.details.BuyerID, ByID: userID})
	return nil
}

func (negotiation) expire(a *Auction, now time.Time) error { return expire(a, now) }

// extend: a moderator gives the negotiation more time, from its current deadline or, if that
// has passed already (the scheduler hasn't closed it yet), from now.
func (negotiation) extend(a *Auction, by time.Duration, now time.Time) error {
	if by <= 0 || by > MaxNegotiationExtension {
		return fmt.Errorf("%w: extend by up to %s", ErrInvalid, MaxNegotiationExtension)
	}
	from := a.details.DeadlineAt
	if now.After(from) {
		from = now
	}
	a.details.DeadlineAt = from.Add(by)
	a.moveTo(negotiation{}, NegotiationExtended{Ref: a.ref(), DeadlineAt: a.details.DeadlineAt, At: now})
	return nil
}

// markUnsold: a moderator closes the negotiation.
func (negotiation) markUnsold(a *Auction, now time.Time) error {
	markUnsold(a, now, AuctionUnsold{Reason: UnsoldClosed, BuyerID: a.details.BuyerID})
	return nil
}

type buyerBackedOut struct{ refuseAll }

func (buyerBackedOut) Name() StateName { return StateBuyerBackedOut }

// offerSecondChance offers the car to bidderID at their bid, for SecondChanceWindow. The
// service picks the bidder (the best bid from someone who hasn't backed out of this auction).
func (buyerBackedOut) offerSecondChance(a *Auction, bidderID string, amount money.Money, now time.Time) error {
	if bidderID == "" || bidderID == a.details.BuyerID || bidderID == a.details.SellerID {
		return fmt.Errorf("%w: the offer must go to another bidder", ErrInvalid)
	}
	if err := a.checkAmount(amount); err != nil {
		return err
	}
	a.details.BuyerID = bidderID
	a.details.Price = amount
	a.details.DeadlineAt = now.Add(SecondChanceWindow)
	a.moveTo(secondChanceOffer{}, SecondChanceOffered{Ref: a.ref(), BidderID: bidderID, Amount: amount,
		SellerMustAccept: a.details.SellerMustAccept(), DeadlineAt: a.details.DeadlineAt, At: now})
	return nil
}

// markUnsold: a moderator gives up on the sale. The buyer who backed out is no longer a party, so
// the event names no buyer.
func (buyerBackedOut) markUnsold(a *Auction, now time.Time) error {
	markUnsold(a, now, AuctionUnsold{Reason: UnsoldClosed})
	return nil
}

type secondChanceOffer struct{ refuseAll }

func (secondChanceOffer) Name() StateName { return StateSecondChanceOffer }

// accept: the bidder the offer went to, at the offered price. If that price is below the
// hidden reserve (Details.SellerMustAccept), the seller must accept too: whoever accepts first
// is recorded as the standing offer (Offer, OfferBy) and the deal is won when the other one
// accepts. At or above the reserve, or without one, the seller is bound and the bidder alone
// decides.
func (secondChanceOffer) accept(a *Auction, userID string, now time.Time) error {
	d := a.details
	if err := checkSecondChanceParty(a, userID); err != nil {
		return err
	}
	if err := checkDeadline(a, now); err != nil {
		return err
	}
	if !d.SellerMustAccept() {
		if userID != d.BuyerID {
			return fmt.Errorf("%w: only the bidder accepts this offer", ErrInvalid)
		}
		win(a, d.Price, now)
		return nil
	}
	switch d.OfferBy {
	case "":
		a.details.Offer, a.details.OfferBy = d.Price, userID
		a.moveTo(secondChanceOffer{}, SecondChanceAccepted{Ref: a.ref(), BidderID: d.BuyerID, ByID: userID,
			Amount: d.Price, DeadlineAt: d.DeadlineAt, At: now})
		return nil
	case userID:
		return fmt.Errorf("%w: you have accepted already; waiting for the other party", ErrInvalid)
	}
	win(a, d.Price, now)
	return nil
}

// decline: the bidder, or the seller when the seller must accept too.
func (secondChanceOffer) decline(a *Auction, userID string, now time.Time) error {
	if err := checkSecondChanceParty(a, userID); err != nil {
		return err
	}
	if userID == a.details.SellerID && !a.details.SellerMustAccept() {
		return fmt.Errorf("%w: the offer is at or above your reserve; only the bidder can decline", ErrInvalid)
	}
	if err := checkDeadline(a, now); err != nil {
		return err
	}
	markUnsold(a, now, AuctionUnsold{Reason: UnsoldDeclined, BuyerID: a.details.BuyerID, ByID: userID})
	return nil
}

// checkSecondChanceParty: the bidder the offer went to, or the seller.
func checkSecondChanceParty(a *Auction, userID string) error {
	if err := a.checkParty(userID); err != nil {
		return fmt.Errorf("%w: the offer went to another bidder", ErrNotParty)
	}
	return nil
}

func (secondChanceOffer) expire(a *Auction, now time.Time) error { return expire(a, now) }

func (secondChanceOffer) markUnsold(a *Auction, now time.Time) error {
	markUnsold(a, now, AuctionUnsold{Reason: UnsoldClosed, BuyerID: a.details.BuyerID})
	return nil
}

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

// sellAtAgreedPrice sells at the price agreed when the deal was won.
func sellAtAgreedPrice(a *Auction, price money.Money, now time.Time) error {
	if price != a.details.Price {
		return fmt.Errorf("%w: price %s, the agreed price is %s", ErrInvalid, price, a.details.Price)
	}
	a.moveTo(sold{}, AuctionSold{Ref: a.ref(), BuyerID: a.details.BuyerID, Amount: price, SoldAt: now})
	return nil
}

// win records an agreed deal (a negotiation or a second-chance offer accepted): the buyer and
// price are set, and the deal goes to checkout (AuctionWon) like a won auction.
func win(a *Auction, price money.Money, now time.Time) {
	a.details.Price = price
	a.details.Offer, a.details.OfferBy, a.details.DeadlineAt = money.Money{}, "", time.Time{}
	a.moveTo(awaitingCompletion{}, AuctionWon{Ref: a.ref(), BuyerID: a.details.BuyerID, Amount: price, At: now})
}

// expire closes a negotiation or a second-chance offer whose deadline has passed.
func expire(a *Auction, now time.Time) error {
	if now.Before(a.details.DeadlineAt) {
		return fmt.Errorf("%w: open until %s", ErrTooEarly, a.details.DeadlineAt.Format(time.RFC3339))
	}
	markUnsold(a, now, AuctionUnsold{Reason: UnsoldExpired, BuyerID: a.details.BuyerID})
	return nil
}

// checkDeadline refuses a party's move once the deal's deadline has passed: the deal has
// lapsed, even if the scheduler hasn't moved it to Unsold yet (it expires it on its next run).
func checkDeadline(a *Auction, now time.Time) error {
	if !now.Before(a.details.DeadlineAt) {
		return fmt.Errorf("%w: it lapsed at %s", ErrDealExpired, a.details.DeadlineAt.Format(time.RFC3339))
	}
	return nil
}

// markUnsold ends the deal without a sale. The state fills in why and who (Reason, BuyerID, ByID,
// Won); the rest of the event is the same for all of them.
func markUnsold(a *Auction, now time.Time, e AuctionUnsold) {
	a.details.Offer, a.details.OfferBy, a.details.DeadlineAt = money.Money{}, "", time.Time{}
	e.Ref, e.At = a.ref(), now
	a.moveTo(unsold{}, e)
}
