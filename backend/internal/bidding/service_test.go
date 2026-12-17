package bidding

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

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db"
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

func (b *recordingBus) names() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	names := make([]string, len(b.events))
	for i, e := range b.events {
		names[i] = e.EventName()
	}
	return names
}

func databaseURL(t testing.TB) string {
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
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL(t))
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

// running is an active auction with its users: a seller and three bidders.
type running struct {
	auctionID, listingID string
	sellerID             string
	bidders              [3]string
}

// startAuction inserts users and an approved English auction listing of a sedan (start
// €5 000), and starts its auction: it began an hour ago and ends in three hours (real time,
// so the auction service's clock agrees).
func startAuction(t testing.TB, db dbgen.DBTX, auctions *auction.Service) running {
	return startAuctionOf(t, db, auctions, "english_auction", nil)
}

// startAuctionOf is startAuction for a listing type, with an optional buy-now price.
func startAuctionOf(t testing.TB, db dbgen.DBTX, auctions *auction.Service, listingType string, buyNowMinor *int64) running {
	t.Helper()
	ctx := context.Background()
	tag := strings.ToLower(rand.Text())
	var r running
	for i, id := range []*string{&r.sellerID, &r.bidders[0], &r.bidders[1], &r.bidders[2]} {
		email := "bidding-" + tag + "-" + string(rune('a'+i)) + "@example.md"
		if err := db.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`, email).Scan(id); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	err := db.QueryRow(ctx, `INSERT INTO listings (seller_id, category_id, type, title, currency,
			start_price_minor, buy_now_minor, price_eur_minor, status)
		VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'), $2, '2016 VW Passat',
			'EUR', 500000, $3, 500000, 'approved')
		RETURNING id::text`, r.sellerID, listingType, buyNowMinor).Scan(&r.listingID)
	if err != nil {
		t.Fatalf("insert listing: %v", err)
	}
	now := time.Now()
	if err := db.QueryRow(ctx, `INSERT INTO auctions (listing_id, starts_at, ends_at) VALUES ($1, $2, $3) RETURNING id::text`,
		r.listingID, now.Add(-time.Hour), now.Add(3*time.Hour)).Scan(&r.auctionID); err != nil {
		t.Fatalf("insert auction: %v", err)
	}
	if _, err := auctions.Advance(ctx, r.auctionID); err != nil {
		t.Fatalf("start the auction: %v", err)
	}
	return r
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newServices(conn auction.DB, bus eventbus.Publisher) (*Service, *auction.Service, *PostgresRepository) {
	store := NewPostgresRepository(conn)
	auctions := auction.NewService(auction.NewPostgresRepository(conn), store, bus, discardLogger())
	chain := DefaultChain(DefaultIncrementSchedule(), money.PlaceholderRates())
	return NewService(auctions, store, chain, BuyNowChain(money.PlaceholderRates()), DefaultIncrementSchedule(), bus, discardLogger()), auctions, store
}

// storedBook is the auction's bids as stored.
func storedBook(ctx context.Context, repo Repository, auctionID string) (*Book, error) {
	sheet, err := repo.Sheet(ctx, auctionID)
	return sheet.Book, err
}

// TestExecuteLogsAndReplays drives the invoker against Postgres: bids and a retraction are
// stored with their log entries and events; a rejected bid leaves no trace; replaying the log
// gives the stored bids; the auction's high bid comes from the standing bids.
func TestExecuteLogsAndReplays(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	bus := &recordingBus{}
	svc, auctions, store := newServices(tx, bus)
	r := startAuction(t, tx, auctions)
	ana, bob, cid := verified(r.bidders[0]), verified(r.bidders[1]), verified(r.bidders[2])

	if _, err := svc.Execute(ctx, PlaceBid{r.auctionID, ana, eur(5_000_00)}); err != nil {
		t.Fatalf("ana's bid: %v", err)
	}
	bobs, err := svc.Execute(ctx, PlaceBid{r.auctionID, bob, eur(5_100_00)})
	if err != nil {
		t.Fatalf("bob's bid: %v", err)
	}
	// Rejected: below €5 200 (bob's €5 100 + €100). Nothing is stored or logged.
	if _, err := svc.Execute(ctx, PlaceBid{r.auctionID, cid, eur(5_150_00)}); !errors.Is(err, ErrBelowMinimum) {
		t.Fatalf("cid's low bid: err = %v, want ErrBelowMinimum", err)
	}
	if _, err := svc.Execute(ctx, RetractBid{r.auctionID, bob.ID, bobs.BidID}); err != nil {
		t.Fatalf("bob's retraction: %v", err)
	}
	if _, err := svc.Execute(ctx, PlaceBid{r.auctionID, cid, eur(5_100_00)}); err != nil {
		t.Fatalf("cid's bid after the retraction: %v", err) // the minimum fell back to €5 100
	}

	recs, err := store.Records(ctx, r.auctionID)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []Kind
	for _, rec := range recs {
		kinds = append(kinds, rec.Kind)
	}
	if want := []Kind{KindPlaceBid, KindPlaceBid, KindRetractBid, KindPlaceBid}; !slices.Equal(kinds, want) {
		t.Errorf("log = %v, want %v", kinds, want)
	}
	want := []string{"auction.started", "bidding.bid_placed", "bidding.bid_placed", "bidding.bid_retracted", "bidding.bid_placed"}
	if got := bus.names(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}

	stored, err := storedBook(ctx, store, r.auctionID)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := svc.Replay(ctx, r.auctionID)
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if !sameBids(replayed.Bids, stored.Bids) || len(stored.Bids) != 3 {
		t.Errorf("replayed\n%+v\nstored\n%+v", replayed.Bids, stored.Bids)
	}

	o, err := store.HighBid(ctx, db.Tx(tx), r.auctionID)
	if err != nil || o.HighBidderID != cid.ID || o.HighBid != eur(5_100_00) {
		t.Errorf("HighBid = %+v, %v; want cid at €5 100", o, err)
	}

	// Who a second-chance offer would go to: never an excluded bidder or a retracted bid.
	tests := []struct {
		name    string
		exclude []string
		want    auction.Outcome
	}{
		{"cid backed out: ana (bob's bid is retracted)", []string{cid.ID}, auction.Outcome{HighBidderID: ana.ID, HighBid: eur(5_000_00)}},
		{"nobody excluded: the high bid", []string{}, auction.Outcome{HighBidderID: cid.ID, HighBid: eur(5_100_00)}},
		{"cid and ana excluded: nobody left", []string{cid.ID, ana.ID}, auction.Outcome{}},
	}
	for _, tt := range tests {
		if got, err := store.NextBid(ctx, db.Tx(tx), r.auctionID, tt.exclude); err != nil || got != tt.want {
			t.Errorf("NextBid, %s: %+v, %v; want %+v", tt.name, got, err, tt.want)
		}
	}
}

// TestExecuteWhenTheAuctionIsClosed: before the start, the auction's own check answers, and the
// invoker reports it as ErrAuctionNotOpen like the chain would.
func TestExecuteWhenTheAuctionIsClosed(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	svc, auctions, _ := newServices(tx, &recordingBus{})
	r := startAuction(t, tx, auctions)
	if _, err := tx.Exec(ctx, `UPDATE auctions SET state = 'cancelled' WHERE id = $1`, r.auctionID); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Execute(ctx, PlaceBid{r.auctionID, verified(r.bidders[0]), eur(5_000_00)})
	if !errors.Is(err, ErrAuctionNotOpen) || !errors.Is(err, auction.ErrInvalidTransition) {
		t.Errorf("err = %v, want ErrAuctionNotOpen wrapping the auction's error", err)
	}
}

// gate is a last handler for the chain that holds the first bid inside its locked
// transaction until release is closed; later bids pass straight through.
type gate struct {
	once             sync.Once
	reached, release chan struct{}
}

func (g *gate) Handle(context.Context, BidAttempt) error {
	g.once.Do(func() {
		close(g.reached)
		<-g.release
	})
	return nil
}
func (g *gate) setNext(BidHandler) {}

// TestConcurrentBidsAreSerialized: two bidders send the same €5 000 opening bid. The first is
// held after its checks, with the auction row locked; the second must wait for the lock, then
// see the first bid and be refused. Without SELECT … FOR UPDATE both would be accepted.
// Committed rows and a pool, so the two run on separate connections.
func TestConcurrentBidsAreSerialized(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	_, auctions, store := newServices(pool, &recordingBus{})
	r := startAuction(t, pool, auctions)
	t.Cleanup(func() { // registered after pool.Close, so it runs before it
		_, _ = pool.Exec(ctx, `DELETE FROM bid_commands WHERE auction_id = $1`, r.auctionID)
		_, _ = pool.Exec(ctx, `DELETE FROM bids WHERE auction_id = $1`, r.auctionID)
		_, _ = pool.Exec(ctx, `DELETE FROM auctions WHERE id = $1`, r.auctionID)
		_, _ = pool.Exec(ctx, `DELETE FROM listings WHERE id = $1`, r.listingID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1::uuid[])`, append(r.bidders[:], r.sellerID))
	})

	g := &gate{reached: make(chan struct{}), release: make(chan struct{})}
	unblock := sync.OnceFunc(func() { close(g.release) })
	defer unblock() // on a failed check too, so the held connection goes back to the pool
	chain := Chain(&BidderVerified{}, &NotSeller{}, &AuctionOpen{},
		&MinimumIncrement{Increments: DefaultIncrementSchedule()}, g)
	svc := NewService(auctions, store, chain, BuyNowChain(money.PlaceholderRates()), DefaultIncrementSchedule(), &recordingBus{}, discardLogger())
	place := func(bidder string, done chan<- error) {
		_, err := svc.Execute(ctx, PlaceBid{r.auctionID, verified(bidder), eur(5_000_00)})
		done <- err
	}

	first, second := make(chan error, 1), make(chan error, 1)
	go place(r.bidders[0], first)
	select {
	case <-g.reached:
	case err := <-first:
		t.Fatalf("the first bid didn't reach the gate: %v", err)
	}
	go place(r.bidders[1], second)
	select {
	case err := <-second:
		t.Fatalf("the second bid finished while the first held the lock: %v", err)
	case <-time.After(200 * time.Millisecond): // waiting for the lock, as it should
	}

	unblock()
	if err := <-first; err != nil {
		t.Fatalf("first bid: %v", err)
	}
	if err := <-second; !errors.Is(err, ErrBelowMinimum) {
		t.Fatalf("second bid: err = %v, want ErrBelowMinimum (it must see the first bid)", err)
	}
	recs, err := store.Records(ctx, r.auctionID)
	if err != nil || len(recs) != 1 || recs[0].IssuedBy != r.bidders[0] {
		t.Errorf("log = %+v (%v), want only the first bid", recs, err)
	}
}

