package vinmock

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle"
)

// TestAdapterDecode: the provider's key/value strings come out as typed vehicle fields.
func TestAdapterDecode(t *testing.T) {
	tests := []struct {
		name string
		vin  string
		want vehicle.DecodedVIN
	}{
		{name: "diesel wagon, DCT", vin: "WVWZZZ3CZJE123456", want: vehicle.DecodedVIN{
			VIN: "WVWZZZ3CZJE123456", Make: "Volkswagen", Model: "Passat B8 Variant", Year: 2018,
			Fuel: vehicle.FuelDiesel, Gearbox: vehicle.GearboxAutomatic, Drivetrain: vehicle.DrivetrainFWD,
			Body: "wagon", EngineCC: 1968, PowerHP: 150,
		}},
		{name: "electric: no displacement", vin: "5YJ3E7EB2MF123456", want: vehicle.DecodedVIN{
			VIN: "5YJ3E7EB2MF123456", Make: "Tesla", Model: "Model 3 Long Range", Year: 2021,
			Fuel: vehicle.FuelElectric, Gearbox: vehicle.GearboxAutomatic, Drivetrain: vehicle.DrivetrainAWD,
			Body: "sedan", PowerHP: 440,
		}},
		{name: "LPG, manual, no power figure", vin: "UU1HSDACN45123456", want: vehicle.DecodedVIN{
			VIN: "UU1HSDACN45123456", Make: "Dacia", Model: "Logan", Year: 2019,
			Fuel: vehicle.FuelLPG, Gearbox: vehicle.GearboxManual, Drivetrain: vehicle.DrivetrainFWD,
			Body: "sedan", EngineCC: 898,
		}},
		{name: "hybrid SUV, 4x4", vin: "JTMW43FV40D123456", want: vehicle.DecodedVIN{
			VIN: "JTMW43FV40D123456", Make: "Toyota", Model: "RAV4", Year: 2020,
			Fuel: vehicle.FuelHybrid, Gearbox: vehicle.GearboxAutomatic, Drivetrain: vehicle.DrivetrainAWD,
			Body: "suv", EngineCC: 2487, PowerHP: 218,
		}},
		{name: "plug-in hybrid, unmapped body class", vin: "WBA8E5G50GNU12345", want: vehicle.DecodedVIN{
			VIN: "WBA8E5G50GNU12345", Make: "BMW", Model: "3 Series 330e", Year: 2016,
			Fuel: vehicle.FuelPlugInHybrid, Gearbox: vehicle.GearboxAutomatic, Drivetrain: vehicle.DrivetrainRWD,
			EngineCC: 1998, PowerHP: 252,
		}},
	}
	a := NewAdapter(NewClient())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := a.Decode(context.Background(), tt.vin)
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if got != tt.want {
				t.Errorf("Decode =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

func TestAdapterUnknownVIN(t *testing.T) {
	_, err := NewAdapter(NewClient()).Decode(context.Background(), "ZFA31200000123456")
	if !errors.Is(err, vehicle.ErrVINNotFound) {
		t.Errorf("error = %v, want ErrVINNotFound", err)
	}
}

func TestAdapterProviderFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewAdapter(NewClient()).Decode(ctx, "WVWZZZ3CZJE123456")
	if !errors.Is(err, vehicle.ErrDecoder) || !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want ErrDecoder wrapping context.Canceled", err)
	}
}

// TestAdapterUnmappedValuesStayUnknown: values the adapter doesn't understand become zero
// (the seller fills them in) instead of failing the whole autofill.
func TestAdapterUnmappedValuesStayUnknown(t *testing.T) {
	c := &Client{vehicles: map[string]map[string]string{
		"WVWZZZ3CZJE999999": {
			varMake: "LADA", varModelYear: "around 2005", varFuelPrimary: "Hydrogen",
			varDriveType: "Not Applicable", varBodyClass: "Bus", varDisplacementCC: "1.6 L", varPowerHP: "-1",
		},
	}}
	got, err := NewAdapter(c).Decode(context.Background(), "WVWZZZ3CZJE999999")
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	want := vehicle.DecodedVIN{VIN: "WVWZZZ3CZJE999999", Make: "Lada"}
	if got != want {
		t.Errorf("Decode = %+v, want only the make: %+v", got, want)
	}
}

func TestMakeName(t *testing.T) {
	tests := map[string]string{
		"VOLKSWAGEN": "Volkswagen", "MERCEDES-BENZ": "Mercedes-Benz", "LAND ROVER": "Land Rover",
		"BMW": "BMW", "MG": "MG", "": "",
	}
	for in, want := range tests {
		if got := makeName(in); got != want {
			t.Errorf("makeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRound(t *testing.T) {
	tests := map[string]int{"1968.0": 1968, "1598.6": 1599, "150": 150, "": 0, "n/a": 0, "-3": 0, "NaN": 0}
	for in, want := range tests {
		if got := round(in); got != want {
			t.Errorf("round(%q) = %d, want %d", in, got, want)
		}
	}
}

// TestAutofillThenBuild: the whole path the sell form will use. The vehicle service calls the
// adapter through the VINDecoder port, the builder is prefilled, the seller adds the rest, and
// Build accepts it.
func TestAutofillThenBuild(t *testing.T) {
	cars := catalog.NewGroup(2, "cars", "Cars", catalog.NewLeaf(3, "sedan", "Sedan"), catalog.NewLeaf(4, "wagon", "Wagon"))
	b := vehicle.NewCarListingBuilder(cars)
	svc := vehicle.NewService(NewAdapter(NewClient()), nil, nil)

	filled, err := svc.PrefillFromVIN(context.Background(), b, " wvwzzz3czje123456 ")
	if err != nil {
		t.Fatalf("PrefillFromVIN: %v", err)
	}
	want := []string{"make", "model", "year", "fuel", "gearbox", "drivetrain", "body", "engineCc", "powerHp"}
	if !slices.Equal(filled, want) {
		t.Errorf("filled = %v, want %v", filled, want)
	}

	cl, err := b.Seller("0b9f8a4e-7c1d-4e8a-9a51-3c2f1d0e6b7a").
		Sale(catalog.TypeEnglishAuction, catalog.Prices{Start: 900000}).
		MileageKm(148000).Color(vehicle.ColorGrey).Steering(vehicle.SteeringLeft).
		Location("chisinau", "botanica").
		Build()
	if err != nil {
		t.Fatalf("Build after autofill: %v", err)
	}
	if cl.Listing.Core().Title != "2018 Volkswagen Passat B8 Variant" || cl.Car.VIN != "WVWZZZ3CZJE123456" {
		t.Errorf("title %q, VIN %q", cl.Listing.Core().Title, cl.Car.VIN)
	}
}
