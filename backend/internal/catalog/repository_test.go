package catalog

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// newTestTx returns a transaction that is rolled back when the test ends, so tests never leave
// rows behind. It needs a migrated database: set DATABASE_URL; without it the test is skipped.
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

// TestSeededCategoryTree reads the categories the migration seeded and builds the tree:
// Vehicles → Cars → the nine body types. Needs a migrated database (DATABASE_URL).
func TestSeededCategoryTree(t *testing.T) {
	ctx := context.Background()
	root, err := NewService(NewPostgresRepository(newTestTx(t), money.PlaceholderRates()), nil, nil, nil).Categories(ctx)
	if err != nil {
		t.Fatalf("Categories: %v", err)
	}

	top := root.Children()
	if len(top) == 0 || top[0].Slug() != "vehicles" {
		t.Fatalf("top level = %v, want vehicles first", slugs(top))
	}
	cars, ok := root.Find("cars")
	if !ok {
		t.Fatal(`Find("cars") found nothing`)
	}
	if got := slugs(top[0].Children()); !slices.Contains(got, "cars") {
		t.Errorf("vehicles children = %v, want cars among them", got)
	}
	want := []string{"sedan", "hatchback", "wagon", "suv", "coupe", "convertible", "minivan", "pickup", "van"}
	if got := cars.LeafSlugs(); !slices.Equal(got, want) {
		t.Errorf("cars.LeafSlugs() = %v, want %v", got, want)
	}
}

// TestPostgresRepositoryListings stores one listing of each type and loads it back: the row
// comes back as the same concrete product, with the same prices (NULLs for unused ones).
func TestPostgresRepositoryListings(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx, money.PlaceholderRates())
	ctx := context.Background()

	var sellerID string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('seller@example.md', 'x')
		RETURNING id::text`).Scan(&sellerID); err != nil {
		t.Fatalf("insert seller: %v", err)
	}
	var sedanID int32
	if err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE slug = 'sedan'`).Scan(&sedanID); err != nil {
		t.Fatalf("find sedan: %v", err)
	}
	core := Core{SellerID: sellerID, CategoryID: sedanID, Title: "Skoda Octavia 2018", Description: "One owner."}

	tests := []struct {
		typ    ListingType
		prices Prices
	}{
		{typ: TypeEnglishAuction, prices: Prices{Currency: money.EUR, Start: 500000}},
		{typ: TypeReserveAuction, prices: Prices{Currency: money.MDL, Start: 10000000, Reserve: 18000000}},
		{typ: TypeBuyItNow, prices: Prices{Currency: money.USD, Start: 900000, BuyNow: 1150000}},
	}
	for _, tt := range tests {
		t.Run(string(tt.typ), func(t *testing.T) {
			l, err := NewListing(tt.typ, core, tt.prices)
			if err != nil {
				t.Fatalf("NewListing: %v", err)
			}
			created, err := repo.CreateListing(ctx, l)
			if err != nil {
				t.Fatalf("CreateListing: %v", err)
			}
			if created.Core().ID == "" || created.Core().CreatedAt.IsZero() {
				t.Errorf("created core = %+v, want ID and CreatedAt set", created.Core())
			}

			got, err := repo.ListingByID(ctx, created.Core().ID)
			if err != nil {
				t.Fatalf("ListingByID: %v", err)
			}
			if typeName(got) != typeName(l) || got.Prices() != tt.prices || got.Core() != created.Core() {
				t.Errorf("loaded %s %+v %+v, want %s %+v %+v",
					typeName(got), got.Prices(), got.Core(), typeName(l), tt.prices, created.Core())
			}
		})
	}

	for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		if _, err := repo.ListingByID(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("ListingByID(%q) error = %v, want ErrNotFound", id, err)
		}
	}
}

// TestListingsPriceConstraint checks that the database rejects price combinations the
// factories would, even when the Go code is bypassed.
func TestListingsPriceConstraint(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	var sellerID string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('c@example.md', 'x')
		RETURNING id::text`).Scan(&sellerID); err != nil {
		t.Fatalf("insert seller: %v", err)
	}

	tests := []struct {
		name                   string
		typ                    string
		start, reserve, buyNow *int64
	}{
		{name: "reserve below start", typ: "reserve_auction", start: ptr(500), reserve: ptr(400)},
		{name: "english with reserve", typ: "english_auction", start: ptr(500), reserve: ptr(900)},
		{name: "buy-now without start price", typ: "buy_it_now", buyNow: ptr(900)},
		{name: "buy-now not above start", typ: "buy_it_now", start: ptr(500), buyNow: ptr(500)},
		{name: "buy-now with reserve", typ: "buy_it_now", start: ptr(500), reserve: ptr(700), buyNow: ptr(900)},
		{name: "auction without start", typ: "english_auction"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tx.Exec(ctx, `SAVEPOINT s`) // a failed statement aborts the transaction otherwise
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`) }()
			_, err = tx.Exec(ctx, `INSERT INTO listings (seller_id, category_id, type, title,
				start_price_minor, reserve_minor, buy_now_minor)
				SELECT $1, id, $2, 'x', $3, $4, $5 FROM categories WHERE slug = 'sedan'`,
				sellerID, tt.typ, tt.start, tt.reserve, tt.buyNow)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.ConstraintName != "listings_prices_match_type" {
				t.Errorf("error = %v, want a violation of listings_prices_match_type", err)
			}
		})
	}
}

func ptr(v int64) *int64 { return &v }
