package messaging

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// newTestTx opens a transaction that is rolled back when the test ends; skips without
// DATABASE_URL.
func newTestTx(t *testing.T) pgx.Tx {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres repository test")
	}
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

// pgFixture is a seller, two buyers and a moderator, a listing and its auction.
type pgFixture struct {
	seller, buyer, nextBuyer, moderator, listingID, auctionID string
}

func insertFixture(t *testing.T, tx pgx.Tx) pgFixture {
	t.Helper()
	ctx := context.Background()
	tag := strings.ToLower(rand.Text())
	var f pgFixture
	for _, u := range []struct {
		dst  *string
		name string
	}{{&f.seller, "seller"}, {&f.buyer, "buyer"}, {&f.nextBuyer, "next"}, {&f.moderator, "mod"}} {
		if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`,
			"messaging-"+u.name+"-"+tag+"@example.md").Scan(u.dst); err != nil {
			t.Fatalf("insert %s: %v", u.name, err)
		}
	}
	if err := tx.QueryRow(ctx, `INSERT INTO listings (seller_id, category_id, type, title, currency,
			start_price_minor, price_eur_minor, status)
		VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'), 'english_auction', '2019 Toyota Camry',
			'EUR', 500000, 500000, 'approved') RETURNING id::text`, f.seller).Scan(&f.listingID); err != nil {
		t.Fatalf("insert listing: %v", err)
	}
	now := time.Now()
	if err := tx.QueryRow(ctx, `INSERT INTO auctions (listing_id, starts_at, ends_at) VALUES ($1, $2, $3) RETURNING id::text`,
		f.listingID, now, now.Add(time.Hour)).Scan(&f.auctionID); err != nil {
		t.Fatalf("insert auction: %v", err)
	}
	return f
}

// TestPostgresRepository: threads (one per auction and buyer), messages with report counts,
// closing and flagging, and moderator actions, against the real schema.
func TestPostgresRepository(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx)
	f := insertFixture(t, tx)
	ctx := context.Background()
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	th, err := repo.OpenThread(ctx, Thread{AuctionID: f.auctionID, ListingID: f.listingID, SellerID: f.seller, BuyerID: f.buyer, OpenedAt: at})
	if err != nil || th.ID == "" || th.Closed() || !th.OpenedAt.Equal(at) {
		t.Fatalf("OpenThread = %+v, %v", th, err)
	}
	again, err := repo.OpenThread(ctx, Thread{AuctionID: f.auctionID, ListingID: f.listingID, SellerID: f.seller, BuyerID: f.buyer, OpenedAt: at.Add(time.Hour)})
	if err != nil || again.ID != th.ID || !again.OpenedAt.Equal(at) {
		t.Errorf("OpenThread again = %+v, %v; want the same thread", again, err)
	}
	next, err := repo.OpenThread(ctx, Thread{AuctionID: f.auctionID, ListingID: f.listingID, SellerID: f.seller, BuyerID: f.nextBuyer, OpenedAt: at.Add(2 * time.Hour)})
	if err != nil || next.ID == th.ID {
		t.Fatalf("second buyer's thread = %+v, %v", next, err)
	}
	if _, err := repo.Thread(ctx, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Thread(bad id): %v", err)
	}
	if got, err := repo.ThreadsFor(ctx, f.seller); err != nil || len(got) != 2 || got[0].ID != next.ID {
		t.Errorf("seller's threads = %+v, %v; want both, newest first", got, err)
	}
	if got, err := repo.ThreadsOfAuctions(ctx, []string{f.auctionID}); err != nil || len(got) != 2 {
		t.Errorf("auction's threads = %+v, %v; want both", got, err)
	}
	if got, err := repo.ThreadsFor(ctx, f.buyer); err != nil || len(got) != 1 {
		t.Errorf("buyer's threads = %+v, %v", got, err)
	}

	m, err := repo.AddMessage(ctx, Message{ThreadID: th.ID, AuthorID: f.buyer, AuthorRole: RoleBuyer, Body: "Bună ziua!", CreatedAt: at})
	if err != nil || m.ID == "" || m.Body != "Bună ziua!" {
		t.Fatalf("AddMessage = %+v, %v", m, err)
	}
	if _, err := repo.AddMessage(ctx, Message{ThreadID: th.ID, AuthorID: f.moderator, AuthorRole: RoleModerator, Body: "Moderator here.", CreatedAt: at.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	for i, wantNew := range []bool{true, false} {
		added, err := repo.Report(ctx, m.ID, f.seller, "rude", at)
		if err != nil || added != wantNew {
			t.Errorf("Report #%d = %v, %v; want %v", i+1, added, err, wantNew)
		}
	}
	msgs, err := repo.Messages(ctx, th.ID)
	if err != nil || len(msgs) != 2 || msgs[0].ID != m.ID || msgs[0].Reports != 1 || msgs[1].AuthorRole != RoleModerator {
		t.Errorf("Messages = %+v, %v", msgs, err)
	}
	// Past the cap of 500 the oldest are dropped, never the latest; still oldest first.
	for i := range 510 {
		if _, err := repo.AddMessage(ctx, Message{ThreadID: next.ID, AuthorID: f.nextBuyer, AuthorRole: RoleBuyer,
			Body: fmt.Sprintf("message %d", i), CreatedAt: at.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	long, err := repo.Messages(ctx, next.ID)
	if err != nil || len(long) != 500 || long[0].Body != "message 10" || long[499].Body != "message 509" {
		t.Errorf("Messages of a long thread: %d, first %q, last %q, %v; want 500 from message 10 to 509",
			len(long), long[0].Body, long[len(long)-1].Body, err)
	}
	if got, err := repo.Message(ctx, m.ID); err != nil || got.ThreadID != th.ID || got.AuthorID != f.buyer {
		t.Errorf("Message = %+v, %v", got, err)
	}

	// Closing: one buyer's thread, then every thread of the auction.
	if err := repo.CloseThreads(ctx, f.auctionID, f.buyer, at.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.Thread(ctx, next.ID); got.Closed() {
		t.Error("closing the first buyer's thread closed the second's")
	}
	if err := repo.FlagOverdue(ctx, f.auctionID, f.nextBuyer, at.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.FlagOverdue(ctx, f.auctionID, f.nextBuyer, at.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.CloseThreads(ctx, f.auctionID, "", at.Add(6*time.Hour)); err != nil {
		t.Fatal(err)
	}
	first, _ := repo.Thread(ctx, th.ID)
	second, _ := repo.Thread(ctx, next.ID)
	if !first.ClosedAt.Equal(at.Add(3*time.Hour)) || !second.ClosedAt.Equal(at.Add(6*time.Hour)) || !second.OverdueAt.Equal(at.Add(4*time.Hour)) {
		t.Errorf("after closing: first %+v, second %+v", first, second)
	}

	// The dev database may hold other threads; only ours are checked.
	find := func(f AdminFilter, id string) (Thread, bool) {
		t.Helper()
		all, err := repo.AllThreads(ctx, f)
		if err != nil {
			t.Fatalf("AllThreads: %v", err)
		}
		for _, x := range all {
			if x.ID == id {
				return x, true
			}
		}
		return Thread{}, false
	}
	if got, ok := find(AdminFilter{ReportedOnly: true}, th.ID); !ok || got.Reports != 1 {
		t.Errorf("reported filter: %+v, %v", got, ok)
	}
	if _, ok := find(AdminFilter{ReportedOnly: true}, next.ID); ok {
		t.Error("a thread without reports in the reported list")
	}
	if _, ok := find(AdminFilter{OverdueOnly: true}, next.ID); !ok {
		t.Error("overdue thread missing from the overdue list")
	}
	if _, ok := find(AdminFilter{OverdueOnly: true}, th.ID); ok {
		t.Error("a thread that isn't overdue in the overdue list")
	}

	until := at.Add(72 * time.Hour)
	a, err := repo.AddAction(ctx, ModeratorAction{ThreadID: th.ID, ModeratorID: f.moderator, Action: ActionSuspend,
		TargetUserID: f.buyer, Note: "Abusive messages.", Until: until, TakenAt: at})
	if err != nil || a.ID == "" || a.TargetUserID != f.buyer || !a.Until.Equal(until) {
		t.Fatalf("AddAction = %+v, %v", a, err)
	}
	if _, err := repo.AddAction(ctx, ModeratorAction{ThreadID: th.ID, ModeratorID: f.moderator, Action: ActionClose, TakenAt: at.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	actions, err := repo.Actions(ctx, th.ID)
	if err != nil || len(actions) != 2 || actions[1].Action != ActionClose || actions[1].TargetUserID != "" || !actions[1].Until.IsZero() {
		t.Errorf("Actions = %+v, %v", actions, err)
	}
}
