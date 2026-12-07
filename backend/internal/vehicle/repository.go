package vehicle

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// DB is what the repository needs from Postgres: queries (dbgen.DBTX) and transactions.
// *pgxpool.Pool, *pgx.Conn and pgx.Tx all have both; on a pgx.Tx, Begin makes a savepoint.
type DB interface {
	dbgen.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository implements Repository with a ListingStore for the listings row and the
// sqlc queries in db/queries/cars.sql for the cars row.
type PostgresRepository struct {
	db       DB
	listings ListingStoreOn
}

// NewPostgresRepository works on a pool, a connection or a transaction. listings gives the
// store for the listings row on db or on a transaction (catalog's repository, in cmd/api).
func NewPostgresRepository(db DB, listings ListingStoreOn) *PostgresRepository {
	return &PostgresRepository{db: db, listings: listings}
}

var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) CreateCarListing(ctx context.Context, cl CarListing) (CarListing, error) {
	var created CarListing
	// One transaction for both rows: if the car can't be stored, the listing isn't either.
	// BeginFunc commits when the function returns nil and rolls back otherwise.
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		listing, err := r.listings(tx).CreateListing(ctx, cl.Listing)
		if err != nil {
			return err
		}
		var listingID pgtype.UUID
		if err := listingID.Scan(listing.Core().ID); err != nil {
			return fmt.Errorf("listing id: %w", err)
		}
		c := cl.Car
		row, err := dbgen.New(tx).CreateCar(ctx, dbgen.CreateCarParams{
			ListingID:  listingID,
			Make:       c.Make,
			Model:      c.Model,
			Year:       int32(c.Year),
			MileageKm:  int32(c.MileageKm),
			Fuel:       dbgen.CarFuel(c.Fuel),
			Gearbox:    dbgen.CarGearbox(c.Gearbox),
			Drivetrain: dbgen.CarDrivetrain(c.Drivetrain),
			EngineCc:   int32(c.EngineCC),
			PowerHp:    int32(c.PowerHP),
			Color:      dbgen.CarColor(c.Color),
			Vin:        c.VIN,
			Steering:   dbgen.CarSteering(c.Steering),
			Region:     c.Location.Region,
			Sector:     c.Location.Sector,
			Highlights: c.Highlights,
		})
		if err != nil {
			return fmt.Errorf("insert car: %w", err)
		}
		created = CarListing{Listing: listing, Car: toCar(row, c.Body)}
		return nil
	})
	if err != nil {
		return CarListing{}, fmt.Errorf("vehicle: create car listing: %w", err)
	}
	return created, nil
}

func (r *PostgresRepository) CarListingByID(ctx context.Context, listingID string) (CarListing, error) {
	listing, err := r.listings(r.db).ListingByID(ctx, listingID)
	if errors.Is(err, catalog.ErrNotFound) {
		return CarListing{}, ErrNotFound
	}
	if err != nil {
		return CarListing{}, fmt.Errorf("vehicle: get car listing: %w", err)
	}

	var id pgtype.UUID
	if err := id.Scan(listing.Core().ID); err != nil {
		return CarListing{}, fmt.Errorf("vehicle: get car listing: %w", err)
	}
	row, err := dbgen.New(r.db).GetCar(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) { // a listing, but not a car listing
		return CarListing{}, ErrNotFound
	}
	if err != nil {
		return CarListing{}, fmt.Errorf("vehicle: get car: %w", err)
	}
	return CarListing{Listing: listing, Car: toCar(row.Car, row.Body)}, nil
}

// toCar converts a sqlc row into the domain type. body is the listing's category slug.
func toCar(row dbgen.Car, body string) Car {
	return Car{
		Make:       row.Make,
		Model:      row.Model,
		Year:       int(row.Year),
		MileageKm:  int(row.MileageKm),
		Fuel:       Fuel(row.Fuel),
		Gearbox:    Gearbox(row.Gearbox),
		Drivetrain: Drivetrain(row.Drivetrain),
		Body:       body,
		EngineCC:   int(row.EngineCc),
		PowerHP:    int(row.PowerHp),
		Color:      Color(row.Color),
		VIN:        row.Vin,
		Steering:   Steering(row.Steering),
		Location:   Location{Region: row.Region, Sector: row.Sector},
		Highlights: row.Highlights,
	}
}

func (r *PostgresRepository) UpdateCarListing(ctx context.Context, listingID string, cl CarListing) (CarListing, error) {
	var updated CarListing
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		listing, err := r.listings(tx).UpdateListing(ctx, listingID, cl.Listing)
		if err != nil {
			return err
		}
		var id pgtype.UUID
		if err := id.Scan(listing.Core().ID); err != nil {
			return fmt.Errorf("listing id: %w", err)
		}
		c := cl.Car
		n, err := dbgen.New(tx).UpdateCar(ctx, dbgen.UpdateCarParams{
			ListingID:  id,
			Make:       c.Make,
			Model:      c.Model,
			Year:       int32(c.Year),
			MileageKm:  int32(c.MileageKm),
			Fuel:       dbgen.CarFuel(c.Fuel),
			Gearbox:    dbgen.CarGearbox(c.Gearbox),
			Drivetrain: dbgen.CarDrivetrain(c.Drivetrain),
			EngineCc:   int32(c.EngineCC),
			PowerHp:    int32(c.PowerHP),
			Color:      dbgen.CarColor(c.Color),
			Vin:        c.VIN,
			Steering:   dbgen.CarSteering(c.Steering),
			Region:     c.Location.Region,
			Sector:     c.Location.Sector,
			Highlights: c.Highlights,
		})
		if err != nil {
			return fmt.Errorf("update car: %w", err)
		}
		if n == 0 { // a listing without a car row isn't a car listing
			return catalog.ErrNotFound
		}
		updated = CarListing{Listing: listing, Car: c}
		return nil
	})
	if errors.Is(err, catalog.ErrNotFound) {
		return CarListing{}, ErrNotFound
	}
	if err != nil {
		return CarListing{}, fmt.Errorf("vehicle: update car listing: %w", err)
	}
	return updated, nil
}

func (r *PostgresRepository) CarListingsBySeller(ctx context.Context, sellerID string) ([]CarListing, error) {
	listings, err := r.listings(r.db).ListingsBySeller(ctx, sellerID)
	if err != nil {
		return nil, fmt.Errorf("vehicle: list car listings: %w", err)
	}
	if len(listings) == 0 {
		return nil, nil
	}
	ids := make([]pgtype.UUID, len(listings))
	for i, l := range listings {
		if err := ids[i].Scan(l.Core().ID); err != nil {
			return nil, fmt.Errorf("vehicle: list car listings: %w", err)
		}
	}
	rows, err := dbgen.New(r.db).ListCarsByListingIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("vehicle: list cars: %w", err)
	}
	cars := make(map[string]Car, len(rows))
	for _, row := range rows {
		cars[row.Car.ListingID.String()] = toCar(row.Car, row.Body)
	}
	out := make([]CarListing, 0, len(listings))
	for _, l := range listings { // keep the listings' order (newest first)
		if car, ok := cars[l.Core().ID]; ok {
			out = append(out, CarListing{Listing: l, Car: car})
		}
	}
	return out, nil
}
