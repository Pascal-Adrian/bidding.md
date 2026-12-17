package auction

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

var (
	startsAt = time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	endsAt   = startsAt.Add(7 * 24 * time.Hour)
	highBid  = money.Money{Amount: 1_200_000, Currency: money.EUR} // €12 000, exactly the reserve
	lowBid   = money.Money{Amount: 1_150_000, Currency: money.EUR} // below the reserve
)

// reserveMinor is the test auction's hidden reserve (€12 000).
const reserveMinor = 1_200_000

const (
	seller     = "seller-1"
	highBidder = "bidder-1"
	nextBidder = "bidder-2"
)

// eur is an amount in EUR minor units.
func eur(amount int64) money.Money { return money.Money{Amount: amount, Currency: money.EUR} }

// newDetails is a new EUR auction of seller over the test window, without a reserve; set other
// Terms on it with termsOf.
func newDetails() Details {
	return Details{ListingID: "listing-1", SellerID: seller, Currency: money.EUR, StartsAt: startsAt, EndsAt: endsAt,
		Terms: termsOf(money.EUR, 0, 0)}
}

// termsOf is a listing with these prices (0 = none), made by catalog's factory like a stored one.
func termsOf(c money.Currency, reserve, buyNow int64) catalog.SaleTerms {
	typ := catalog.TypeEnglishAuction
	switch {
	case reserve > 0:
		typ = catalog.TypeReserveAuction
	case buyNow > 0:
		typ = catalog.TypeBuyItNow
	}
	l, err := catalog.NewListing(typ, catalog.Core{SellerID: seller, CategoryID: 1, Title: "Car"},
		catalog.Prices{Currency: c, Start: 1, Reserve: reserve, BuyNow: buyNow})
	if err != nil {
		panic(err)
	}
	return l
}

// buyNowPrice is the buy-now price of the buy-now test auction (€20 000).
const buyNowPrice = 2_000_000

// newAuction is the reserve auction most tests use.
func newAuction(t *testing.T) *Auction {
	t.Helper()
	d := newDetails()
	d.Terms = termsOf(money.EUR, reserveMinor, 0)
	a, err := NewScheduled(d)
	if err != nil {
		t.Fatalf("NewScheduled: %v", err)
	}
	return a
}

// ops are the operations of the lifecycle, each called with input that is valid for the states
// that allow it, so a refusal can only come from the state. Variants of end (reserve not met,
// no bids) are only used to reach states.
var ops = map[string]func(a *Auction) error{
	"start":  func(a *Auction) error { return a.Start(a.Details().StartsAt) },
	"onBid":  func(a *Auction) error { return a.OnBid(a.Details().EndsAt.Add(-time.Minute)) }, // late bid
	"end":    func(a *Auction) error { return a.End(a.Details().EndsAt, Outcome{highBidder, highBid}) },
	"settle": func(a *Auction) error { return a.Settle(a.Details().EndsAt) },
	"sell":   func(a *Auction) error { return a.Sell(a.Details().Price, a.Details().EndsAt) },
	"backOut": func(a *Auction) error {
		return a.BackOut(false, a.Details().EndsAt)
	},
	// makeOffer: the seller asks for a little more than the high bid.
	"makeOffer": func(a *Auction) error {
		return a.MakeOffer(seller, eur(a.Details().Price.Amount+10_000), a.Details().EndsAt)
	},
	// accept: in a negotiation without an offer only the seller may (the high bid); a
	// second-chance offer only by its bidder.
	"accept": func(a *Auction) error {
		who := a.Details().BuyerID
		if a.State() == StateNegotiation {
			who = seller
		}
		return a.Accept(who, a.Details().EndsAt)
	},
	"decline": func(a *Auction) error { return a.Decline(a.Details().BuyerID, a.Details().EndsAt) },
	"expire":  func(a *Auction) error { return a.Expire(a.Details().DeadlineAt) },
	"extend":  func(a *Auction) error { return a.ExtendNegotiation(24*time.Hour, a.Details().EndsAt) },
	// offerSecondChance: at the reserve, so the bidder alone decides (TestSecondChanceOffer
	// covers an offer below it).
	"offerSecondChance": func(a *Auction) error {
		return a.OfferSecondChance(nextBidder, eur(reserveMinor), a.Details().EndsAt)
	},
	"markUnsold":    func(a *Auction) error { return a.MarkUnsold(a.Details().EndsAt) },
	"buyNow":        func(a *Auction) error { return a.BuyNow(highBidder, a.Details().StartsAt.Add(time.Hour)) },
	"relist":        func(a *Auction) error { return a.Relist(a.Details().EndsAt) },
	"cancel":        func(a *Auction) error { return a.Cancel(a.Details().StartsAt) },
	"bidsWithdrawn": func(a *Auction) error { return a.OnBidsWithdrawn() },

	"endReserveNotMet": func(a *Auction) error {
		return a.End(a.Details().EndsAt, Outcome{highBidder, lowBid})
	},
	"endNoBids": func(a *Auction) error { return a.End(a.Details().EndsAt, Outcome{}) },
}

