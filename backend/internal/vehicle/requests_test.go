package vehicle

import (
	"errors"
	"slices"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
)

func validCarRequest() CarListingRequest {
	return CarListingRequest{
		Type: catalog.TypeReserveAuction, StartPrice: 1000000, ReservePrice: 1500000,
		Make: "Volkswagen", Model: "Passat B8", Year: 2018, MileageKm: 148000,
		Fuel: FuelDiesel, Gearbox: GearboxAutomatic, Drivetrain: DrivetrainFWD, Body: "wagon",
		EngineCC: 1968, PowerHP: 150, Color: ColorGrey, VIN: "WVWZZZ3CZJE123456",
		Steering: SteeringLeft, Region: "chisinau", Sector: "botanica",
	}
}

func TestCarListingRequestValidate(t *testing.T) {
	tests := []struct {
		name       string
		change     func(r *CarListingRequest)
		wantFields []string // nil = valid
	}{
		{name: "valid", change: func(*CarListingRequest) {}},
		// Only the category tree knows the body types; the service's Build checks it.
		{name: "unknown body is left to the service", change: func(r *CarListingRequest) { r.Body = "spaceship" }},
		{name: "missing body", change: func(r *CarListingRequest) { r.Body = "" }, wantFields: []string{"body"}},
		{name: "every problem at once", change: func(r *CarListingRequest) {
			r.Year, r.VIN, r.StartPrice = 1900, "short", 0
		}, wantFields: []string{"startPrice", "vin", "year"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validCarRequest()
			tt.change(&req)
			err := req.Validate()
			if tt.wantFields == nil {
				if err != nil {
					t.Fatalf("Validate = %v, want nil", err)
				}
				return
			}
			var verr ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Validate = %v, want a ValidationError", err)
			}
			var got []string
			for field := range verr {
				got = append(got, field)
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.wantFields) {
				t.Errorf("invalid fields = %v, want %v", got, tt.wantFields)
			}
		})
	}
}
