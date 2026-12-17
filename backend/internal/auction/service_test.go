package auction

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/uow"
)

// These tests need Postgres (DATABASE_URL) and are skipped without it.

type recordingBus struct {
	mu     sync.Mutex
	events []eventbus.Event
}

func (b *recordingBus) Publish(_ context.Context, e eventbus.Event) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, e)
	return nil
}

func (b *recordingBus) take() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	names := eventNames(b.events)
	b.events = nil
	return names
}

// fixedBid is an Outcomes that reports one high bid and one next bid, as bidding does; it
// keeps the exclude list of the last NextBid call.
type fixedBid struct {
	o, next Outcome
	exclude *[]string
}

func (f fixedBid) HighBid(context.Context, uow.Tx, string) (Outcome, error) { return f.o, nil }
func (f fixedBid) NextBid(_ context.Context, _ uow.Tx, _ string, exclude []string) (Outcome, error) {
	if f.exclude != nil {
		*f.exclude = exclude
	}
	return f.next, nil
}

func databaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres test")
	}
	return url
}

// newTestTx returns a transaction that is rolled back when the test ends.
func newTestTx(t *testing.T) pgx.Tx {
	t.Helper()
	url := databaseURL(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback(ctx)
		_ = conn.Close(ctx)
	})
	return tx
}

// seeded are the rows an auction needs: a seller, a bidder and an approved reserve auction
// listing (reserve €10 000).
type seeded struct{ sellerID, bidderID, listingID string }

const seededReserve = 1_000_000

func seed(t *testing.T, db dbgen.DBTX) seeded {
	t.Helper()
	ctx := context.Background()
	tag := strings.ToLower(rand.Text()) // unique emails, also for committed rows
	var s seeded
	for _, u := range []struct {
		id    *string
		email string
	}{{&s.sellerID, "seller-" + tag}, {&s.bidderID, "bidder-" + tag}} {
		if err := db.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`,
			u.email+"@example.md").Scan(u.id); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	err := db.QueryRow(ctx, `INSERT INTO listings (seller_id, category_id, type, title, currency,
			start_price_minor, reserve_minor, price_eur_minor, status)
		VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'), 'reserve_auction', '2018 Skoda Octavia',
			'EUR', 500000, $2, 500000, 'approved')
		RETURNING id::text`, s.sellerID, seededReserve).Scan(&s.listingID)
	if err != nil {
		t.Fatalf("insert listing: %v", err)
	}
	return s
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestListingApprovedCreatesAuction: approval creates one scheduled auction with the confirmed
// window and the listing's hidden reserve; a repeated event creates nothing, and an event
// without a window (a publisher bug: every approved listing has one) is refused.
func TestListingApprovedCreatesAuction(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	s := seed(t, tx)
	repo := NewPostgresRepository(tx)
	svc := NewService(repo, NoBids{}, &recordingBus{}, discardLogger())

	starts := time.Date(2027, 1, 10, 16, 0, 0, 0, time.UTC)
	e := catalog.ListingApproved{ListingID: s.listingID, SellerID: s.sellerID,
		AuctionStartsAt: starts, AuctionEndsAt: starts.Add(7 * 24 * time.Hour)}
	for range 2 {
		if err := svc.onListingApproved(ctx, e); err != nil {
			t.Fatalf("onListingApproved: %v", err)
		}
	}
	a, err := repo.ByListing(ctx, s.listingID)
	if err != nil {
		t.Fatalf("ByListing: %v", err)
	}
	d := a.Details()
	if a.State() != StateScheduled || !d.StartsAt.Equal(e.AuctionStartsAt) || !d.EndsAt.Equal(e.AuctionEndsAt) {
		t.Errorf("auction %s %s–%s, want scheduled with the event's window", a.State(), d.StartsAt, d.EndsAt)
	}
	if d.SellerID != s.sellerID {
		t.Errorf("seller %s, want the listing's", d.SellerID)
	}
	for bid, want := range map[int64]bool{seededReserve - 1: false, seededReserve: true} {
		if met, err := d.Terms.ReserveMet(eur(bid)); err != nil || met != want {
			t.Errorf("ReserveMet(%d) = %t, %v; want %t (the listing's reserve)", bid, met, err, want)
		}
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM auctions WHERE listing_id = $1`, s.listingID).Scan(&n); err != nil || n != 1 {
		t.Errorf("auctions for the listing = %d (%v), want 1", n, err)
	}

	// No window: refused, nothing created.
	if err := svc.onListingApproved(ctx, catalog.ListingApproved{ListingID: s.listingID}); !errors.Is(err, ErrInvalid) {
		t.Errorf("event without a window: err = %v, want ErrInvalid", err)
	}
}