// lifecycleOps are the operations of the State interface, tried in every state.
var lifecycleOps = []string{"start", "onBid", "end", "settle", "sell", "backOut",
	"offerSecondChance", "markUnsold", "relist", "cancel", "buyNow", "bidsWithdrawn",
	"makeOffer", "accept", "decline", "expire", "extend"}

// pathTo is one way to reach each state from Scheduled.
var pathTo = map[StateName][]string{
	StateScheduled:          {},
	StateActive:             {"start"},
	StateExtended:           {"start", "onBid"},
	StateEnded:              {"start", "end"},
	StateAwaitingCompletion: {"start", "end", "settle"},
	StateNegotiation:        {"start", "endReserveNotMet", "settle"},
	StateBuyerBackedOut:     {"start", "end", "settle", "backOut"},
	StateSecondChanceOffer:  {"start", "end", "settle", "backOut", "offerSecondChance"},
	StateSold:               {"start", "end", "settle", "sell"},
	StateUnsold:             {"start", "endNoBids", "settle"},
	StateRelisted:           {"start", "endNoBids", "settle", "relist"},
	StateCancelled:          {"cancel"},
}

// auctionIn returns an auction driven to state s, with its events taken.
func auctionIn(t *testing.T, s StateName) *Auction {
	t.Helper()
	a := newAuction(t)
	for _, op := range pathTo[s] {
		if err := ops[op](a); err != nil {
			t.Fatalf("reaching %s: %s: %v", s, op, err)
		}
	}
	if a.State() != s {
		t.Fatalf("reaching %s: got %s", s, a.State())
	}
	a.TakeEvents()
	return a
}

// buyNowAuctionIn is auctionIn for an auction with a buy-now price (and no reserve).
func buyNowAuctionIn(t *testing.T, s StateName) *Auction {
	t.Helper()
	d := newDetails()
	d.Terms = termsOf(money.EUR, 0, buyNowPrice)
	a, err := NewScheduled(d)
	if err != nil {
		t.Fatalf("NewScheduled: %v", err)
	}
	for _, op := range pathTo[s] {
		if err := ops[op](a); err != nil {
			t.Fatalf("reaching %s: %s: %v", s, op, err)
		}
	}
	a.TakeEvents()
	return a
}

func eventNames(events []eventbus.Event) []string {
	names := make([]string, len(events))
	for i, e := range events {
		names[i] = e.EventName()
	}
	return names
}

// TestTransitions tries every operation in every state: the rows below are the only allowed
// transitions; every other pair must be refused with ErrInvalidTransition and change nothing.
func TestTransitions(t *testing.T) {
	type key struct {
		from StateName
		op   string
	}
	type want struct {
		to    StateName
		event string
	}
	valid := map[key]want{
		{StateScheduled, "start"}:                  {StateActive, "auction.started"},
		{StateScheduled, "cancel"}:                 {StateCancelled, "auction.cancelled"},
		{StateActive, "onBid"}:                     {StateExtended, "auction.extended"},
		{StateActive, "end"}:                       {StateEnded, "auction.ended"},
		{StateExtended, "onBid"}:                   {StateExtended, "auction.extended"},
		{StateExtended, "end"}:                     {StateEnded, "auction.ended"},
		{StateEnded, "settle"}:                     {StateAwaitingCompletion, "auction.won"},
		{StateAwaitingCompletion, "sell"}:          {StateSold, "auction.sold"},
		{StateAwaitingCompletion, "backOut"}:       {StateBuyerBackedOut, "auction.buyer_backed_out"},
		{StateAwaitingCompletion, "markUnsold"}:    {StateUnsold, "auction.unsold"},
		{StateNegotiation, "extend"}:               {StateNegotiation, "auction.negotiation_extended"},
		{StateNegotiation, "makeOffer"}:            {StateNegotiation, "auction.negotiation_offer_made"},
		{StateNegotiation, "accept"}:               {StateAwaitingCompletion, "auction.won"},
		{StateNegotiation, "decline"}:              {StateUnsold, "auction.unsold"},
		{StateNegotiation, "expire"}:               {StateUnsold, "auction.unsold"},
		{StateNegotiation, "markUnsold"}:           {StateUnsold, "auction.unsold"},
		{StateBuyerBackedOut, "offerSecondChance"}: {StateSecondChanceOffer, "auction.second_chance_offered"},
		{StateBuyerBackedOut, "markUnsold"}:        {StateUnsold, "auction.unsold"},
		{StateSecondChanceOffer, "accept"}:         {StateAwaitingCompletion, "auction.won"},
		{StateSecondChanceOffer, "decline"}:        {StateUnsold, "auction.unsold"},
		{StateSecondChanceOffer, "expire"}:         {StateUnsold, "auction.unsold"},
		{StateSecondChanceOffer, "markUnsold"}:     {StateUnsold, "auction.unsold"},
		{StateUnsold, "relist"}:                    {StateRelisted, "auction.relisted"},
		{StateActive, "buyNow"}:                    {StateEnded, "auction.ended"},
		{StateActive, "bidsWithdrawn"}:             {StateActive, ""}, // no state change, no event
	}

	for from := range pathTo {
		for _, op := range lifecycleOps {
			t.Run(string(from)+"/"+op, func(t *testing.T) {
				a := auctionIn(t, from)
				if op == "buyNow" && from == StateActive {
					// The reserve fixture has no buy-now price; every other state refuses
					// buyNow before looking at prices, so it only matters here.
					a = buyNowAuctionIn(t, StateActive)
				}
				before := a.Details()
				err := ops[op](a)
				events := eventNames(a.TakeEvents())

				w, ok := valid[key{from, op}]
				if !ok {
					if !errors.Is(err, ErrInvalidTransition) {
						t.Fatalf("err = %v, want ErrInvalidTransition", err)
					}
					if a.State() != from || a.Details() != before || len(events) != 0 {
						t.Fatalf("refused call changed the auction: %s, %+v, events %v", a.State(), a.Details(), events)
					}
					return
				}
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				if a.State() != w.to {
					t.Errorf("state = %s, want %s", a.State(), w.to)
				}
				if wantEvents := slices.DeleteFunc([]string{w.event}, func(e string) bool { return e == "" }); !slices.Equal(events, wantEvents) {
					t.Errorf("events = %v, want %v", events, wantEvents)
				}
			})
		}
	}
}

