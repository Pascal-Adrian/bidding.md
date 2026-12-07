package vehicle

import (
	"context"
	"errors"
	"strings"
)

// VINDecoder is the port the vehicle module needs from a VIN decoding service (the Adapter
// pattern's Target). Every provider, mock or real, is wrapped in an adapter that implements it,
// so the module never sees a provider's response format. Adapters live in subpackages
// (vinmock today).
type VINDecoder interface {
	// Decode returns what the provider knows about the car with this VIN (already normalized:
	// 17 upper-case characters). Unknown VIN: ErrVINNotFound.
	Decode(ctx context.Context, vin string) (DecodedVIN, error)
}

// DecodedVIN is what a decoder can tell from a VIN. A zero value means "unknown", and the
// seller fills it in. Mileage, colour, steering and location never come from a VIN.
type DecodedVIN struct {
	VIN        string
	Make       string
	Model      string
	Year       int
	Fuel       Fuel
	Gearbox    Gearbox
	Drivetrain Drivetrain
	Body       string // body-type category slug ("sedan", "suv"…)
	EngineCC   int
	PowerHP    int
}

var (
	ErrVINNotFound = errors.New("vehicle: VIN not found by the decoder")
	// ErrDecoder means the provider failed (down, timeout, unreadable answer), not that the
	// VIN is unknown. Adapters wrap their errors with it.
	ErrDecoder = errors.New("vehicle: VIN decoder failed")
)

// NormalizeVIN trims and upper-cases a VIN and reports whether it has a valid format
// (17 characters, no I, O or Q).
func NormalizeVIN(vin string) (string, bool) {
	vin = strings.ToUpper(strings.TrimSpace(vin))
	return vin, vinPattern.MatchString(vin)
}