// TestServiceLifecycle drives one auction through Advance and AcceptBid with a settable clock:
// start, a late bid that extends, a timer firing at the old end, the end below the reserve.
func TestServiceLifecycle(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	s := seed(t, tx)
	repo := NewPostgresRepository(tx)
	bus := &recordingBus{}
	bid := Outcome{HighBidderID: s.bidderID, HighBid: money.Money{Amount: 900_000, Currency: money.EUR}}
	svc := NewService(repo, fixedBid{o: bid}, bus, discardLogger())

	starts := time.Date(2027, 1, 10, 16, 0, 0, 0, time.UTC)
	ends := starts.Add(24 * time.Hour)
	if _, err := repo.Create(ctx, s.listingID, starts, ends); err != nil {
		t.Fatal(err)
	}
	a, err := repo.ByListing(ctx, s.listingID)
	if err != nil {
		t.Fatal(err)
	}
	id := a.Details().ID
	var now time.Time
	svc.now = func() time.Time { return now }

	steps := []struct {
		name       string
		at         time.Time
		do         func() (time.Time, error) // returns the next deadline (bids: zero)
		wantNext   time.Time
		wantState  StateName
		wantEvents []string
	}{
		{"timer before the start", starts.Add(-time.Second), advanceFn(svc, id), starts, StateScheduled, nil},
		{"start", starts, advanceFn(svc, id), ends, StateActive, []string{"auction.started"}},
		{"late bid", ends.Add(-time.Minute), bidFn(svc, id), time.Time{}, StateExtended, []string{"auction.extended"}},
		{"timer at the old end", ends, advanceFn(svc, id), ends.Add(2 * time.Minute), StateExtended, nil},
		{"end below the reserve", ends.Add(2 * time.Minute), advanceFn(svc, id), ends.Add(2*time.Minute + NegotiationWindow), StateNegotiation, []string{"auction.ended", "auction.reserve_not_met"}},
	}
	for _, st := range steps {
		now = st.at
		next, err := st.do()
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if !next.Equal(st.wantNext) {
			t.Errorf("%s: next deadline %s, want %s", st.name, next, st.wantNext)
		}
		got, err := repo.ByListing(ctx, s.listingID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State() != st.wantState {
			t.Errorf("%s: stored state %s, want %s", st.name, got.State(), st.wantState)
		}
		if names := bus.take(); !slices.Equal(names, st.wantEvents) {
			t.Errorf("%s: events %v, want %v", st.name, names, st.wantEvents)
		}
	}

	d, _ := repo.ByListing(ctx, s.listingID)
	if dd := d.Details(); dd.BuyerID != s.bidderID || dd.Price != bid.HighBid || dd.ReserveMet {
		t.Errorf("stored outcome buyer %s price %v reserveMet %t, want the bid, reserve not met", dd.BuyerID, dd.Price, dd.ReserveMet)
	}

	// Bidding is closed now; a refused bid stores nothing.
	now = ends.Add(time.Hour)
	if _, err := svc.AcceptBid(ctx, id, nopPlace); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("bid after the end: %v, want ErrInvalidTransition", err)
	}
	if _, err := svc.Advance(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Advance(unknown): %v, want ErrNotFound", err)
	}
}