func TestNewScheduled(t *testing.T) {
	tests := []struct {
		name            string
		listing, seller string
		currency        money.Currency
		terms           catalog.SaleTerms
		starts, ends    time.Time
		wantErr         bool
	}{
		{"valid", "l", "s", money.MDL, termsOf(money.MDL, 0, 0), startsAt, endsAt, false},
		{"with a reserve", "l", "s", money.EUR, termsOf(money.EUR, 500_000, 0), startsAt, endsAt, false},
		{"with a buy-now price", "l", "s", money.EUR, termsOf(money.EUR, 0, 900_000), startsAt, endsAt, false},
		{"no terms", "l", "s", money.EUR, nil, startsAt, endsAt, true},
		{"terms in another currency", "l", "s", money.EUR, termsOf(money.USD, 500_000, 0), startsAt, endsAt, true},
		{"no listing", "", "s", money.EUR, termsOf(money.EUR, 0, 0), startsAt, endsAt, true},
		{"no seller", "l", "", money.EUR, termsOf(money.EUR, 0, 0), startsAt, endsAt, true},
		{"unknown currency", "l", "s", "GBP", termsOf(money.EUR, 0, 0), startsAt, endsAt, true},
		{"no start", "l", "s", money.EUR, termsOf(money.EUR, 0, 0), time.Time{}, endsAt, true},
		{"ends at start", "l", "s", money.EUR, termsOf(money.EUR, 0, 0), startsAt, startsAt, true},
		{"ends before start", "l", "s", money.EUR, termsOf(money.EUR, 0, 0), endsAt, startsAt, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, err := NewScheduled(Details{
				ListingID: tt.listing, SellerID: tt.seller, Currency: tt.currency, StartsAt: tt.starts, EndsAt: tt.ends,
				Terms: tt.terms,
			})
			if tt.wantErr {
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("err = %v, want ErrInvalid", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if a.State() != StateScheduled {
				t.Errorf("state = %s, want scheduled", a.State())
			}
		})
	}
}

// TestNoReserveAlwaysSells: without a reserve any winning bid is a sale (seller must sell).
func TestNoReserveAlwaysSells(t *testing.T) {
	a, err := NewScheduled(newDetails())
	if err != nil {
		t.Fatal(err)
	}
	smallest := money.Money{Amount: 1, Currency: money.EUR}
	if err := a.Start(startsAt); err != nil {
		t.Fatal(err)
	}
	if err := a.End(endsAt, Outcome{highBidder, smallest}); err != nil {
		t.Fatal(err)
	}
	if !a.Details().ReserveMet {
		t.Fatal("ReserveMet = false without a reserve")
	}
	if err := a.Settle(endsAt); err != nil || a.State() != StateAwaitingCompletion {
		t.Errorf("Settle: %v, state %s; want awaiting_completion", err, a.State())
	}
}

// TestNewScheduledHasNoOutcome: a new auction can't start with a buyer or bids.
func TestNewScheduledHasNoOutcome(t *testing.T) {
	d := newDetails()
	d.HasBids = true
	if _, err := NewScheduled(d); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}

// TestBuyNow: before the first bid a buyer can end the auction at the buy-now price; the first
// bid (early or late) takes the option away.
func TestBuyNow(t *testing.T) {
	during := startsAt.Add(time.Hour)
	tests := []struct {
		name    string
		auction func(t *testing.T) *Auction
		bidAt   time.Time // zero = no bid before buying
		buyer   string
		at      time.Time
		wantErr error
	}{
		{"no bids yet", buyNowFixture, time.Time{}, highBidder, during, nil},
		{"one second before the end", buyNowFixture, time.Time{}, highBidder, endsAt.Add(-time.Second), nil},
		{"after an early bid", buyNowFixture, during, highBidder, during.Add(time.Minute), ErrBuyNowClosed},
		{"at the end", buyNowFixture, time.Time{}, highBidder, endsAt, ErrBiddingClosed},
		{"the seller", buyNowFixture, time.Time{}, seller, during, ErrInvalid},
		{"no buyer", buyNowFixture, time.Time{}, "", during, ErrInvalid},
		{"no buy-now price", func(t *testing.T) *Auction { return auctionIn(t, StateActive) }, time.Time{}, highBidder, during, ErrNoBuyNow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := tt.auction(t)
			if !tt.bidAt.IsZero() {
				if err := a.OnBid(tt.bidAt); err != nil || !a.Details().HasBids {
					t.Fatalf("OnBid: %v, HasBids %t", err, a.Details().HasBids)
				}
			}
			before := a.Details()
			err := a.BuyNow(tt.buyer, tt.at)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) || a.State() != StateActive || a.Details() != before {
					t.Fatalf("err = %v, state %s; want %v and nothing changed", err, a.State(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("BuyNow: %v", err)
			}
			ended, ok := a.TakeEvents()[0].(AuctionEnded)
			if !ok || !ended.BoughtNow || ended.HighBidderID != tt.buyer || ended.HighBid != eur(buyNowPrice) || !ended.EndedAt.Equal(tt.at) {
				t.Errorf("event = %+v, want AuctionEnded bought now by %s at %s", ended, tt.buyer, tt.at)
			}
			if err := a.Settle(tt.at); err != nil || a.State() != StateAwaitingCompletion {
				t.Fatalf("Settle: %v, state %s; want awaiting_completion", err, a.State())
			}
			if d := a.Details(); d.BuyerID != tt.buyer || d.Price != eur(buyNowPrice) {
				t.Errorf("buyer %s price %v, want %s at the buy-now price", d.BuyerID, d.Price, tt.buyer)
			}
		})
	}
}

func buyNowFixture(t *testing.T) *Auction { return buyNowAuctionIn(t, StateActive) }

// TestRestore: a stored auction comes back in its state, without events; bad rows are refused.
func TestRestore(t *testing.T) {
	d := auctionIn(t, StateExtended).Details()
	d.ID = "auction-1"
	a, err := Restore(d, StateExtended)
	if err != nil || a.State() != StateExtended || a.Details() != d || len(a.TakeEvents()) != 0 {
		t.Fatalf("Restore = %v, %v; want the same extended auction, no events", a, err)
	}
	if _, err := Restore(d, "paused"); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown state error = %v, want ErrInvalid", err)
	}
	d.ID = ""
	if _, err := Restore(d, StateActive); !errors.Is(err, ErrInvalid) {
		t.Errorf("no ID error = %v, want ErrInvalid", err)
	}
}

