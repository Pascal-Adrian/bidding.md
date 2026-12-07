package vinmock

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle"
)

// Adapter makes the provider's Client usable as a vehicle.VINDecoder (the Adapter pattern's
// Adapter; vehicle.VINDecoder is the Target, Client the Adaptee). It holds the Client and
// translates both ways: a Decode call becomes a DecodeVINValues call, and the provider's
// key/value strings become typed vehicle fields. A value it can't map is left unknown, so a
// surprise from the provider costs one empty form field, never a failed autofill.
type Adapter struct {
	client *Client
}

// NewAdapter wraps the provider client.
func NewAdapter(c *Client) *Adapter {
	return &Adapter{client: c}
}

var _ vehicle.VINDecoder = (*Adapter)(nil)

func (a *Adapter) Decode(ctx context.Context, vin string) (vehicle.DecodedVIN, error) {
	raw, err := a.client.DecodeVINValues(ctx, vin)
	if err != nil {
		return vehicle.DecodedVIN{}, fmt.Errorf("%w: %w", vehicle.ErrDecoder, err)
	}
	var resp response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return vehicle.DecodedVIN{}, fmt.Errorf("%w: unreadable answer: %w", vehicle.ErrDecoder, err)
	}

	vars := make(map[string]string, len(resp.Results))
	for _, r := range resp.Results {
		if r.Value != nil {
			vars[r.Variable] = strings.TrimSpace(*r.Value)
		}
	}
	if vars[varErrorCode] != errorCodeOK {
		return vehicle.DecodedVIN{}, vehicle.ErrVINNotFound
	}

	return vehicle.DecodedVIN{
		VIN:        vin,
		Make:       makeName(vars[varMake]),
		Model:      strings.TrimSpace(vars[varModel] + " " + vars[varTrim]),
		Year:       atoi(vars[varModelYear]),
		Fuel:       fuel(vars[varFuelPrimary], vars[varFuelSecondary], vars[varElectrified]),
		Gearbox:    gearbox(vars[varTransmission]),
		Drivetrain: drivetrain(vars[varDriveType]),
		Body:       body(vars[varBodyClass]),
		EngineCC:   round(vars[varDisplacementCC]),
		PowerHP:    round(vars[varPowerHP]),
	}, nil
}

// makeName turns the provider's upper-case make into the usual spelling: "VOLKSWAGEN" →
// "Volkswagen", "MERCEDES-BENZ" → "Mercedes-Benz". Names of up to three letters are
// abbreviations and stay upper-case ("BMW", "MG").
func makeName(s string) string {
	if len(s) <= 3 {
		return s
	}
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		parts := strings.Split(w, "-")
		for j, p := range parts {
			if p != "" {
				parts[j] = strings.ToUpper(p[:1]) + p[1:]
			}
		}
		words[i] = strings.Join(parts, "-")
	}
	return strings.Join(words, " ")
}

// fuel maps the provider's three fuel variables to one vehicle.Fuel. The electrification level
// decides first (it tells hybrids apart), then the fuel types.
func fuel(primary, secondary, electrification string) vehicle.Fuel {
	switch {
	case strings.HasPrefix(electrification, "BEV"):
		return vehicle.FuelElectric
	case strings.HasPrefix(electrification, "PHEV"):
		return vehicle.FuelPlugInHybrid
	case strings.Contains(electrification, "HEV"): // "Strong HEV", "Mild HEV"
		return vehicle.FuelHybrid
	}
	switch {
	case primary == "Electric":
		return vehicle.FuelElectric
	case primary == "Gasoline" && secondary == "Electric":
		return vehicle.FuelHybrid
	case strings.Contains(secondary, "LPG"):
		return vehicle.FuelLPG
	case primary == "Gasoline":
		return vehicle.FuelPetrol
	case primary == "Diesel":
		return vehicle.FuelDiesel
	}
	return ""
}

// gearbox: anything but a manual counts as automatic (DCT, CVT, AMT…), as on the sell form.
func gearbox(style string) vehicle.Gearbox {
	switch {
	case style == "":
		return ""
	case strings.HasPrefix(style, "Manual"):
		return vehicle.GearboxManual
	}
	return vehicle.GearboxAutomatic
}

func drivetrain(driveType string) vehicle.Drivetrain {
	switch {
	case strings.HasPrefix(driveType, "FWD"):
		return vehicle.DrivetrainFWD
	case strings.HasPrefix(driveType, "RWD"):
		return vehicle.DrivetrainRWD
	case strings.HasPrefix(driveType, "AWD"), strings.HasPrefix(driveType, "4WD"):
		return vehicle.DrivetrainAWD
	}
	return ""
}

// bodyClasses maps the provider's body classes to the platform's body-type category slugs.
var bodyClasses = map[string]string{
	"Sedan/Saloon":                 "sedan",
	"Hatchback/Liftback/Notchback": "hatchback",
	"Wagon":                        "wagon",
	"Sport Utility Vehicle (SUV)/Multi-Purpose Vehicle (MPV)": "suv",
	"Crossover Utility Vehicle (CUV)":                         "suv",
	"Coupe":                                                   "coupe",
	"Convertible/Cabriolet":                                   "convertible",
	"Minivan":                                                 "minivan",
	"Pickup":                                                  "pickup",
	"Van":                                                     "van",
	"Cargo Van":                                               "van",
}

func body(class string) string { return bodyClasses[class] } // "" for a class we don't map

// atoi parses a whole number; anything else is unknown (0).
func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// round parses a decimal like "1968.0" and rounds it; anything else is unknown (0).
func round(s string) int {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || math.IsNaN(f) || f > math.MaxInt32 {
		return 0
	}
	return int(math.Round(f))
}
