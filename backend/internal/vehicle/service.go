package vehicle

import (
	"context"
	"fmt"
)

// Service is the vehicle module's business logic.
type Service struct {
	vins VINDecoder
}

// NewService returns the vehicle service. vins is the VIN decoder adapter (vinmock.Adapter
// until a real provider is chosen).
func NewService(vins VINDecoder) *Service {
	return &Service{vins: vins}
}

// PrefillFromVIN decodes the VIN and fills the builder with what the decoder knows (the sell
// form's "Autofill" button). It returns the JSON names of the fields it filled, for the form's
// "We filled in N fields from the VIN". A malformed VIN is a ValidationError and never reaches
// the provider; an unknown one is ErrVINNotFound (the seller fills the fields by hand).
func (s *Service) PrefillFromVIN(ctx context.Context, b *CarListingBuilder, vin string) ([]string, error) {
	vin, ok := NormalizeVIN(vin)
	if !ok {
		return nil, ValidationError{"vin": fmt.Sprintf("must be %d letters and digits (no I, O or Q)", vinLength)}
	}
	decoded, err := s.vins.Decode(ctx, vin)
	if err != nil {
		return nil, err
	}
	decoded.VIN = vin // the seller's VIN, whatever the provider echoed back
	return b.Prefill(decoded), nil
}