func TestStartTooEarly(t *testing.T) {
	a := newAuction(t)
	if err := a.Start(startsAt.Add(-time.Second)); !errors.Is(err, ErrTooEarly) {
		t.Fatalf("err = %v, want ErrTooEarly", err)
	}
	if a.State() != StateScheduled {
		t.Errorf("state = %s, want scheduled", a.State())
	}
}

// TestOnBidAntiSniping: a bid in the last 2 minutes moves the end by 2 minutes, again and again.
func TestOnBidAntiSniping(t *testing.T) {
	tests := []struct {
		name      string
		from      StateName
		before    time.Duration // how long before the current end the bid comes
		wantState StateName
		wantEnd   time.Duration // the end after the bid, relative to endsAt
		wantErr   error
	}{
		{"early bid changes nothing", StateActive, 3 * time.Minute, StateActive, 0, nil},
		{"exactly 2 minutes left", StateActive, 2 * time.Minute, StateExtended, 2 * time.Minute, nil},
		{"last second", StateActive, time.Second, StateExtended, 2 * time.Minute, nil},
		{"at the end", StateActive, 0, StateActive, 0, ErrBiddingClosed},
		{"after the end", StateActive, -time.Second, StateActive, 0, ErrBiddingClosed},
		// Extended reached with a bid 1 min before endsAt: the end is now endsAt + 2 min.
		{"late bid extends again", StateExtended, 30 * time.Second, StateExtended, 4 * time.Minute, nil},
		{"early bid while extended", StateExtended, 3 * time.Minute, StateExtended, 2 * time.Minute, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := auctionIn(t, tt.from)
			err := a.OnBid(a.Details().EndsAt.Add(-tt.before))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if a.State() != tt.wantState {
				t.Errorf("state = %s, want %s", a.State(), tt.wantState)
			}
			if got := a.Details().EndsAt; !got.Equal(endsAt.Add(tt.wantEnd)) {
				t.Errorf("EndsAt = %s, want endsAt + %s", got, tt.wantEnd)
			}
		})
	}
}

