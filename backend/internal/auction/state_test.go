package auction

import (
	"errors"
	"slices"
	"testing"
	"time"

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

// newDetails is a new EUR auction of seller over the test window; set Reserve or BuyNow on it.
func newDetails() Details {
	return Details{ListingID: "listing-1", SellerID: seller, Currency: money.EUR, StartsAt: startsAt, EndsAt: endsAt}
}

// buyNowPrice is the buy-now price of the buy-now test auction (€20 000).
const buyNowPrice = 2_000_000

// newAuction is the reserve auction most tests use.
func newAuction(t *testing.T) *Auction {
	t.Helper()
	d := newDetails()
	d.Reserve = eur(reserveMinor)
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
		return a.BackOut(a.Details().EndsAt)
	},
	"offerSecondChance": func(a *Auction) error {
		return a.OfferSecondChance(nextBidder, money.Money{Amount: 1_100_000, Currency: money.EUR}, a.Details().EndsAt)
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
	"offerSecondChance", "markUnsold", "relist", "cancel", "buyNow", "bidsWithdrawn"}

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
	d.BuyNow = eur(buyNowPrice)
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
		{StateNegotiation, "sell"}:                 {StateSold, "auction.sold"},
		{StateNegotiation, "markUnsold"}:           {StateUnsold, "auction.unsold"},
		{StateBuyerBackedOut, "offerSecondChance"}: {StateSecondChanceOffer, "auction.second_chance_offered"},
		{StateBuyerBackedOut, "markUnsold"}:        {StateUnsold, "auction.unsold"},
		{StateSecondChanceOffer, "sell"}:           {StateSold, "auction.sold"},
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
		reserve, buyNow int64
		starts, ends    time.Time
		wantErr         bool
	}{
		{"valid", "l", "s", money.MDL, 0, 0, startsAt, endsAt, false},
		{"with a reserve", "l", "s", money.EUR, 500_000, 0, startsAt, endsAt, false},
		{"with a buy-now price", "l", "s", money.EUR, 0, 900_000, startsAt, endsAt, false},
		{"reserve and buy-now", "l", "s", money.EUR, 500_000, 900_000, startsAt, endsAt, true},
		{"negative reserve", "l", "s", money.EUR, -1, 0, startsAt, endsAt, true},
		{"negative buy-now", "l", "s", money.EUR, 0, -1, startsAt, endsAt, true},
		{"no listing", "", "s", money.EUR, 0, 0, startsAt, endsAt, true},
		{"no seller", "l", "", money.EUR, 0, 0, startsAt, endsAt, true},
		{"unknown currency", "l", "s", "GBP", 0, 0, startsAt, endsAt, true},
		{"no start", "l", "s", money.EUR, 0, 0, time.Time{}, endsAt, true},
		{"ends at start", "l", "s", money.EUR, 0, 0, startsAt, startsAt, true},
		{"ends before start", "l", "s", money.EUR, 0, 0, endsAt, startsAt, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, err := NewScheduled(Details{
				ListingID: tt.listing, SellerID: tt.seller, Currency: tt.currency, StartsAt: tt.starts, EndsAt: tt.ends,
				Reserve: money.Money{Amount: tt.reserve, Currency: tt.currency},
				BuyNow:  money.Money{Amount: tt.buyNow, Currency: tt.currency},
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
		{"no buy-now price", func(t *testing.T) *Auction { return auctionIn(t, StateActive) }, time.Time{}, highBidder, during, ErrInvalid},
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
		{"negotiated above the high bid", StateNegotiation, eur(1_350_000), false},
		{"negotiated at the high bid", StateNegotiation, lowBid, false},
		{"negotiated below the high bid", StateNegotiation, eur(lowBid.Amount - 1), true},
		{"negotiated in another currency", StateNegotiation, money.Money{Amount: 2_000_000, Currency: money.USD}, true},
		{"second-chance offer", StateSecondChanceOffer, eur(1_100_000), false},
		{"not the offer", StateSecondChanceOffer, highBid, true},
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
