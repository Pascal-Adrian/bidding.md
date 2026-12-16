package notification

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// newTestTx returns a transaction that is rolled back when the test ends. It needs a migrated
// database (TestMain migrates); without DATABASE_URL the test is skipped.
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

// fixture is a seller, two other users, and one listing with its auction.
type fixture struct {
	seller, ana, ion     string
	listingID, auctionID string
}

func insertFixture(t *testing.T, tx pgx.Tx) fixture {
	t.Helper()
	ctx := context.Background()
	tag := strings.ToLower(rand.Text())
	var f fixture
	for i, id := range []*string{&f.seller, &f.ana, &f.ion} {
		email := "notification-" + tag + "-" + string(rune('a'+i)) + "@example.md"
		if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`, email).Scan(id); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	if err := tx.QueryRow(ctx, `INSERT INTO listings (seller_id, category_id, type, title, currency,
			start_price_minor, price_eur_minor, status)
		VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'), 'english_auction', '2016 VW Passat',
			'EUR', 500000, 500000, 'approved')
		RETURNING id::text`, f.seller).Scan(&f.listingID); err != nil {
		t.Fatalf("insert listing: %v", err)
	}
	now := time.Now()
	if err := tx.QueryRow(ctx, `INSERT INTO auctions (listing_id, starts_at, ends_at) VALUES ($1, $2, $3) RETURNING id::text`,
		f.listingID, now, now.Add(time.Hour)).Scan(&f.auctionID); err != nil {
		t.Fatalf("insert auction: %v", err)
	}
	return f
}

func TestPostgresRepository(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx)
	f := insertFixture(t, tx)
	ctx := context.Background()
	at := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)

	create := func(userID string, kind Kind) Notification {
		t.Helper()
		n, err := repo.Create(ctx, Notification{ID: uuid.NewV7().String(), UserID: userID, Kind: kind, Role: RoleBidder,
			AuctionID: f.auctionID, ListingID: f.listingID, Amount: money.Money{Amount: 600000, Currency: money.EUR}, CreatedAt: at})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		return n
	}

	first := create(f.ana, KindOutbid)
	if first.ListingTitle != "2016 VW Passat" || first.Amount.Amount != 600000 || !first.CreatedAt.Equal(at) || !first.ReadAt.IsZero() {
		t.Errorf("Create returned %+v; want the listing's title, the amount, unread", first)
	}
	second := create(f.ana, KindOutbid)
	third := create(f.ana, KindSecondChanceOffer)
	create(f.ion, KindOutbid) // someone else's: never in ana's list

	t.Run("unknown listing", func(t *testing.T) {
		_, err := repo.Create(ctx, Notification{ID: uuid.NewV7().String(), UserID: f.ana, Kind: KindOutbid, Role: RoleBidder,
			AuctionID: f.auctionID, ListingID: uuid.NewV7().String(), Amount: first.Amount, CreatedAt: at})
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})

	t.Run("same ID twice", func(t *testing.T) {
		// In a savepoint: the failed insert aborts it, not the test's transaction.
		sp, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer sp.Rollback(ctx)
		again := first
		if _, err := NewPostgresRepository(sp).Create(ctx, again); !errors.Is(err, ErrAlreadyStored) {
			t.Errorf("error = %v, want ErrAlreadyStored", err)
		}
	})

	t.Run("list newest first, with a cursor", func(t *testing.T) {
		page, err := repo.List(ctx, f.ana, "", 2)
		if err != nil || len(page) != 2 || page[0].ID != third.ID || page[1].ID != second.ID {
			t.Fatalf("first page = %v, %v; want [third second]", ids(page), err)
		}
		page, err = repo.List(ctx, f.ana, page[1].ID, 2)
		if err != nil || len(page) != 1 || page[0].ID != first.ID {
			t.Errorf("second page = %v, %v; want [first]", ids(page), err)
		}
	})

	t.Run("mark read", func(t *testing.T) {
		if n, _ := repo.CountUnread(ctx, f.ana); n != 3 {
			t.Fatalf("CountUnread = %d, want 3", n)
		}
		readAt := at.Add(time.Hour)
		if err := repo.MarkRead(ctx, f.ana, first.ID, readAt); err != nil {
			t.Fatalf("MarkRead: %v", err)
		}
		if err := repo.MarkRead(ctx, f.ana, first.ID, readAt.Add(time.Hour)); err != nil {
			t.Errorf("MarkRead again: %v, want nil (idempotent)", err)
		}
		if err := repo.MarkRead(ctx, f.ion, second.ID, readAt); !errors.Is(err, ErrNotFound) {
			t.Errorf("MarkRead of someone else's = %v, want ErrNotFound", err)
		}
		if n, _ := repo.CountUnread(ctx, f.ana); n != 2 {
			t.Errorf("CountUnread = %d, want 2", n)
		}
		page, _ := repo.List(ctx, f.ana, "", 10)
		if got := page[2]; !got.ReadAt.Equal(readAt) {
			t.Errorf("read_at = %v, want the first read time %v", got.ReadAt, readAt)
		}
	})

	t.Run("mark all read", func(t *testing.T) {
		n, err := repo.MarkAllRead(ctx, f.ana, at.Add(3*time.Hour))
		if err != nil || n != 2 {
			t.Errorf("MarkAllRead = %d, %v; want 2", n, err)
		}
		if n, _ := repo.CountUnread(ctx, f.ana); n != 0 {
			t.Errorf("CountUnread = %d, want 0", n)
		}
		if n, _ := repo.CountUnread(ctx, f.ion); n != 1 {
			t.Errorf("ion's CountUnread = %d, want 1 (untouched)", n)
		}
	})

	// Migration 00030's kinds, with and without an amount.
	t.Run("deal kinds", func(t *testing.T) {
		withAmount := []Kind{KindNegotiationOffer, KindSecondChanceAccepted}
		without := []Kind{KindAuctionUnsold, KindDealDeclined, KindDealExpired, KindDealClosed}
		for _, kind := range withAmount {
			if n := create(f.ion, kind); n.Kind != kind || n.Amount != first.Amount {
				t.Errorf("stored %+v, want kind %s with its amount", n, kind)
			}
		}
		for _, kind := range without {
			n, err := repo.Create(ctx, Notification{ID: uuid.NewV7().String(), UserID: f.ion, Kind: kind, Role: RoleSeller,
				AuctionID: f.auctionID, ListingID: f.listingID, CreatedAt: at})
			if err != nil || n.Kind != kind || n.Amount != (money.Money{}) {
				t.Errorf("Create(%s) = %+v, %v; want it stored without an amount", kind, n, err)
			}
		}
	})
}

func ids(ns []Notification) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.ID
	}
	return out
}