// TestEndAndSettle: the three ways out of Ended, and refused ends.
func TestEndAndSettle(t *testing.T) {
	tests := []struct {
		name        string
		at          time.Time
		outcome     Outcome
		wantErr     error
		wantSettled StateName
		wantEvent   string
	}{
		{"bid at the reserve", endsAt, Outcome{highBidder, highBid}, nil, StateAwaitingCompletion, "auction.won"},
		{"bid above the reserve", endsAt, Outcome{highBidder, money.Money{Amount: 1_500_000, Currency: money.EUR}}, nil, StateAwaitingCompletion, "auction.won"},
		{"reserve not met", endsAt, Outcome{highBidder, lowBid}, nil, StateNegotiation, "auction.reserve_not_met"},
		{"no bids", endsAt.Add(time.Minute), Outcome{}, nil, StateUnsold, "auction.unsold"},
		{"too early", endsAt.Add(-time.Second), Outcome{}, ErrTooEarly, "", ""},
		{"bid in another currency", endsAt, Outcome{highBidder, money.Money{Amount: 1, Currency: money.USD}}, ErrInvalid, "", ""},
		{"zero bid", endsAt, Outcome{highBidder, money.Money{Currency: money.EUR}}, ErrInvalid, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := auctionIn(t, StateActive)
			err := a.End(tt.at, tt.outcome)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) || a.State() != StateActive {
					t.Fatalf("err = %v, state %s; want %v and still active", err, a.State(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("End: %v", err)
			}
			if d := a.Details(); d.BuyerID != tt.outcome.HighBidderID || d.Price != tt.outcome.HighBid {
				t.Errorf("buyer %q price %v, want the outcome's", d.BuyerID, d.Price)
			}
			if err := a.Settle(tt.at); err != nil {
				t.Fatalf("Settle: %v", err)
			}
			if a.State() != tt.wantSettled {
				t.Errorf("state = %s, want %s", a.State(), tt.wantSettled)
			}
			if got := eventNames(a.TakeEvents()); !slices.Equal(got, []string{"auction.ended", tt.wantEvent}) {
				t.Errorf("events = %v", got)
			}
		})
	}
}

func TestSellPrice(t *testing.T) {
	tests := []struct {
		name    string
		from    StateName
		price   money.Money
		wantErr bool
	}{
		{"winning bid", StateAwaitingCompletion, highBid, false},
		{"not the winning bid", StateAwaitingCompletion, eur(highBid.Amount - 1), true},
		{"another currency", StateAwaitingCompletion, money.Money{Amount: highBid.Amount, Currency: money.USD}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := auctionIn(t, tt.from)
			err := a.Sell(tt.price, endsAt)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalid) || a.State() != tt.from {
					t.Fatalf("err = %v, state %s; want ErrInvalid and still %s", err, a.State(), tt.from)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if a.State() != StateSold || a.Details().Price != tt.price {
				t.Errorf("state %s price %v, want sold at %v", a.State(), a.Details().Price, tt.price)
			}
		})
	}
}

func TestOfferSecondChance(t *testing.T) {
	offer := money.Money{Amount: 1_100_000, Currency: money.EUR}
	tests := []struct {
		name    string
		bidder  string
		amount  money.Money
		wantErr bool
	}{
		{"next bidder", nextBidder, offer, false},
		{"the buyer who backed out", highBidder, offer, true},
		{"the seller", seller, offer, true},
		{"nobody", "", offer, true},
		{"another currency", nextBidder, money.Money{Amount: 1, Currency: money.MDL}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := auctionIn(t, StateBuyerBackedOut)
			err := a.OfferSecondChance(tt.bidder, tt.amount, endsAt)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalid) || a.State() != StateBuyerBackedOut || a.Details().BuyerID != highBidder {
					t.Fatalf("err = %v, state %s; want ErrInvalid and nothing changed", err, a.State())
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if d := a.Details(); d.BuyerID != tt.bidder || d.Price != tt.amount {
				t.Errorf("buyer %q price %v, want the offer", d.BuyerID, d.Price)
			}
		})
	}
}

// TestBidsWithdrawnReopensBuyNow: a bid closes buy-now; when every bid is retracted
// (OnBidsWithdrawn), buy-now is available again, so bidding and retracting can't switch it off.
func TestBidsWithdrawnReopensBuyNow(t *testing.T) {
	a := buyNowAuctionIn(t, StateActive)
	if err := a.OnBid(a.Details().StartsAt.Add(time.Hour)); err != nil { // an early bid: no extension
		t.Fatal(err)
	}
	if err := a.BuyNow(highBidder, a.Details().StartsAt.Add(2*time.Hour)); !errors.Is(err, ErrBuyNowClosed) {
		t.Fatalf("buy-now with a bid: err = %v, want ErrBuyNowClosed", err)
	}
	if err := a.OnBidsWithdrawn(); err != nil {
		t.Fatalf("OnBidsWithdrawn: %v", err)
	}
	if a.Details().HasBids || a.State() != StateActive || len(a.TakeEvents()) != 0 {
		t.Fatalf("after withdrawal: HasBids %t, state %s; want no bids, still active, no events", a.Details().HasBids, a.State())
	}
	if err := a.BuyNow(highBidder, a.Details().StartsAt.Add(2*time.Hour)); err != nil {
		t.Errorf("buy-now after the bids were withdrawn: %v", err)
	}
}

