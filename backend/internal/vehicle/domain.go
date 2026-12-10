// Package vehicle owns what makes a listing a car: its attributes (make, model, year, mileage,
// engine, VIN, location…) and CarListingBuilder, which assembles a car listing step by step on
// top of the catalog's generic core. catalog knows nothing about cars; vehicle depends on
// catalog's exported API, never the other way round.
package vehicle

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
)

// Fuel is what the engine runs on.
type Fuel string

const (
	FuelPetrol       Fuel = "petrol"
	FuelDiesel       Fuel = "diesel"
	FuelLPG          Fuel = "lpg" // petrol + LPG, common in Moldova
	FuelHybrid       Fuel = "hybrid"
	FuelPlugInHybrid Fuel = "plug_in_hybrid"
	FuelElectric     Fuel = "electric"
)

// Gearbox is the transmission type. DSG, CVT and robotised gearboxes count as automatic.
type Gearbox string

const (
	GearboxManual    Gearbox = "manual"
	GearboxAutomatic Gearbox = "automatic"
)

// Drivetrain is which wheels are driven.
type Drivetrain string

const (
	DrivetrainFWD Drivetrain = "fwd"
	DrivetrainRWD Drivetrain = "rwd"
	DrivetrainAWD Drivetrain = "awd"
)

// Steering is the side of the steering wheel. Right-hand drive cars are legal but worth less,
// so buyers filter on it.
type Steering string

const (
	SteeringLeft  Steering = "left"
	SteeringRight Steering = "right"
)

// Color is the exterior colour, from a fixed list so it can be filtered.
type Color string

const (
	ColorBlack  Color = "black"
	ColorWhite  Color = "white"
	ColorSilver Color = "silver"
	ColorGrey   Color = "grey"
	ColorBlue   Color = "blue"
	ColorRed    Color = "red"
	ColorGreen  Color = "green"
	ColorBrown  Color = "brown"
	ColorBeige  Color = "beige"
	ColorYellow Color = "yellow"
	ColorOrange Color = "orange"
	ColorOther  Color = "other"
)

// The allowed values of each enum, for validation and error messages.
var (
	fuels       = []Fuel{FuelPetrol, FuelDiesel, FuelLPG, FuelHybrid, FuelPlugInHybrid, FuelElectric}
	gearboxes   = []Gearbox{GearboxManual, GearboxAutomatic}
	drivetrains = []Drivetrain{DrivetrainFWD, DrivetrainRWD, DrivetrainAWD}
	steerings   = []Steering{SteeringLeft, SteeringRight}
	colors      = []Color{ColorBlack, ColorWhite, ColorSilver, ColorGrey, ColorBlue, ColorRed,
		ColorGreen, ColorBrown, ColorBeige, ColorYellow, ColorOrange, ColorOther}
)

// Location is where the car can be seen: a region (raion or municipality, see regions.go) and,
// inside it, a sector or locality. Shown as "Chișinău, Botanica".
type Location struct {
	Region string // slug from regions, e.g. "chisinau", "ialoveni"
	Sector string // Chișinău: one of its five sectors (slug); elsewhere: optional town or village
}

// Car is the car-specific part of a listing. There is deliberately no customs field: every car
// sold on the platform is customs-cleared and its price includes it.
type Car struct {
	Make       string
	Model      string // with generation/trim, e.g. "Passat B8 Variant"
	Year       int
	MileageKm  int
	Fuel       Fuel
	Gearbox    Gearbox
	Drivetrain Drivetrain
	Body       string // slug of a body-type category under Cars (catalog), e.g. "sedan"
	EngineCC   int    // 0 for electric cars
	PowerHP    int
	Color      Color
	VIN        string // 17 characters, upper-case
	Steering   Steering
	Location   Location
	Highlights string // one short line shown under the title, e.g. "2.0 TDI, DSG, one owner"
}

// CarListing is what CarListingBuilder builds: a catalog listing (generic core, type, prices),
// made by the catalog's factory for its type, plus the car.
type CarListing struct {
	Listing catalog.Listing
	Car     Car
}

// CloneForRelist is the car listing as a new draft (Prototype): the listing is cloned by
// catalog.CloneForRelist, the car is a value, so assigning it copies it.
func (cl CarListing) CloneForRelist() CarListing {
	return CarListing{Listing: catalog.CloneForRelist(cl.Listing), Car: cl.Car}
}

// ListingStore is what the vehicle repository needs from the catalog module to store a car
// listing's generic core (the listings row). It is a port owned by vehicle: catalog's
// PostgresRepository implements it, and cmd/api connects the two, so vehicle never builds
// catalog's persistence itself. Errors are catalog's (catalog.ErrNotFound for no row).
type ListingStore interface {
	CreateListing(ctx context.Context, l catalog.Listing) (catalog.Listing, error)
	UpdateListing(ctx context.Context, id string, l catalog.Listing) (catalog.Listing, error)
	ListingByID(ctx context.Context, id string) (catalog.Listing, error)
	ListingsBySeller(ctx context.Context, sellerID string) ([]catalog.Listing, error)
}

// ListingStoreOn returns a ListingStore that works on db: the pool, or the transaction the cars
// row is written in, so both rows commit or roll back together.
type ListingStoreOn func(db DB) ListingStore

// Repository stores car listings. PostgresRepository implements it.
type Repository interface {
	// CreateCarListing stores the listing and its car together (all or nothing) and returns
	// the car listing with the listing's ID and CreatedAt set.
	CreateCarListing(ctx context.Context, cl CarListing) (CarListing, error)
	// CarListingByID returns the car listing, or ErrNotFound (also for a listing without a car).
	CarListingByID(ctx context.Context, listingID string) (CarListing, error)
	// UpdateCarListing replaces the listing row and the car row together, if the listing's
	// seller owns it and it is editable; otherwise ErrNotFound.
	UpdateCarListing(ctx context.Context, listingID string, cl CarListing) (CarListing, error)
	// CarListingsBySeller returns the seller's car listings, newest first.
	CarListingsBySeller(ctx context.Context, sellerID string) ([]CarListing, error)
}

// ErrNotFound means there is no car listing with that ID.
var ErrNotFound = errors.New("vehicle: car listing not found")

// ValidationError maps a JSON field name to what is wrong with it. It is an error. Build
// returns one ValidationError with the car's fields and the catalog's fields together.
type ValidationError map[string]string

func (e ValidationError) Error() string {
	var b strings.Builder
	b.WriteString("vehicle: invalid car listing:")
	for _, field := range slices.Sorted(maps.Keys(e)) { // sorted, so the message is stable
		fmt.Fprintf(&b, " %s %s;", field, e[field])
	}
	return b.String()
}

// orNil returns nil for an empty map, so callers can write `return errs.orNil()`.
func (e ValidationError) orNil() error {
	if len(e) == 0 {
		return nil
	}
	return e
}
