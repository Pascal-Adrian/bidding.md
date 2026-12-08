package vehicle

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
)

// carsCategory is the Cars node of a small category tree (Composite from catalog).
func carsCategory() catalog.Category {
	return catalog.NewGroup(2, "cars", "Cars",
		catalog.NewLeaf(3, "sedan", "Sedan"), catalog.NewLeaf(4, "wagon", "Wagon"), catalog.NewLeaf(5, "suv", "SUV"))
}

// fixedNow pins "now" to 2026, so the newest allowed model year is 2027.
func fixedNow() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }

// window is an auction window starting startH hours after fixedNow and lasting lenH hours.
func window(startH, lenH int) catalog.Schedule {
	start := fixedNow().Add(time.Duration(startH) * time.Hour)
	return catalog.Schedule{StartsAt: start, EndsAt: start.Add(time.Duration(lenH) * time.Hour)}
}

// validBuilder returns a builder with every step done, as the sell form's director would.
func validBuilder() *CarListingBuilder {
	b := NewCarListingBuilder(carsCategory())
	b.now = fixedNow
	return b.
		Seller("0b9f8a4e-7c1d-4e8a-9a51-3c2f1d0e6b7a").
		Sale(catalog.TypeReserveAuction, catalog.Prices{Start: 1000000, Reserve: 1500000}).
		Make(" Volkswagen ").Model("Passat B8 Variant").Year(2018).MileageKm(148000).
		Fuel(FuelDiesel).Gearbox(GearboxAutomatic).Drivetrain(DrivetrainFWD).Body("wagon").
		Engine(1968, 150).Color(ColorGrey).VIN(" wvwzzz3czje123456 ").Steering(SteeringLeft).
		Location("chisinau", "botanica").
		Highlights("2.0 TDI, DSG, full service history, one owner").
		Description("Bought new in Germany, imported 2021.")
}

func TestBuildValidCarListing(t *testing.T) {
	cl, err := validBuilder().Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	core := cl.Listing.Core()
	if core.Title != "2018 Volkswagen Passat B8 Variant" {
		t.Errorf("title = %q, want it derived from year, make and model", core.Title)
	}
	if core.CategoryID != 4 {
		t.Errorf("category = %d, want 4 (the wagon leaf)", core.CategoryID)
	}
	if core.Description != "Bought new in Germany, imported 2021." {
		t.Errorf("description = %q", core.Description)
	}
	// The catalog's factory for the chosen type made the listing.
	if got := fmt.Sprintf("%T", cl.Listing); got != "*catalog.ReserveAuction" {
		t.Errorf("listing is %s, want *catalog.ReserveAuction", got)
	}

	if cl.Car.Make != "Volkswagen" || cl.Car.VIN != "WVWZZZ3CZJE123456" {
		t.Errorf("car not cleaned: make %q, VIN %q", cl.Car.Make, cl.Car.VIN)
	}
	want := Location{Region: "chisinau", Sector: "botanica"}
	if cl.Car.Location != want || cl.Car.Body != "wagon" || cl.Car.EngineCC != 1968 {
		t.Errorf("car = %+v", cl.Car)
	}
}

// TestBuildCollectsAllErrors: an empty builder reports every required field at once, car and
// catalog fields together, so the sell form can mark them all in one round trip.
func TestBuildCollectsAllErrors(t *testing.T) {
	b := NewCarListingBuilder(carsCategory())
	b.now = fixedNow
	_, err := b.Build()

	var verr ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	want := []string{"body", "color", "drivetrain", "engineCc", "fuel", "gearbox", "make", "model",
		"powerHp", "region", "sellerId", "steering", "type", "vin", "year"}
	if got := slices.Sorted(maps.Keys(verr)); !slices.Equal(got, want) {
		t.Errorf("invalid fields =\n%v\nwant\n%v", got, want)
	}
}