// TestNegotiation: offers both ways between the seller and the high bidder (high bid €11 500,
// reserve €12 000). Accepting sends the deal to checkout (AwaitingCompletion, AuctionWon);
// declining ends it unsold. A refused step changes nothing.
func TestNegotiation(t *testing.T) {
	type step struct {
		op, by  string
		amount  money.Money
		wantErr error
	}
	offer := func(by string, amount int64, err error) step { return step{"offer", by, eur(amount), err} }
	accept := func(by string, err error) step { return step{"accept", by, money.Money{}, err} }
	decline := func(by string, err error) step { return step{"decline", by, money.Money{}, err} }
	tests := []struct {
		name      string
		steps     []step
		wantState StateName
		wantPrice int64 // after accepting
	}{
		{"seller accepts the high bid", []step{accept(seller, nil)}, StateAwaitingCompletion, lowBid.Amount},
		{"high bidder can't accept without an offer", []step{accept(highBidder, ErrInvalid)}, StateNegotiation, 0},
		{"bidder offers, seller accepts", []step{offer(highBidder, 1_180_000, nil), accept(seller, nil)}, StateAwaitingCompletion, 1_180_000},
		{"seller asks, bidder accepts", []step{offer(seller, 1_200_000, nil), accept(highBidder, nil)}, StateAwaitingCompletion, 1_200_000},
		{"a counter-offer replaces the offer", []step{offer(highBidder, 1_160_000, nil), offer(seller, 1_190_000, nil),
			accept(seller, ErrInvalid), accept(highBidder, nil)}, StateAwaitingCompletion, 1_190_000},
		{"own offer can't be accepted", []step{offer(highBidder, 1_160_000, nil), accept(highBidder, ErrInvalid)}, StateNegotiation, 0},
		{"offer below the high bid", []step{offer(highBidder, lowBid.Amount-1, ErrInvalid)}, StateNegotiation, 0},
		{"offer at the high bid", []step{offer(seller, lowBid.Amount, nil)}, StateNegotiation, 0},
		{"offer in another currency", []step{{"offer", seller, money.Money{Amount: 1_200_000, Currency: money.USD}, ErrInvalid}}, StateNegotiation, 0},
		{"another bidder can't offer", []step{offer(nextBidder, 1_300_000, ErrNotParty)}, StateNegotiation, 0},
		{"another bidder can't accept", []step{offer(seller, 1_200_000, nil), accept(nextBidder, ErrNotParty)}, StateNegotiation, 0},
		{"bidder declines", []step{decline(highBidder, nil)}, StateUnsold, 0},
		{"seller declines an offer", []step{offer(highBidder, 1_160_000, nil), decline(seller, nil)}, StateUnsold, 0},
		{"another bidder can't decline", []step{decline(nextBidder, ErrNotParty)}, StateNegotiation, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := auctionIn(t, StateNegotiation)
			for i, st := range tt.steps {
				before, state := a.Details(), a.State()
				var err error
				switch st.op {
				case "offer":
					err = a.MakeOffer(st.by, st.amount, endsAt.Add(time.Hour))
				case "accept":
					err = a.Accept(st.by, endsAt.Add(2*time.Hour))
				case "decline":
					err = a.Decline(st.by, endsAt.Add(2*time.Hour))
				}
				if !errors.Is(err, st.wantErr) {
					t.Fatalf("step %d (%s by %s): err = %v, want %v", i, st.op, st.by, err, st.wantErr)
				}
				if err != nil && (a.Details() != before || a.State() != state) {
					t.Fatalf("step %d: a refused step changed the auction", i)
				}
			}
			if a.State() != tt.wantState {
				t.Fatalf("state = %s, want %s", a.State(), tt.wantState)
			}
			events := a.TakeEvents()
			if tt.wantState == StateNegotiation {
				return
			}
			last := events[len(events)-1] // the step that decided
			d := a.Details()
			switch tt.wantState {
			case StateAwaitingCompletion:
				won, ok := last.(AuctionWon)
				if !ok || won.BuyerID != highBidder || won.Amount != eur(tt.wantPrice) || d.Price != eur(tt.wantPrice) {
					t.Errorf("event %+v, price %v; want AuctionWon to %s at %d", last, d.Price, highBidder, tt.wantPrice)
				}
				if d.OfferBy != "" || !d.DeadlineAt.IsZero() {
					t.Errorf("offer %q / deadline %s left after accepting", d.OfferBy, d.DeadlineAt)
				}
			case StateUnsold:
				unsold, ok := last.(AuctionUnsold)
				if !ok || unsold.Reason != UnsoldDeclined || unsold.ByID != tt.steps[len(tt.steps)-1].by {
					t.Errorf("event %+v, want AuctionUnsold declined by the last caller", last)
				}
			}
		})
	}
}

// TestMarkUnsoldNamesTheBuyer: a closed deal's event names the other party, so they can be told:
// as the buyer if they had won, and nobody once the buyer had backed out.
func TestMarkUnsoldNamesTheBuyer(t *testing.T) {
	tests := []struct {
		state StateName
		buyer string
		won   bool
	}{
		{StateAwaitingCompletion, highBidder, true},
		{StateNegotiation, highBidder, false},
		{StateBuyerBackedOut, "", false},
		{StateSecondChanceOffer, nextBidder, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.state), func(t *testing.T) {
			a := auctionIn(t, tt.state)
			now := endsAt.Add(6 * time.Hour)
			if err := a.MarkUnsold(now); err != nil {
				t.Fatal(err)
			}
			want := AuctionUnsold{Ref: a.ref(), Reason: UnsoldClosed, BuyerID: tt.buyer, Won: tt.won, At: now}
			if got := a.TakeEvents()[0]; got != want {
				t.Errorf("event %+v, want %+v", got, want)
			}
		})
	}
}

