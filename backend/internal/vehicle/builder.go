package vehicle

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
)

// Builder pattern: CarListingBuilder assembles a CarListing step by step.
//
//   - Builder / ConcreteBuilder: *CarListingBuilder (Go needs no separate Builder interface
//     while there is one product; see docs/patterns.md).
//   - Product: CarListing (a catalog.Listing + a Car).
//   - Director: the code that knows the order of the steps: the sell-form service (later),
//     the VIN autofill (prefills make, model, year…), relisting from a template.
//
// The setters only record values, so a half-filled builder is fine (the sell form has four
// steps). Build validates everything at once, returns every problem in one ValidationError,
// derives the title and the category from the car, and hands the generic core to the
// catalog's factory for the listing type (Factory Method). Build doesn't change the builder:
// fix a field and call Build again.

// Limits checked by Build.
const (
	minYear       = 1950
	maxMileageKm  = 2_000_000
	minEngineCC   = 50
	maxEngineCC   = 10_000
	maxPowerHP    = 2_000
	maxMakeLen    = 40
	maxModelLen   = 60
	maxSectorLen  = 60
	maxHighlights = 100
	vinLength     = 17
)

// vinPattern: 17 characters, digits and capital letters except I, O and Q (ISO 3779). The
// check digit (position 9) is mandatory only in North America, so it isn't verified.
var vinPattern = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)

// CarListingBuilder collects a car listing's fields. Create it with NewCarListingBuilder.
type CarListingBuilder struct {
	cars        catalog.Category // the "cars" node of the category tree: body types are its leaves
	now         func() time.Time // for the newest allowed model year; time.Now outside tests
	listingType catalog.ListingType
	core        catalog.Core // seller and description; Build sets title and category
	prices      catalog.Prices
	car         Car
}

// NewCarListingBuilder returns an empty builder. cars is the Cars category (Composite node,
// e.g. root.Find("cars")); a car's body must be one of its leaves.
func NewCarListingBuilder(cars catalog.Category) *CarListingBuilder {
	return &CarListingBuilder{cars: cars, now: time.Now}
}

// Each setter records one step and returns the builder, so calls can be chained.

func (b *CarListingBuilder) Seller(userID string) *CarListingBuilder {
	b.core.SellerID = userID
	return b
}

// Sale sets how the car is sold: the listing type and its prices (minor units).
func (b *CarListingBuilder) Sale(t catalog.ListingType, p catalog.Prices) *CarListingBuilder {
	b.listingType, b.prices = t, p
	return b
}

// Schedule sets the auction window the seller proposes (zero = approval picks the default).
func (b *CarListingBuilder) Schedule(s catalog.Schedule) *CarListingBuilder {
	b.core.Schedule = s
	return b
}

func (b *CarListingBuilder) Make(name string) *CarListingBuilder {
	b.car.Make = name
	return b
}

func (b *CarListingBuilder) Model(name string) *CarListingBuilder {
	b.car.Model = name
	return b
}

func (b *CarListingBuilder) Year(year int) *CarListingBuilder {
	b.car.Year = year
	return b
}

func (b *CarListingBuilder) MileageKm(km int) *CarListingBuilder {
	b.car.MileageKm = km
	return b
}

func (b *CarListingBuilder) Fuel(f Fuel) *CarListingBuilder {
	b.car.Fuel = f
	return b
}

func (b *CarListingBuilder) Gearbox(g Gearbox) *CarListingBuilder {
	b.car.Gearbox = g
	return b
}

func (b *CarListingBuilder) Drivetrain(d Drivetrain) *CarListingBuilder {
	b.car.Drivetrain = d
	return b
}

// Body sets the body type by its category slug ("sedan", "suv"…).
func (b *CarListingBuilder) Body(slug string) *CarListingBuilder {
	b.car.Body = slug
	return b
}