func TestBuildValidation(t *testing.T) {
	tests := []struct {
		name      string
		change    func(b *CarListingBuilder)
		wantField string // "" = must be valid
	}{
		{name: "year too old", change: func(b *CarListingBuilder) { b.Year(1949) }, wantField: "year"},
		{name: "next year's model is fine", change: func(b *CarListingBuilder) { b.Year(2027) }},
		{name: "year in two years", change: func(b *CarListingBuilder) { b.Year(2028) }, wantField: "year"},
		{name: "negative mileage", change: func(b *CarListingBuilder) { b.MileageKm(-1) }, wantField: "mileageKm"},
		{name: "new car, 0 km", change: func(b *CarListingBuilder) { b.MileageKm(0) }},
		{name: "unknown fuel", change: func(b *CarListingBuilder) { b.Fuel("steam") }, wantField: "fuel"},
		{name: "unknown colour", change: func(b *CarListingBuilder) { b.Color("pink") }, wantField: "color"},
		{name: "body not under cars", change: func(b *CarListingBuilder) { b.Body("cars") }, wantField: "body"},
		{name: "unknown body", change: func(b *CarListingBuilder) { b.Body("tractor") }, wantField: "body"},
		{name: "engine too small", change: func(b *CarListingBuilder) { b.Engine(10, 150) }, wantField: "engineCc"},
		{name: "no power", change: func(b *CarListingBuilder) { b.Engine(1968, 0) }, wantField: "powerHp"},
		{name: "electric with 0 cc", change: func(b *CarListingBuilder) { b.Fuel(FuelElectric).Engine(0, 204) }},
		{name: "electric with cc", change: func(b *CarListingBuilder) { b.Fuel(FuelElectric).Engine(1968, 204) }, wantField: "engineCc"},
		{name: "petrol with 0 cc", change: func(b *CarListingBuilder) { b.Fuel(FuelPetrol).Engine(0, 150) }, wantField: "engineCc"},
		{name: "VIN too short", change: func(b *CarListingBuilder) { b.VIN("WVWZZZ3CZJE12345") }, wantField: "vin"},
		{name: "VIN with O", change: func(b *CarListingBuilder) { b.VIN("WVWZZZ3CZJE12345O") }, wantField: "vin"},
		{name: "unknown region", change: func(b *CarListingBuilder) { b.Location("bucuresti", "") }, wantField: "region"},
		{name: "Chișinău needs a sector", change: func(b *CarListingBuilder) { b.Location("chisinau", "") }, wantField: "sector"},
		{name: "Chișinău unknown sector", change: func(b *CarListingBuilder) { b.Location("chisinau", "durlesti") }, wantField: "sector"},
		{name: "raion, no locality", change: func(b *CarListingBuilder) { b.Location("ialoveni", "") }},
		{name: "raion with locality", change: func(b *CarListingBuilder) { b.Location("ialoveni", "Costești") }},
		{name: "locality too long", change: func(b *CarListingBuilder) { b.Location("ialoveni", strings.Repeat("a", 61)) }, wantField: "sector"},
		{name: "highlights too long", change: func(b *CarListingBuilder) { b.Highlights(strings.Repeat("ă", 101)) }, wantField: "highlights"},
		{name: "no highlights", change: func(b *CarListingBuilder) { b.Highlights("") }},
		{name: "make too long", change: func(b *CarListingBuilder) { b.Make(strings.Repeat("a", 41)) }, wantField: "make"},
		// Catalog rules come back through the same error.
		{name: "reserve below start", change: func(b *CarListingBuilder) {
			b.Sale(catalog.TypeReserveAuction, catalog.Prices{Start: 100, Reserve: 50})
		}, wantField: "reservePrice"},
		{name: "bad currency", change: func(b *CarListingBuilder) {
			b.Sale(catalog.TypeBuyItNow, catalog.Prices{Currency: "RON", Start: 50, BuyNow: 100})
		}, wantField: "currency"},
		// The proposed auction window: the shape is catalog's rule, the future start the builder's.
		{name: "proposed window", change: func(b *CarListingBuilder) { b.Schedule(window(24, 7*24)) }},
		{name: "window starting in the past", change: func(b *CarListingBuilder) { b.Schedule(window(-1, 7*24)) }, wantField: "startsAt"},
		{name: "window too short", change: func(b *CarListingBuilder) { b.Schedule(window(24, 1)) }, wantField: "endsAt"},
		{name: "window on buy-it-now", change: func(b *CarListingBuilder) {
			b.Sale(catalog.TypeBuyItNow, catalog.Prices{Start: 50, BuyNow: 100}).Schedule(window(24, 7*24))
		}},
		{name: "buy-now price with a reserve", change: func(b *CarListingBuilder) {
			b.Sale(catalog.TypeBuyItNow, catalog.Prices{Start: 50, Reserve: 80, BuyNow: 100})
		}, wantField: "reservePrice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := validBuilder()
			tt.change(b)
			_, err := b.Build()
			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("Build: %v, want valid", err)
				}
				return
			}
			var verr ValidationError
			if !errors.As(err, &verr) || len(verr) != 1 || verr[tt.wantField] == "" {
				t.Errorf("error = %v, want only %q invalid", err, tt.wantField)
			}
		})
	}
}

// TestBuildPerListingType: the same car built for each sale type gets that type's product
// from the catalog's factory.
func TestBuildPerListingType(t *testing.T) {
	tests := []struct {
		typ    catalog.ListingType
		prices catalog.Prices
		want   string
	}{
		{catalog.TypeEnglishAuction, catalog.Prices{Start: 800000}, "*catalog.EnglishAuction"},
		{catalog.TypeReserveAuction, catalog.Prices{Start: 800000, Reserve: 1200000}, "*catalog.ReserveAuction"},
		{catalog.TypeBuyItNow, catalog.Prices{Start: 800000, BuyNow: 1400000}, "*catalog.BuyItNow"},
	}
	for _, tt := range tests {
		t.Run(string(tt.typ), func(t *testing.T) {
			cl, err := validBuilder().Sale(tt.typ, tt.prices).Build()
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if got := fmt.Sprintf("%T", cl.Listing); got != tt.want {
				t.Errorf("listing is %s, want %s", got, tt.want)
			}
		})
	}
}

// TestBuildLeavesBuilderUnchanged: a failed Build can be fixed and retried, and two Builds
// from one builder give independent results.
func TestBuildLeavesBuilderUnchanged(t *testing.T) {
	b := validBuilder().VIN("bad")
	if _, err := b.Build(); err == nil {
		t.Fatal("Build with a bad VIN succeeded")
	}
	first, err := b.VIN("WVWZZZ3CZJE123456").Build()
	if err != nil {
		t.Fatalf("Build after fixing the VIN: %v", err)
	}
	second, err := b.Year(2019).Build()
	if err != nil {
		t.Fatalf("second Build: %v", err)
	}
	if first.Car.Year != 2018 || first.Listing.Core().Title != "2018 Volkswagen Passat B8 Variant" {
		t.Errorf("first listing changed after the builder was reused: %+v", first.Car)
	}
	if second.Car.Year != 2019 {
		t.Errorf("second year = %d, want 2019", second.Car.Year)
	}
}

func TestBuildWithoutCategories(t *testing.T) {
	b := NewCarListingBuilder(nil)
	if _, err := b.Build(); err == nil {
		t.Fatal("Build without a category tree succeeded")
	}
}