// TestDealDeadlines: a negotiation is open for 72 h after the end, a second-chance offer for
// 48 h after it was sent; before that Expire is refused, from then on it is unsold.
func TestDealDeadlines(t *testing.T) {
	offeredAt := endsAt.Add(5 * time.Hour)
	tests := []struct {
		name  string
		setup func(t *testing.T) *Auction
		want  time.Time
	}{
		{"negotiation", func(t *testing.T) *Auction { return auctionIn(t, StateNegotiation) }, endsAt.Add(NegotiationWindow)},
		{"second-chance offer", func(t *testing.T) *Auction {
			a := auctionIn(t, StateBuyerBackedOut)
			if err := a.OfferSecondChance(nextBidder, eur(1_100_000), offeredAt); err != nil {
				t.Fatal(err)
			}
			a.TakeEvents()
			return a
		}, offeredAt.Add(SecondChanceWindow)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := tt.setup(t)
			state := a.State()
			if got := a.Details().DeadlineAt; !got.Equal(tt.want) {
				t.Fatalf("DeadlineAt = %s, want %s", got, tt.want)
			}
			if err := a.Expire(tt.want.Add(-time.Second)); !errors.Is(err, ErrTooEarly) || a.State() != state {
				t.Fatalf("Expire early: %v, state %s; want ErrTooEarly", err, a.State())
			}
			if err := a.Expire(tt.want); err != nil || a.State() != StateUnsold {
				t.Fatalf("Expire: %v, state %s; want unsold", err, a.State())
			}
			if u, ok := a.TakeEvents()[0].(AuctionUnsold); !ok || u.Reason != UnsoldExpired || !a.Details().DeadlineAt.IsZero() {
				t.Errorf("event %+v, deadline %s; want AuctionUnsold expired, no deadline", u, a.Details().DeadlineAt)
			}
		})
	}
}

// TestExtendNegotiation: a moderator moves the deadline later (from the current deadline, so
// two extensions add up); the old deadline no longer expires it; bad durations are refused.
func TestExtendNegotiation(t *testing.T) {
	a := auctionIn(t, StateNegotiation)
	first := a.Details().DeadlineAt
	at := endsAt.Add(time.Hour)
	for _, by := range []time.Duration{0, -time.Hour, MaxNegotiationExtension + time.Second} {
		if err := a.ExtendNegotiation(by, at); !errors.Is(err, ErrInvalid) || !a.Details().DeadlineAt.Equal(first) {
			t.Errorf("extend by %s: %v, deadline %s", by, err, a.Details().DeadlineAt)
		}
	}
	for range 2 {
		if err := a.ExtendNegotiation(24*time.Hour, at); err != nil {
			t.Fatal(err)
		}
	}
	want := first.Add(48 * time.Hour)
	e, ok := a.TakeEvents()[1].(NegotiationExtended)
	if !ok || !e.DeadlineAt.Equal(want) || !a.Details().DeadlineAt.Equal(want) || a.State() != StateNegotiation {
		t.Fatalf("after two extensions: %+v, deadline %s", e, a.Details().DeadlineAt)
	}
	if err := a.Expire(first); !errors.Is(err, ErrTooEarly) {
		t.Errorf("expire at the old deadline: %v, want ErrTooEarly", err)
	}
}

// TestSecondChanceOffer: at or above the reserve only the next bidder answers it (the seller
// is bound); accepting goes to checkout at the offered price, and that buyer can back out in
// turn.
func TestSecondChanceOffer(t *testing.T) {
	offered := func(t *testing.T, amount int64) *Auction {
		a := auctionIn(t, StateBuyerBackedOut)
		if err := a.OfferSecondChance(nextBidder, eur(amount), endsAt); err != nil {
			t.Fatal(err)
		}
		if e, ok := a.TakeEvents()[0].(SecondChanceOffered); !ok || e.SellerMustAccept != (amount < reserveMinor) {
			t.Fatalf("event %+v, want SellerMustAccept = %v", e, amount < reserveMinor)
		}
		return a
	}

	a := offered(t, reserveMinor)
	if err := a.Accept(highBidder, endsAt); !errors.Is(err, ErrNotParty) {
		t.Errorf("accept by the old buyer: %v, want ErrNotParty", err)
	}
	if err := a.Decline(highBidder, endsAt); !errors.Is(err, ErrNotParty) {
		t.Errorf("decline by the old buyer: %v, want ErrNotParty", err)
	}
	if err := a.Accept(seller, endsAt); !errors.Is(err, ErrInvalid) {
		t.Errorf("accept by the seller at the reserve: %v, want ErrInvalid", err)
	}
	if err := a.Decline(seller, endsAt); !errors.Is(err, ErrInvalid) {
		t.Errorf("decline by the seller at the reserve: %v, want ErrInvalid", err)
	}
	if err := a.Accept(nextBidder, endsAt); err != nil || a.State() != StateAwaitingCompletion {
		t.Fatalf("accept: %v, state %s", err, a.State())
	}
	if won, ok := a.TakeEvents()[0].(AuctionWon); !ok || won.BuyerID != nextBidder || won.Amount != eur(reserveMinor) {
		t.Errorf("event %+v, want AuctionWon to the next bidder at the offer", won)
	}
	if err := a.BackOut(true, endsAt); err != nil || a.State() != StateBuyerBackedOut {
		t.Fatalf("second buyer backs out: %v, state %s", err, a.State())
	}
	if b, ok := a.TakeEvents()[0].(BuyerBackedOut); !ok || b.BuyerID != nextBidder || !b.ByModerator {
		t.Errorf("event %+v, want BuyerBackedOut of the next bidder by a moderator", b)
	}

	a = offered(t, reserveMinor)
	if err := a.Decline(nextBidder, endsAt); err != nil || a.State() != StateUnsold {
		t.Fatalf("decline: %v, state %s", err, a.State())
	}
}