// Engine sets displacement and power; cc is 0 for an electric car.
func (b *CarListingBuilder) Engine(cc, hp int) *CarListingBuilder {
	b.car.EngineCC, b.car.PowerHP = cc, hp
	return b
}

func (b *CarListingBuilder) Color(c Color) *CarListingBuilder {
	b.car.Color = c
	return b
}

func (b *CarListingBuilder) VIN(vin string) *CarListingBuilder {
	b.car.VIN = vin
	return b
}

func (b *CarListingBuilder) Steering(s Steering) *CarListingBuilder {
	b.car.Steering = s
	return b
}

// Location sets the region slug and the sector (Chișinău) or locality (elsewhere, optional).
func (b *CarListingBuilder) Location(region, sector string) *CarListingBuilder {
	b.car.Location = Location{Region: region, Sector: sector}
	return b
}

func (b *CarListingBuilder) Highlights(h string) *CarListingBuilder {
	b.car.Highlights = h
	return b
}

func (b *CarListingBuilder) Description(d string) *CarListingBuilder {
	b.core.Description = d
	return b
}

// Prefill copies what a VIN decoder knew into the builder and returns the JSON names of the
// fields it set (the VIN itself not counted). Known values replace what was there: the seller
// asked for autofill. Unknown (zero) values leave the builder's field alone. Nothing is
// validated here; Build does that as usual.
func (b *CarListingBuilder) Prefill(d DecodedVIN) []string {
	var filled []string
	set := func(field string, known bool, apply func()) {
		if known {
			apply()
			filled = append(filled, field)
		}
	}
	if d.VIN != "" {
		b.car.VIN = d.VIN
	}
	set("make", d.Make != "", func() { b.car.Make = d.Make })
	set("model", d.Model != "", func() { b.car.Model = d.Model })
	set("year", d.Year != 0, func() { b.car.Year = d.Year })
	set("fuel", d.Fuel != "", func() { b.car.Fuel = d.Fuel })
	set("gearbox", d.Gearbox != "", func() { b.car.Gearbox = d.Gearbox })
	set("drivetrain", d.Drivetrain != "", func() { b.car.Drivetrain = d.Drivetrain })
	set("body", d.Body != "", func() { b.car.Body = d.Body })
	set("engineCc", d.EngineCC != 0, func() { b.car.EngineCC = d.EngineCC })
	set("powerHp", d.PowerHP != 0, func() { b.car.PowerHP = d.PowerHP })
	return filled
}

// Build validates every field and returns the car listing, or a ValidationError listing every
// invalid field (car and catalog fields together).
func (b *CarListingBuilder) Build() (CarListing, error) {
	errs := ValidationError{}
	car := b.checkCar(errs) // a cleaned copy; b is not changed

	core := b.core // copy
	// The title is derived, so cars are always named the same way: "2018 Volkswagen Passat B8".
	core.Title = strings.TrimSpace(fmt.Sprintf("%d %s %s", car.Year, car.Make, car.Model))
	if id, ok := b.bodyCategory(car.Body); ok {
		core.CategoryID = id
	} else {
		errs["body"] = "must be a body type under Cars"
	}

	// A window being proposed must start in the future (the factory checks its shape).
	catalog.CheckScheduleStart(core.Schedule, b.now(), catalog.ValidationError(errs))

	listing, err := catalog.NewListing(b.listingType, core, b.prices) // Factory Method
	var cerr catalog.ValidationError
	switch {
	case errors.As(err, &cerr):
		for field, msg := range cerr {
			if field == "categoryId" { // set from the body, which already has its own error
				continue
			}
			errs[field] = msg
		}
	case err != nil:
		return CarListing{}, err
	}

	if err := errs.orNil(); err != nil {
		return CarListing{}, err
	}
	return CarListing{Listing: listing, Car: car}, nil
}

