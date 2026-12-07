package vehicle

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// stubDecoder returns a fixed answer and counts calls.
type stubDecoder struct {
	decoded DecodedVIN
	err     error
	calls   int
	lastVIN string
}

func (s *stubDecoder) Decode(_ context.Context, vin string) (DecodedVIN, error) {
	s.calls++
	s.lastVIN = vin
	return s.decoded, s.err
}

func TestPrefillFromVIN(t *testing.T) {
	stub := &stubDecoder{decoded: DecodedVIN{
		VIN: "SOMETHING ELSE", Make: "Skoda", Model: "Octavia", Year: 2017, Fuel: FuelDiesel, PowerHP: 150,
	}}
	b := NewCarListingBuilder(carsCategory()).Make("Typed by hand").MileageKm(90000).Color(ColorRed)

	filled, err := NewService(stub, nil, nil).PrefillFromVIN(context.Background(), b, " tmbjj7ne5h0123456 ")
	if err != nil {
		t.Fatalf("PrefillFromVIN: %v", err)
	}
	if stub.lastVIN != "TMBJJ7NE5H0123456" {
		t.Errorf("decoder got %q, want the normalized VIN", stub.lastVIN)
	}
	if want := []string{"make", "model", "year", "fuel", "powerHp"}; !slices.Equal(filled, want) {
		t.Errorf("filled = %v, want %v", filled, want)
	}

	c := b.car
	if c.VIN != "TMBJJ7NE5H0123456" {
		t.Errorf("VIN = %q, want the seller's VIN, not the provider's echo", c.VIN)
	}
	if c.Make != "Skoda" || c.Year != 2017 || c.PowerHP != 150 {
		t.Errorf("decoded fields not applied: %+v", c)
	}
	// Unknown to the decoder: what the seller typed stays.
	if c.MileageKm != 90000 || c.Color != ColorRed || c.Gearbox != "" || c.EngineCC != 0 {
		t.Errorf("fields the decoder didn't know were changed: %+v", c)
	}
}

func TestPrefillFromVINErrors(t *testing.T) {
	t.Run("malformed VIN never reaches the decoder", func(t *testing.T) {
		stub := &stubDecoder{}
		_, err := NewService(stub, nil, nil).PrefillFromVIN(context.Background(), NewCarListingBuilder(nil), "WVW-123")
		var verr ValidationError
		if !errors.As(err, &verr) || verr["vin"] == "" {
			t.Errorf("error = %v, want ValidationError on vin", err)
		}
		if stub.calls != 0 {
			t.Errorf("decoder called %d times, want 0", stub.calls)
		}
	})

	for _, wantErr := range []error{ErrVINNotFound, ErrDecoder} {
		t.Run(wantErr.Error(), func(t *testing.T) {
			b := NewCarListingBuilder(nil).Make("Kept")
			_, err := NewService(&stubDecoder{err: wantErr}, nil, nil).PrefillFromVIN(context.Background(), b, "WVWZZZ3CZJE123456")
			if !errors.Is(err, wantErr) {
				t.Errorf("error = %v, want %v", err, wantErr)
			}
			if b.car.Make != "Kept" || b.car.VIN != "" {
				t.Errorf("builder changed on error: %+v", b.car)
			}
		})
	}
}