// TestSecondChanceBelowReserve: an offer below the hidden reserve needs both the bidder and
// the seller, in either order; either of them may decline it.
func TestSecondChanceBelowReserve(t *testing.T) {
	const below = reserveMinor - 100_000
	offered := func(t *testing.T) *Auction {
		a := auctionIn(t, StateBuyerBackedOut)
		if err := a.OfferSecondChance(nextBidder, eur(below), endsAt); err != nil {
			t.Fatal(err)
		}
		a.TakeEvents()
		return a
	}
	for _, order := range [][2]string{{nextBidder, seller}, {seller, nextBidder}} {
		first, second := order[0], order[1]
		t.Run(first+" first", func(t *testing.T) {
			a := offered(t)
			if err := a.Accept(first, endsAt); err != nil || a.State() != StateSecondChanceOffer {
				t.Fatalf("first accept: %v, state %s", err, a.State())
			}
			e, ok := a.TakeEvents()[0].(SecondChanceAccepted)
			if !ok || e.ByID != first || e.BidderID != nextBidder || e.Amount != eur(below) {
				t.Errorf("event %+v, want SecondChanceAccepted by %s", e, first)
			}
			if d := a.Details(); d.OfferBy != first || d.Offer != eur(below) {
				t.Errorf("standing acceptance %s by %q", d.Offer, d.OfferBy)
			}
			if err := a.Accept(first, endsAt); !errors.Is(err, ErrInvalid) {
				t.Errorf("accept twice: %v, want ErrInvalid", err)
			}
			if err := a.Accept(second, endsAt); err != nil || a.State() != StateAwaitingCompletion {
				t.Fatalf("second accept: %v, state %s", err, a.State())
			}
			won, ok := a.TakeEvents()[0].(AuctionWon)
			if !ok || won.BuyerID != nextBidder || won.Amount != eur(below) || a.Details().OfferBy != "" {
				t.Errorf("event %+v, offer by %q; want AuctionWon to the next bidder", won, a.Details().OfferBy)
			}
		})
	}
	a := offered(t)
	if err := a.Decline(seller, endsAt); err != nil || a.State() != StateUnsold {
		t.Fatalf("seller declines: %v, state %s", err, a.State())
	}
	if u, ok := a.TakeEvents()[0].(AuctionUnsold); !ok || u.Reason != UnsoldDeclined || u.ByID != seller {
		t.Errorf("event %+v, want AuctionUnsold declined by the seller", u)
	}
}

// TestDealDeadline: once a negotiation's or second-chance offer's deadline has passed, the
// parties can no longer act (ErrDealExpired) even if the scheduler hasn't expired it yet.
func TestDealDeadline(t *testing.T) {
	negotiation := func(t *testing.T) *Auction { return auctionIn(t, StateNegotiation) }
	secondChance := func(t *testing.T) *Auction { return auctionIn(t, StateSecondChanceOffer) }
	tests := []struct {
		name  string
		reach func(t *testing.T) *Auction
		op    func(a *Auction, at time.Time) error
	}{
		{"negotiation offer", negotiation, func(a *Auction, at time.Time) error {
			return a.MakeOffer(highBidder, eur(a.Details().Price.Amount+10_000), at)
		}},
		{"negotiation accept", negotiation, func(a *Auction, at time.Time) error { return a.Accept(seller, at) }},
		{"negotiation decline", negotiation, func(a *Auction, at time.Time) error { return a.Decline(highBidder, at) }},
		{"second chance accept", secondChance, func(a *Auction, at time.Time) error { return a.Accept(nextBidder, at) }},
		{"second chance decline", secondChance, func(a *Auction, at time.Time) error { return a.Decline(nextBidder, at) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := tt.reach(t)
			deadline := a.Details().DeadlineAt
			before := a.State()
			if err := tt.op(a, deadline); !errors.Is(err, ErrDealExpired) || a.State() != before {
				t.Fatalf("at the deadline: %v, state %s; want ErrDealExpired, %s", err, a.State(), before)
			}
			if err := tt.op(a, deadline.Add(-time.Second)); err != nil {
				t.Errorf("a second before: %v", err)
			}
		})
	}
}

// TestExtendAfterDeadline: extending a negotiation whose deadline has already passed counts
// from now, so the moderator's extra time is real.
func TestExtendAfterDeadline(t *testing.T) {
	a := auctionIn(t, StateNegotiation)
	now := a.Details().DeadlineAt.Add(5 * time.Hour)
	if err := a.ExtendNegotiation(2*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	if want := now.Add(2 * time.Hour); !a.Details().DeadlineAt.Equal(want) {
		t.Errorf("deadline %s, want %s", a.Details().DeadlineAt, want)
	}
	if err := a.Accept(seller, now); err != nil {
		t.Errorf("accept after the extension: %v", err)
	}
}
