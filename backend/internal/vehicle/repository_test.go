package vehicle

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// testDB holds a transaction that is rolled back when the test ends, a seller, and the Cars
// node of the seeded category tree. Needs a migrated database (DATABASE_URL), else it skips.
type testDB struct {
	tx       pgx.Tx
	sellerID string
	cars     catalog.Category
}

// newTestRepo is the vehicle repository wired to catalog's, as cmd/api does it.
func newTestRepo(db DB) *PostgresRepository {
	return NewPostgresRepository(db, func(db DB) ListingStore { return catalog.NewPostgresRepository(db, money.PlaceholderRates()) })
}

func newTestDB(t *testing.T) testDB {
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

	var sellerID string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('seller@example.md', 'x')
		RETURNING id::text`).Scan(&sellerID); err != nil {
		t.Fatalf("insert seller: %v", err)
	}
	root, err := catalog.NewService(catalog.NewPostgresRepository(tx, money.PlaceholderRates()), nil, nil, nil).Categories(ctx)
	if err != nil {
		t.Fatalf("categories: %v", err)
	}
	cars, ok := root.Find("cars")
	if !ok {
		t.Fatal("seeded tree has no cars category")
	}
	return testDB{tx: tx, sellerID: sellerID, cars: cars}
}

// build makes a valid car listing on the real category tree; change adjusts the builder.
func (d testDB) build(t *testing.T, change func(b *CarListingBuilder)) CarListing {
	t.Helper()
	b := validBuilder()
	b.cars = d.cars
	b.Seller(d.sellerID)
	if change != nil {
		change(b)
	}
	cl, err := b.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return cl
}

func TestPostgresRepositoryCarListings(t *testing.T) {
	d := newTestDB(t)
	repo := newTestRepo(d.tx)
	ctx := context.Background()

	tests := []struct {
		name   string
		change func(b *CarListingBuilder)
	}{
		{name: "reserve auction, Chișinău", change: nil},
		{name: "electric buy-now outside Chișinău, no highlights", change: func(b *CarListingBuilder) {
			b.Sale(catalog.TypeBuyItNow, catalog.Prices{Currency: "USD", Start: 2000000, BuyNow: 2900000}).
				Make("Tesla").Model("Model 3 Long Range").Year(2021).Fuel(FuelElectric).Engine(0, 440).
				Drivetrain(DrivetrainAWD).Body("sedan").Color(ColorWhite).Location("ialoveni", "").Highlights("")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cl := d.build(t, tt.change)
			created, err := repo.CreateCarListing(ctx, cl)
			if err != nil {
				t.Fatalf("CreateCarListing: %v", err)
			}
			id := created.Listing.Core().ID
			if id == "" || created.Car != cl.Car {
				t.Fatalf("created = %+v, want an ID and the same car %+v", created, cl.Car)
			}

			got, err := repo.CarListingByID(ctx, id)
			if err != nil {
				t.Fatalf("CarListingByID: %v", err)
			}
			if got.Car != cl.Car {
				t.Errorf("loaded car =\n%+v\nwant\n%+v", got.Car, cl.Car)
			}
			if got.Listing.Core() != created.Listing.Core() || got.Listing.Prices() != created.Listing.Prices() {
				t.Errorf("loaded listing %+v %+v, want %+v %+v", got.Listing.Core(), got.Listing.Prices(),
					created.Listing.Core(), created.Listing.Prices())
			}
		})
	}
}

// TestCreateCarListingIsAtomic: when the car row is rejected, the listing row is rolled back.
func TestCreateCarListingIsAtomic(t *testing.T) {
	d := newTestDB(t)
	ctx := context.Background()

	cl := d.build(t, nil)
	cl.Car.VIN = "not a vin" // bypasses Build's check, so only the database refuses it
	if _, err := newTestRepo(d.tx).CreateCarListing(ctx, cl); err == nil {
		t.Fatal("CreateCarListing with a bad VIN succeeded")
	}

	var n int
	if err := d.tx.QueryRow(ctx, `SELECT count(*) FROM listings WHERE seller_id = $1`, d.sellerID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d listings left behind, want 0", n)
	}
}

func TestCarListingByIDNotFound(t *testing.T) {
	d := newTestDB(t)
	repo := newTestRepo(d.tx)
	ctx := context.Background()

	// A listing stored without a car is not a car listing.
	l, err := catalog.NewListing(catalog.TypeEnglishAuction,
		catalog.Core{SellerID: d.sellerID, CategoryID: d.cars.ID(), Title: "No car"}, catalog.Prices{Start: 100})
	if err != nil {
		t.Fatal(err)
	}
	bare, err := catalog.NewPostgresRepository(d.tx, money.PlaceholderRates()).CreateListing(ctx, l)
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{bare.Core().ID, "00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		if _, err := repo.CarListingByID(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("CarListingByID(%q) error = %v, want ErrNotFound", id, err)
		}
	}
}

// TestCarsConstraints: the database rejects what Build would, even when Go is bypassed.
func TestCarsConstraints(t *testing.T) {
	d := newTestDB(t)
	ctx := context.Background()
	created, err := catalog.NewPostgresRepository(d.tx, money.PlaceholderRates()).CreateListing(ctx, d.build(t, nil).Listing)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name           string
		fuel           string
		engineCC       int
		vin            string
		year           int
		wantConstraint string
	}{
		{name: "electric with cc", fuel: "electric", engineCC: 1968, vin: "WVWZZZ3CZJE123456", year: 2018, wantConstraint: "cars_engine_matches_fuel"},
		{name: "petrol without cc", fuel: "petrol", engineCC: 0, vin: "WVWZZZ3CZJE123456", year: 2018, wantConstraint: "cars_engine_matches_fuel"},
		{name: "VIN with O", fuel: "diesel", engineCC: 1968, vin: "WVWZZZ3CZJE12345O", year: 2018, wantConstraint: "cars_vin_check"},
		{name: "lower-case VIN", fuel: "diesel", engineCC: 1968, vin: "wvwzzz3czje123456", year: 2018, wantConstraint: "cars_vin_check"},
		{name: "year too old", fuel: "diesel", engineCC: 1968, vin: "WVWZZZ3CZJE123456", year: 1900, wantConstraint: "cars_year_check"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := d.tx.Exec(ctx, `SAVEPOINT s`); err != nil { // a failed statement aborts the transaction otherwise
				t.Fatal(err)
			}
			defer func() { _, _ = d.tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`) }()
			_, err := d.tx.Exec(ctx, `INSERT INTO cars (listing_id, make, model, year, mileage_km, fuel, gearbox,
				drivetrain, engine_cc, power_hp, color, vin, steering, region)
				VALUES ($1, 'VW', 'Golf', $2, 1000, $3, 'manual', 'fwd', $4, 110, 'red', $5, 'left', 'orhei')`,
				created.Core().ID, tt.year, tt.fuel, tt.engineCC, tt.vin)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.ConstraintName != tt.wantConstraint {
				t.Errorf("error = %v, want a violation of %s", err, tt.wantConstraint)
			}
		})
	}
}