// bodyCategory returns the id of the body-type category with this slug, if it is a leaf under
// Cars. It only uses the Composite's Category interface.
func (b *CarListingBuilder) bodyCategory(slug string) (int32, bool) {
	if b.cars == nil || !slices.Contains(b.cars.LeafSlugs(), slug) {
		return 0, false
	}
	c, ok := b.cars.Find(slug)
	if !ok {
		return 0, false
	}
	return c.ID(), true
}

// checkCar validates the car fields into errs and returns the car with its text trimmed and
// the VIN upper-cased.
func (b *CarListingBuilder) checkCar(errs ValidationError) Car {
	c := b.car
	c.Make = strings.TrimSpace(c.Make)
	c.Model = strings.TrimSpace(c.Model)
	c.VIN = strings.ToUpper(strings.TrimSpace(c.VIN))
	c.Location.Region = strings.TrimSpace(c.Location.Region)
	c.Location.Sector = strings.TrimSpace(c.Location.Sector)
	c.Highlights = strings.TrimSpace(c.Highlights)

	checkText(errs, "make", c.Make, 1, maxMakeLen)
	checkText(errs, "model", c.Model, 1, maxModelLen)
	if maxYear := b.now().Year() + 1; c.Year < minYear || c.Year > maxYear { // next year's models are sold in autumn
		errs["year"] = fmt.Sprintf("must be between %d and %d", minYear, maxYear)
	}
	if c.MileageKm < 0 || c.MileageKm > maxMileageKm {
		errs["mileageKm"] = fmt.Sprintf("must be between 0 and %d", maxMileageKm)
	}
	checkEnum(errs, "fuel", c.Fuel, fuels)
	checkEnum(errs, "gearbox", c.Gearbox, gearboxes)
	checkEnum(errs, "drivetrain", c.Drivetrain, drivetrains)
	checkEnum(errs, "color", c.Color, colors)
	checkEnum(errs, "steering", c.Steering, steerings)

	switch {
	case c.Fuel == FuelElectric && c.EngineCC != 0:
		errs["engineCc"] = "must be 0 for an electric car"
	case c.Fuel != FuelElectric && (c.EngineCC < minEngineCC || c.EngineCC > maxEngineCC):
		errs["engineCc"] = fmt.Sprintf("must be between %d and %d", minEngineCC, maxEngineCC)
	}
	if c.PowerHP < 1 || c.PowerHP > maxPowerHP {
		errs["powerHp"] = fmt.Sprintf("must be between 1 and %d", maxPowerHP)
	}
	if _, ok := NormalizeVIN(c.VIN); !ok {
		errs["vin"] = fmt.Sprintf("must be %d letters and digits (no I, O or Q)", vinLength)
	}

	if _, ok := findRegion(regions, c.Location.Region); !ok {
		errs["region"] = "must be a region of Moldova"
	} else if c.Location.Region == RegionChisinau {
		if _, ok := findRegion(chisinauSectors, c.Location.Sector); !ok {
			errs["sector"] = "must be one of Chișinău's sectors"
		}
	} else {
		checkText(errs, "sector", c.Location.Sector, 0, maxSectorLen) // optional outside Chișinău
	}
	checkText(errs, "highlights", c.Highlights, 0, maxHighlights)
	return c
}

// checkText records an error if s isn't between min and max characters (runes).
func checkText(errs ValidationError, field, s string, min, max int) {
	if n := utf8.RuneCountInString(s); n < min || n > max {
		if min == 0 {
			errs[field] = fmt.Sprintf("must be at most %d characters", max)
		} else {
			errs[field] = fmt.Sprintf("must be %d to %d characters", min, max)
		}
	}
}

// checkEnum records an error if v isn't one of allowed. It is generic: one function for every
// string enum (Fuel, Gearbox…).
func checkEnum[T ~string](errs ValidationError, field string, v T, allowed []T) {
	if !slices.Contains(allowed, v) {
		errs[field] = fmt.Sprintf("must be one of %v", allowed)
	}
}