// TestFastForward: the development hook starts a scheduled auction now, then ends a running one
// now (settled like on time: the reserve is met, so AwaitingCompletion), storing both times;
// any later state refuses.
func TestFastForward(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	s := seed(t, tx)
	repo := NewPostgresRepository(tx)
	bus := &recordingBus{}
	bid := Outcome{HighBidderID: s.bidderID, HighBid: money.Money{Amount: seededReserve, Currency: money.EUR}}
	svc := NewService(repo, fixedBid{o: bid}, bus, discardLogger())

	starts := time.Date(2027, 1, 10, 16, 0, 0, 0, time.UTC)
	if _, err := repo.Create(ctx, s.listingID, starts, starts.Add(7*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	a, err := repo.ByListing(ctx, s.listingID)
	if err != nil {
		t.Fatal(err)
	}
	id := a.Details().ID
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	steps := []struct {
		name       string
		wantState  StateName
		wantEvents []string
		wantErr    error
	}{
		{"start now", StateActive, []string{"auction.started"}, nil},
		{"end now", StateAwaitingCompletion, []string{"auction.ended", "auction.won"}, nil},
		{"nothing left to skip", "", nil, ErrInvalidTransition},
	}
	for _, st := range steps {
		now = now.Add(time.Minute)
		got, err := svc.FastForward(ctx, id)
		if !errors.Is(err, st.wantErr) {
			t.Fatalf("%s: err %v, want %v", st.name, err, st.wantErr)
		}
		if got != st.wantState {
			t.Errorf("%s: state %s, want %s", st.name, got, st.wantState)
		}
		if names := bus.take(); !slices.Equal(names, st.wantEvents) {
			t.Errorf("%s: events %v, want %v", st.name, names, st.wantEvents)
		}
	}
	d, err := repo.ByListing(ctx, s.listingID)
	if err != nil {
		t.Fatal(err)
	}
	start, end := now.Add(-2*time.Minute), now.Add(-time.Minute)
	if dd := d.Details(); !dd.StartsAt.Equal(start) || !dd.EndsAt.Equal(end) {
		t.Errorf("stored window %s – %s, want %s – %s", dd.StartsAt, dd.EndsAt, start, end)
	}
	if _, err := svc.FastForward(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("FastForward(unknown): %v, want ErrNotFound", err)
	}
}

// TestServiceBuyNow: an early bid is saved even though it records no event (HasBids), and then
// buy-now is refused; on a fresh auction buy-now sells at once and the end timer does nothing.
func TestServiceBuyNow(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	repo := NewPostgresRepository(tx)
	bus := &recordingBus{}
	svc := NewService(repo, NoBids{}, bus, discardLogger())
	starts := time.Date(2027, 1, 10, 16, 0, 0, 0, time.UTC)
	ends := starts.Add(24 * time.Hour)
	svc.now = func() time.Time { return starts.Add(time.Hour) }

	newBuyNow := func() (id string, s seeded) {
		s = seed(t, tx)
		if _, err := tx.Exec(ctx, `UPDATE listings SET type = 'buy_it_now', reserve_minor = NULL,
			buy_now_minor = 2000000 WHERE id = $1`, s.listingID); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Create(ctx, s.listingID, starts, ends); err != nil {
			t.Fatal(err)
		}
		a, err := repo.ByListing(ctx, s.listingID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Advance(ctx, a.Details().ID); err != nil { // start
			t.Fatal(err)
		}
		bus.take()
		return a.Details().ID, s
	}

	// An early bid: no event, but HasBids must be stored, so buy-now is gone.
	id, s := newBuyNow()
	if _, err := svc.AcceptBid(ctx, id, nopPlace); err != nil {
		t.Fatalf("AcceptBid: %v", err)
	}
	if got, _ := repo.ByListing(ctx, s.listingID); !got.Details().HasBids || len(bus.take()) != 0 {
		t.Fatalf("after an early bid: HasBids %t, want stored without an event", got.Details().HasBids)
	}
	if _, err := svc.BuyNow(ctx, id, s.bidderID, nopPlace); !errors.Is(err, ErrBuyNowClosed) {
		t.Errorf("BuyNow after a bid: %v, want ErrBuyNowClosed", err)
	}

	// A fresh auction: bought at once.
	id, s = newBuyNow()
	d, err := svc.BuyNow(ctx, id, s.bidderID, nopPlace)
	if err != nil {
		t.Fatalf("BuyNow: %v", err)
	}
	if d.BuyerID != s.bidderID || d.Price != (money.Money{Amount: 2_000_000, Currency: money.EUR}) {
		t.Errorf("sold to %s at %v, want the bidder at the buy-now price", d.BuyerID, d.Price)
	}
	if names := bus.take(); !slices.Equal(names, []string{"auction.ended", "auction.won"}) {
		t.Errorf("events %v, want ended, won", names)
	}
	got, _ := repo.ByListing(ctx, s.listingID)
	if got.State() != StateAwaitingCompletion || got.Details().BuyerID != s.bidderID {
		t.Errorf("stored %s buyer %s, want awaiting_completion for the bidder", got.State(), got.Details().BuyerID)
	}
	svc.now = func() time.Time { return ends }
	if next, err := svc.Advance(ctx, id); err != nil || !next.IsZero() || len(bus.take()) != 0 {
		t.Errorf("end timer after the sale: %s, %v; want nothing to do", next, err)
	}

	// Checkout closes the deal: AwaitingCompletion → Sold at the buy-now price; again = no-op.
	// An order of another buyer (stale, after a back-out) or at another price is refused.
	price := money.Money{Amount: 2_000_000, Currency: money.EUR}
	if err := svc.Sell(ctx, id, s.sellerID, price); !errors.Is(err, ErrNotParty) {
		t.Errorf("Sell to someone else: %v, want ErrNotParty", err)
	}
	if err := svc.Sell(ctx, id, s.bidderID, money.Money{Amount: 1_000_000, Currency: money.EUR}); !errors.Is(err, ErrInvalid) {
		t.Errorf("Sell at another price: %v, want ErrInvalid", err)
	}
	if len(bus.take()) != 0 {
		t.Error("refused Sell published events")
	}
	if err := svc.Sell(ctx, id, s.bidderID, price); err != nil {
		t.Fatalf("Sell: %v", err)
	}
	if got, _ := repo.ByListing(ctx, s.listingID); got.State() != StateSold {
		t.Errorf("after Sell: %s, want sold", got.State())
	}
	if names := bus.take(); !slices.Equal(names, []string{"auction.sold"}) {
		t.Errorf("Sell events %v, want sold", names)
	}
	if err := svc.Sell(ctx, id, s.bidderID, price); err != nil || len(bus.take()) != 0 {
		t.Errorf("Sell again: %v; want nil and no event", err)
	}
	if err := svc.Sell(ctx, id, s.sellerID, price); !errors.Is(err, ErrNotParty) {
		t.Errorf("Sell a sold auction to someone else: %v, want ErrNotParty", err)
	}
}

// TestServiceDeals drives the deals after bidding through the service and Postgres: a
// negotiation with an offer that the seller accepts, the buyer backing out, a second-chance
// offer to the next bidder that lapses; then a moderator's back-out with nobody left to offer
// the car to, closed as unsold.
func TestServiceDeals(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	s := seed(t, tx)
	var nextID, strangerID string
	for _, u := range []*string{&nextID, &strangerID} {
		if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`,
			"deal-"+strings.ToLower(rand.Text())+"@example.md").Scan(u); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewPostgresRepository(tx)
	bus := &recordingBus{}
	var excluded []string
	outcomes := fixedBid{
		o:       Outcome{HighBidderID: s.bidderID, HighBid: money.Money{Amount: 900_000, Currency: money.EUR}}, // below the €10 000 reserve
		next:    Outcome{HighBidderID: nextID, HighBid: money.Money{Amount: 880_000, Currency: money.EUR}},
		exclude: &excluded,
	}
	svc := NewService(repo, outcomes, bus, discardLogger())
	starts := time.Date(2027, 1, 10, 16, 0, 0, 0, time.UTC)
	ends := starts.Add(24 * time.Hour)
	now := starts
	svc.now = func() time.Time { return now }
	if _, err := repo.Create(ctx, s.listingID, starts, ends); err != nil {
		t.Fatal(err)
	}
	a, _ := repo.ByListing(ctx, s.listingID)
	id := a.Details().ID
	for _, at := range []time.Time{starts, ends} { // start, then end below the reserve
		now = at
		if _, err := svc.Advance(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	bus.take()
	eur := func(n int64) money.Money { return money.Money{Amount: n, Currency: money.EUR} }
	expect := func(step string, state StateName, events ...string) Details {
		t.Helper()
		got, err := repo.ByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.State() != state {
			t.Errorf("%s: state %s, want %s", step, got.State(), state)
		}
		if names := bus.take(); !slices.Equal(names, events) {
			t.Errorf("%s: events %v, want %v", step, names, events)
		}
		return got.Details()
	}

	// Negotiation: who sees it.
	if d, err := svc.Deal(ctx, id, s.sellerID); err != nil || d.Role != RoleSeller || !d.DeadlineAt.Equal(ends.Add(NegotiationWindow)) {
		t.Errorf("seller's deal: %+v, %v", d, err)
	}
	if d, err := svc.Deal(ctx, id, s.bidderID); err != nil || d.Role != RoleBuyer {
		t.Errorf("bidder's deal: %+v, %v", d, err)
	}
	if _, err := svc.Deal(ctx, id, strangerID); !errors.Is(err, ErrNotFound) {
		t.Errorf("stranger's deal: %v, want ErrNotFound", err)
	}

	now = ends.Add(time.Hour)
	if _, err := svc.MakeOffer(ctx, id, strangerID, eur(950_000)); !errors.Is(err, ErrNotParty) {
		t.Errorf("stranger's offer: %v, want ErrNotParty", err)
	}
	if _, err := svc.MakeOffer(ctx, id, s.bidderID, eur(950_000)); err != nil {
		t.Fatalf("MakeOffer: %v", err)
	}
	if d := expect("offer", StateNegotiation, "auction.negotiation_offer_made"); d.Offer != eur(950_000) || d.OfferBy != s.bidderID {
		t.Errorf("stored offer %v by %s, want €9 500 by the bidder", d.Offer, d.OfferBy)
	}
	deal, err := svc.Accept(ctx, id, s.sellerID)
	if err != nil || deal.State != StateAwaitingCompletion || deal.Role != RoleSeller {
		t.Fatalf("Accept: %+v, %v", deal, err)
	}
	if d := expect("accept", StateAwaitingCompletion, "auction.won"); d.Price != eur(950_000) || d.OfferBy != "" || !d.DeadlineAt.IsZero() {
		t.Errorf("after accepting: price %v offer %q deadline %s", d.Price, d.OfferBy, d.DeadlineAt)
	}

	// The buyer backs out (through checkout); a stranger can't.
	if err := svc.BuyerBackOut(ctx, id, strangerID); !errors.Is(err, ErrNotParty) {
		t.Errorf("stranger backs out: %v, want ErrNotParty", err)
	}
	if err := svc.BuyerBackOut(ctx, id, s.bidderID); err != nil {
		t.Fatalf("BuyerBackOut: %v", err)
	}
	expect("back out", StateBuyerBackedOut, "auction.buyer_backed_out")
	var byModerator bool
	if err := tx.QueryRow(ctx, `SELECT by_moderator FROM auction_backouts WHERE auction_id = $1 AND buyer_id = $2`,
		id, s.bidderID).Scan(&byModerator); err != nil || byModerator {
		t.Errorf("back-out row: by_moderator %t, %v; want recorded by the buyer", byModerator, err)
	}
	if err := svc.BuyerBackOut(ctx, id, s.bidderID); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("backing out twice: %v, want ErrInvalidTransition", err)
	}

	// Second chance: the next bidder, never the one who backed out or the seller.
	now = ends.Add(2 * time.Hour)
	if err := svc.OfferSecondChance(ctx, id); err != nil {
		t.Fatalf("OfferSecondChance: %v", err)
	}
	if !slices.Contains(excluded, s.bidderID) || !slices.Contains(excluded, s.sellerID) {
		t.Errorf("NextBid excluded %v, want the backed-out buyer and the seller", excluded)
	}
	d := expect("second chance", StateSecondChanceOffer, "auction.second_chance_offered")
	if d.BuyerID != nextID || d.Price != eur(880_000) || !d.DeadlineAt.Equal(now.Add(SecondChanceWindow)) {
		t.Errorf("offer to %s at %v until %s, want the next bidder at their bid for 48 h", d.BuyerID, d.Price, d.DeadlineAt)
	}
	if _, err := svc.Accept(ctx, id, s.bidderID); !errors.Is(err, ErrNotParty) {
		t.Errorf("the old buyer accepts: %v, want ErrNotParty", err)
	}

	// Nobody answers: the scheduler's sweep lapses it.
	deadline := d.DeadlineAt
	now = deadline.Add(-time.Second)
	if next, err := svc.Advance(ctx, id); err != nil || !next.Equal(deadline) {
		t.Errorf("timer before the deadline: %s, %v; want the deadline", next, err)
	}
	due, err := svc.Due(ctx, deadline)
	if err != nil || !slices.ContainsFunc(due, func(x Due) bool { return x.AuctionID == id && x.At.Equal(deadline) }) {
		t.Errorf("Due(%s) = %v, %v; want the offer's deadline", deadline, due, err)
	}
	now = deadline
	if next, err := svc.Advance(ctx, id); err != nil || !next.IsZero() {
		t.Errorf("timer at the deadline: %s, %v", next, err)
	}
	expect("lapse", StateUnsold, "auction.unsold")

	// A moderator's back-out on a fresh deal, and nobody left to offer the car to.
	s2 := seed(t, tx)
	svc2 := NewService(repo, fixedBid{o: Outcome{HighBidderID: s2.bidderID, HighBid: eur(1_100_000)}}, bus, discardLogger())
	svc2.now = svc.now
	if _, err := repo.Create(ctx, s2.listingID, starts, ends); err != nil {
		t.Fatal(err)
	}
	a2, _ := repo.ByListing(ctx, s2.listingID)
	id2 := a2.Details().ID
	now = ends
	if _, err := svc2.Advance(ctx, id2); err != nil { // starts and ends: reserve met
		t.Fatal(err)
	}
	if err := svc2.BackOut(ctx, id2, s2.sellerID); !errors.Is(err, ErrNotParty) {
		t.Errorf("moderator BackOut of someone who isn't the buyer: %v, want ErrNotParty", err)
	}
	if err := svc2.MarkUnsold(ctx, id2, s2.sellerID); !errors.Is(err, ErrNotParty) {
		t.Errorf("closing a won deal from another buyer's thread: %v, want ErrNotParty", err)
	}
	if a, err := repo.ByID(ctx, id2); err != nil || a.State() != StateAwaitingCompletion {
		t.Errorf("after the refused close: %v, %v; want the deal still running", a.State(), err)
	}
	if err := svc2.BackOut(ctx, id2, s2.bidderID); err != nil {
		t.Fatalf("moderator BackOut: %v", err)
	}
	if err := svc2.OfferSecondChance(ctx, id2); !errors.Is(err, ErrNoNextBidder) {
		t.Errorf("OfferSecondChance with nobody left: %v, want ErrNoNextBidder", err)
	}
	// Once the buyer backed out, the deal is closed from their thread whoever is asked about.
	if err := svc2.MarkUnsold(ctx, id2, s2.bidderID); err != nil {
		t.Errorf("MarkUnsold: %v", err)
	}
	if a, err := repo.ByID(ctx, id2); err != nil || a.State() != StateUnsold {
		t.Errorf("after MarkUnsold: %v, %v", a.State(), err)
	}
	bus.take()
}

func advanceFn(svc *Service, id string) func() (time.Time, error) {
	return func() (time.Time, error) { return svc.Advance(context.Background(), id) }
}

func bidFn(svc *Service, id string) func() (time.Time, error) {
	return func() (time.Time, error) {
		_, err := svc.AcceptBid(context.Background(), id, nopPlace)
		return time.Time{}, err
	}
}

func nopPlace(context.Context, uow.Tx, Locked) error { return nil }

// TestBidAndEndAreSerialized is the anti-sniping race: a bid 1 s before the end holds the
// auction's row lock while the end timer fires. The end must wait for the bid and then see the
// extended end, instead of ending the auction under the bidder. Committed rows, two connections.
func TestBidAndEndAreSerialized(t *testing.T) {
	url := databaseURL(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := seed(t, pool)
	t.Cleanup(func() { // registered after pool.Close, so it runs before it
		_, _ = pool.Exec(ctx, `DELETE FROM auctions WHERE listing_id = $1`, s.listingID)
		_, _ = pool.Exec(ctx, `DELETE FROM listings WHERE id = $1`, s.listingID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1::uuid[])`, []string{s.sellerID, s.bidderID})
	})

	repo := NewPostgresRepository(pool)
	ends := time.Date(2027, 1, 11, 16, 0, 0, 0, time.UTC)
	if _, err := repo.Create(ctx, s.listingID, ends.Add(-24*time.Hour), ends); err != nil {
		t.Fatal(err)
	}
	a, err := repo.ByListing(ctx, s.listingID)
	if err != nil {
		t.Fatal(err)
	}
	id := a.Details().ID

	// Two services on one pool: the bidder's clock says 1 s before the end, the scheduler's
	// says the end has come.
	bidder := NewService(repo, NoBids{}, &recordingBus{}, discardLogger())
	bidder.now = func() time.Time { return ends.Add(-time.Second) }
	scheduler := NewService(repo, NoBids{}, &recordingBus{}, discardLogger())
	scheduler.now = func() time.Time { return ends }
	if _, err := bidder.Advance(ctx, id); err != nil { // start it (the bidder's clock is before the end)
		t.Fatal(err)
	}

	locked, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock() // on a failed check too, so the bid's connection goes back to the pool
	bidDone := make(chan error, 1)
	go func() {
		_, err := bidder.AcceptBid(ctx, id, func(context.Context, uow.Tx, Locked) error {
			close(locked) // the row is locked and the extension recorded
			<-release
			return nil
		})
		bidDone <- err
	}()
	select {
	case <-locked:
	case err := <-bidDone: // refused before it got to place: don't wait forever
		t.Fatalf("AcceptBid didn't reach place: %v", err)
	}

	type result struct {
		next time.Time
		err  error
	}
	endDone := make(chan result, 1)
	go func() {
		next, err := scheduler.Advance(ctx, id)
		endDone <- result{next, err}
	}()
	select {
	case r := <-endDone:
		t.Fatalf("Advance returned while the bid held the lock: %v, %v", r.next, r.err)
	case <-time.After(200 * time.Millisecond): // it is waiting for the lock, as it should
	}

	unblock()
	if err := <-bidDone; err != nil {
		t.Fatalf("AcceptBid: %v", err)
	}
	r := <-endDone
	if r.err != nil || !r.next.Equal(ends.Add(ExtensionTime)) {
		t.Fatalf("Advance after the bid = %s, %v; want the extended end %s", r.next, r.err, ends.Add(ExtensionTime))
	}
	got, err := repo.ByListing(ctx, s.listingID)
	if err != nil || got.State() != StateExtended {
		t.Errorf("state after both = %v (%v), want extended", got.State(), err)
	}
}