// sameBids compares bids with time.Equal, since times read back from Postgres lose their
// monotonic clock reading and may differ in location.
func sameBids(a, b []Bid) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.ID != y.ID || x.BidderID != y.BidderID || x.Amount != y.Amount ||
			!x.PlacedAt.Equal(y.PlacedAt) || !x.RetractedAt.Equal(y.RetractedAt) {
			return false
		}
	}
	return true
}

// TestFiftyConcurrentBidsStayConsistent fires 50 bids at one auction at the same moment, from
// five bidders, with amounts from €5 000 to €7 400 in €100 steps, each amount sent twice. The
// row lock runs them one at a time in whatever order they arrive. Whatever that order, the
// result must be consistent:
//   - every bid is either accepted or refused as below the minimum, nothing else;
//   - in log order, each accepted bid beats the one before by at least the €100 increment, and
//     the times never go backwards;
//   - the bids table, the command log and the accepted answers agree one to one, and
//     replaying the log rebuilds the stored bids;
//   - the high bid is the last accepted bid, and the auction would end with it.
//
// Committed rows and a pool, so the bids run on separate connections.
func TestFiftyConcurrentBidsStayConsistent(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	svc, auctions, store := newServices(pool, &recordingBus{})
	r := startAuction(t, pool, auctions)
	bidders := append(r.bidders[:], insertUsers(t, pool, 2)...)
	t.Cleanup(func() { // registered after pool.Close, so it runs before it
		_, _ = pool.Exec(ctx, `DELETE FROM bid_commands WHERE auction_id = $1`, r.auctionID)
		_, _ = pool.Exec(ctx, `DELETE FROM bids WHERE auction_id = $1`, r.auctionID)
		_, _ = pool.Exec(ctx, `DELETE FROM auctions WHERE id = $1`, r.auctionID)
		_, _ = pool.Exec(ctx, `DELETE FROM listings WHERE id = $1`, r.listingID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1::uuid[])`, append(bidders, r.sellerID))
	})

	const n = 50
	type result struct {
		bidder string
		amount int64
		rec    Record
		err    error
	}
	results := make(chan result, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		bidder := bidders[i%len(bidders)]
		amount := int64(5_000_00 + (i/2)*100_00) // each amount twice
		wg.Go(func() {
			<-start
			rec, err := svc.Execute(ctx, PlaceBid{r.auctionID, verified(bidder), eur(amount)})
			results <- result{bidder, amount, rec, err}
		})
	}
	close(start)
	wg.Wait()
	close(results)

	accepted := map[string]result{} // by bid ID
	refused := 0
	for res := range results {
		switch {
		case res.err == nil:
			accepted[res.rec.BidID] = res
		case errors.Is(res.err, ErrBelowMinimum):
			refused++
		default:
			t.Fatalf("bid %s by %s: unexpected error %v", eur(res.amount), res.bidder, res.err)
		}
	}
	if len(accepted)+refused != n || len(accepted) == 0 {
		t.Fatalf("accepted %d + refused %d, want %d in all and at least one accepted", len(accepted), refused, n)
	}
	t.Logf("accepted %d, refused %d", len(accepted), refused)

	recs, err := store.Records(ctx, r.auctionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != len(accepted) {
		t.Fatalf("log has %d commands, %d bids were accepted", len(recs), len(accepted))
	}
	for i, rec := range recs {
		res, ok := accepted[rec.BidID]
		if !ok || rec.Kind != KindPlaceBid || rec.IssuedBy != res.bidder || rec.Amount != eur(res.amount) {
			t.Fatalf("log entry %d (%+v) doesn't match an accepted bid", i, rec)
		}
		if i == 0 {
			if rec.Amount.Amount < 5_000_00 {
				t.Errorf("first accepted bid %s is below the start price", rec.Amount)
			}
			continue
		}
		prev := recs[i-1]
		if rec.Amount.Amount < prev.Amount.Amount+100_00 {
			t.Errorf("log entry %d: %s doesn't beat %s by the €100 increment", i, rec.Amount, prev.Amount)
		}
		if rec.At.Before(prev.At) {
			t.Errorf("log entry %d at %s is before entry %d at %s", i, rec.At, i-1, prev.At)
		}
	}

	stored, err := storedBook(ctx, store, r.auctionID)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := svc.Replay(ctx, r.auctionID)
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if len(stored.Bids) != len(accepted) || !sameBids(replayed.Bids, stored.Bids) {
		t.Errorf("stored %d bids, replay gives %d (or different ones), accepted %d", len(stored.Bids), len(replayed.Bids), len(accepted))
	}

	last := recs[len(recs)-1]
	high, ok := stored.High()
	if !ok || high.ID != last.BidID {
		t.Errorf("high bid %+v, want the last accepted bid %s", high, last.BidID)
	}
	var outcome auction.Outcome
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		outcome, err = store.HighBid(ctx, db.Tx(tx), r.auctionID)
		return err
	})
	if err != nil || outcome.HighBidderID != last.IssuedBy || outcome.HighBid != last.Amount {
		t.Errorf("the auction would end with %+v (%v), want %s at %s", outcome, err, last.IssuedBy, last.Amount)
	}
}

// insertUsers adds n users and returns their IDs (cleaned up by the caller).
func insertUsers(t *testing.T, db dbgen.DBTX, n int) []string {
	t.Helper()
	tag := strings.ToLower(rand.Text())
	ids := make([]string, n)
	for i := range ids {
		email := "bidding-extra-" + tag + "-" + string(rune('a'+i)) + "@example.md"
		if err := db.QueryRow(context.Background(), `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`, email).Scan(&ids[i]); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	return ids
}

// TestRetractionReopensBuyNow: on a buy-it-now auction a bid closes buy-now; when that bid is
// retracted and no bid stands, buy-now is available again (auction.AcceptRetraction). A
// retraction that leaves a bid standing keeps it closed.
func TestRetractionReopensBuyNow(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	svc, auctions, _ := newServices(tx, &recordingBus{})
	buyNow := int64(1_000_000)
	r := startAuctionOf(t, tx, auctions, "buy_it_now", &buyNow)
	ana, bob := verified(r.bidders[0]), verified(r.bidders[1])
	nop := func(context.Context, uow.Tx, auction.Locked) error { return nil }

	anas, err := svc.Execute(ctx, PlaceBid{r.auctionID, ana, eur(5_000_00)})
	if err != nil {
		t.Fatal(err)
	}
	bobs, err := svc.Execute(ctx, PlaceBid{r.auctionID, bob, eur(5_100_00)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(ctx, RetractBid{r.auctionID, bob.ID, bobs.BidID}); err != nil {
		t.Fatal(err)
	}
	// ana's bid still stands: buy-now stays closed.
	if _, err := auctions.BuyNow(ctx, r.auctionID, r.bidders[2], nop); !errors.Is(err, auction.ErrBuyNowClosed) {
		t.Fatalf("buy-now with ana's bid standing: err = %v, want ErrBuyNowClosed", err)
	}
	if _, err := svc.Execute(ctx, RetractBid{r.auctionID, ana.ID, anas.BidID}); err != nil {
		t.Fatal(err)
	}
	d, err := auctions.BuyNow(ctx, r.auctionID, r.bidders[2], nop)
	if err != nil {
		t.Fatalf("buy-now after every bid was retracted: %v", err)
	}
	if d.BuyerID != r.bidders[2] || d.Price != eur(buyNow) {
		t.Errorf("sold to %s at %s, want the buyer at the buy-now price", d.BuyerID, d.Price)
	}
}

// TestBackedOutBuyerIsBanned: a buyer who backed out of one auction can't bid on or buy another
// one, and never gets a second-chance offer. Their earlier bids stay. Others aren't affected.
func TestBackedOutBuyerIsBanned(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	svc, auctions, store := newServices(tx, &recordingBus{})
	first := startAuction(t, tx, auctions)
	ana, bob := verified(first.bidders[0]), verified(first.bidders[1])
	buyNow := int64(1_000_000)
	second := startAuctionOf(t, tx, auctions, "buy_it_now", &buyNow)
	if _, err := svc.Execute(ctx, PlaceBid{first.auctionID, ana, eur(5_000_00)}); err != nil {
		t.Fatalf("before the back-out: %v", err)
	}
	if _, err := svc.Execute(ctx, PlaceBid{first.auctionID, bob, eur(5_100_00)}); err != nil {
		t.Fatal(err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO auction_backouts (auction_id, buyer_id, by_moderator, backed_out_at)
		VALUES ($1, $2, false, now())`, first.auctionID, ana.ID); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []Command{
		PlaceBid{first.auctionID, ana, eur(5_200_00)},
		PlaceBid{second.auctionID, ana, eur(5_000_00)},
		BuyNow{second.auctionID, ana},
	} {
		if _, err := svc.Execute(ctx, cmd); !errors.Is(err, ErrBanned) {
			t.Errorf("%T after the back-out: err = %v, want ErrBanned", cmd, err)
		}
	}
	if _, err := svc.Execute(ctx, PlaceBid{second.auctionID, bob, eur(5_000_00)}); err != nil {
		t.Errorf("another bidder: %v", err)
	}
	if o, err := store.NextBid(ctx, db.Tx(tx), first.auctionID, []string{bob.ID}); err != nil || o != (auction.Outcome{}) {
		t.Errorf("NextBid = %+v, %v; want nobody (ana is banned)", o, err)
	}
}
