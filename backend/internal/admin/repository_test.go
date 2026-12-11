package admin

import (
	"context"
	"crypto/rand"
	"encoding/json"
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

// exec runs a statement and scans its RETURNING value, failing the test on error.
func exec(t *testing.T, tx pgx.Tx, sql string, args ...any) string {
	t.Helper()
	var id string
	if err := tx.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", strings.Fields(sql)[0:3], err)
	}
	return id
}

// TestPostgresRepository runs every admin query against the real schema: a pending listing
// (resubmitted, five photos), a won auction with its deal thread, order and a report, the
// users list with deal counts, and the event log.
func TestPostgresRepository(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx)
	ctx := context.Background()
	tag := strings.ToLower(rand.Text())
	user := func(name string) string {
		return exec(t, tx, `INSERT INTO users (email, password_hash, display_name) VALUES ($1, 'x', $2) RETURNING id::text`,
			"admin-"+strings.ToLower(name)+"-"+tag+"@example.md", name)
	}
	seller, buyer := user("Ion"), user("Andrei")
	at := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	// A resubmitted listing in review, with a car and five photos.
	pending := exec(t, tx, `INSERT INTO listings (seller_id, category_id, type, title, currency, start_price_minor,
			price_eur_minor, status, submitted_at, reviewed_at)
		VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'), 'english_auction', '2019 Dacia Logan', 'EUR',
			720000, 720000, 'pending_review', $2, $3) RETURNING id::text`, seller, at, at.Add(-24*time.Hour))
	exec(t, tx, `INSERT INTO cars (listing_id, make, model, year, mileage_km, fuel, gearbox, drivetrain, engine_cc,
			power_hp, color, vin, steering, region) VALUES ($1, 'Dacia', 'Logan', 2019, 74000, 'petrol', 'manual',
			'fwd', 999, 74, 'white', 'UU1DJF00X6X123456', 'left', 'chisinau') RETURNING listing_id::text`, pending)
	for i := range 5 {
		exec(t, tx, `INSERT INTO listing_photos (listing_id, storage_key, position, content_type, width, height, size_bytes)
			VALUES ($1, $2, $3, 'image/jpeg', 800, 600, 1000) RETURNING id::text`, pending, fmt.Sprintf("%s/%s-%d.jpg", tag, pending, i), i)
	}

	items, err := repo.ReviewQueue(ctx)
	if err != nil {
		t.Fatalf("ReviewQueue: %v", err)
	}
	var item *QueueItem
	for i := range items {
		if items[i].ListingID == pending {
			item = &items[i]
		}
	}
	if item == nil {
		t.Fatal("pending listing not in the queue")
	}
	if !item.Resubmitted() || item.Car.VIN != "UU1DJF00X6X123456" || item.Car.Body != "sedan" ||
		item.Seller.Name != "Ion" || item.StartPriceEUR != 720000 || len(item.Photos) != 5 ||
		!strings.HasSuffix(item.Photos[0], "-0.jpg") || !strings.HasSuffix(item.Photos[4], "-4.jpg") {
		t.Errorf("queue item: %+v", *item)
	}

	// A won auction: deal thread, order (2 buyer steps), a reported message.
	approved := exec(t, tx, `INSERT INTO listings (seller_id, category_id, type, title, currency, start_price_minor,
			price_eur_minor, status) VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'),
			'english_auction', '2018 VW Passat', 'EUR', 1000000, 1000000, 'approved') RETURNING id::text`, seller)
	auctionID := exec(t, tx, `INSERT INTO auctions (listing_id, state, starts_at, ends_at, buyer_id, price_minor, reserve_met)
		VALUES ($1, 'awaiting_completion', $2, $3, $4, 1520000, true) RETURNING id::text`,
		approved, at.Add(-7*24*time.Hour), at, buyer)
	thread := exec(t, tx, `INSERT INTO deal_threads (auction_id, listing_id, seller_id, buyer_id, opened_at)
		VALUES ($1, $2, $3, $4, $5) RETURNING id::text`, auctionID, approved, seller, buyer, at)
	exec(t, tx, `INSERT INTO orders (auction_id, listing_id, buyer_id, seller_id, price_minor, currency,
			deadline_at, created_at, updated_at, buyer_steps) VALUES ($1, $2, $3, $4, 1520000, 'EUR', $5, $6, $6, 3)
		RETURNING id::text`, auctionID, approved, buyer, seller, at.Add(7*24*time.Hour), at)
	msg := exec(t, tx, `INSERT INTO messages (thread_id, author_id, author_role, body, created_at)
		VALUES ($1, $2, 'seller', 'Send a deposit first', $3) RETURNING id::text`, thread, seller, at)
	exec(t, tx, `INSERT INTO message_reports (message_id, reporter_id, reason, reported_at)
		VALUES ($1, $2, 'asks for a deposit', $3) RETURNING reporter_id::text`, msg, buyer, at)

	deals, err := repo.Deals(ctx)
	if err != nil {
		t.Fatalf("Deals: %v", err)
	}
	var deal *Deal
	for i := range deals {
		if deals[i].ThreadID == thread {
			deal = &deals[i]
		}
	}
	if deal == nil {
		t.Fatal("deal not listed")
	}
	if deal.Title != "2018 VW Passat" || deal.AuctionState != "awaiting_completion" || deal.Price != 1520000 ||
		!deal.ReserveMet || deal.HasReserve || !deal.CurrentBuyer || deal.Reports != 1 ||
		deal.Buyer.Name != "Andrei" || deal.Buyer.Steps != 2 || deal.Seller.Steps != 0 ||
		deal.OrderStatus != "awaiting_fee" || deal.DeadlineAt.IsZero() {
		t.Errorf("deal: %+v", *deal)
	}
	reports, err := repo.DealReports(ctx, thread)
	if err != nil || len(reports) != 1 || reports[0].MessageID != msg || reports[0].ReporterRole != "buyer" ||
		reports[0].Reason != "asks for a deposit" {
		t.Errorf("DealReports: %+v, %v", reports, err)
	}
	if _, err := repo.DealReports(ctx, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Errorf("DealReports(bad id): %v", err)
	}

	// The users list, filtered to this test's accounts (the LIKE wildcard in the tag's
	// neighbourhood is escaped: "_" matches only itself).
	users, total, err := repo.Users(ctx, UserFilter{Query: "admin-andrei-" + tag, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(users) != 1 || users[0].ID != buyer || users[0].Name != "Andrei" {
		t.Fatalf("Users: %+v, %d, %v", users, total, err)
	}
	// A cancelled order alone (a moderator closed the deal for the seller's fault) is not a
	// back-out; a row in auction_backouts is.
	backedOut := func() int {
		t.Helper()
		users, _, err := repo.Users(ctx, UserFilter{Query: "admin-andrei-" + tag, Page: 1, PageSize: 10})
		if err != nil || len(users) != 1 {
			t.Fatalf("Users: %+v, %v", users, err)
		}
		return users[0].BackedOut
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET status = 'cancelled', cancelled_at = $2 WHERE auction_id = $1`, auctionID, at); err != nil {
		t.Fatal(err)
	}
	if n := backedOut(); n != 0 {
		t.Errorf("BackedOut with only a cancelled order = %d, want 0", n)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO auction_backouts (auction_id, buyer_id, by_moderator, backed_out_at)
		VALUES ($1, $2, false, $3)`, auctionID, buyer, at); err != nil {
		t.Fatal(err)
	}
	if n := backedOut(); n != 1 {
		t.Errorf("BackedOut after a back-out = %d, want 1", n)
	}
	if none, total, err := repo.Users(ctx, UserFilter{Query: "admin_andrei", Page: 1, PageSize: 10}); err != nil || total != 0 || len(none) != 0 {
		t.Errorf("escaped underscore matched: %+v, %d, %v", none, total, err)
	}
	if role, err := repo.UserRole(ctx, seller); err != nil || role != "user" {
		t.Errorf("UserRole: %q, %v", role, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, buyer); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UserRole(ctx, buyer); !errors.Is(err, ErrNotFound) {
		t.Errorf("UserRole(deleted): %v", err)
	}

	// The event log, newest first, paged by ID.
	for i := range 3 {
		payload, _ := json.Marshal(map[string]int{"n": i})
		if err := repo.LogEvent(ctx, "test.event", payload, at.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatalf("LogEvent: %v", err)
		}
	}
	events, err := repo.Events(ctx, 0, 2)
	if err != nil || len(events) != 2 || events[0].ID <= events[1].ID || string(events[0].Payload) != `{"n": 2}` {
		t.Fatalf("Events: %+v, %v", events, err)
	}
	older, err := repo.Events(ctx, events[1].ID, 2)
	if err != nil || len(older) == 0 || older[0].ID >= events[1].ID || !older[0].LoggedAt.Equal(at) {
		t.Errorf("older page: %+v, %v", older, err)
	}
}
