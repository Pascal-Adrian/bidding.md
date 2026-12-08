package vehicle

import (
	"errors"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// CarListingRequest is the body of POST /api/listings and PUT /api/listings/{id}: the whole
// car listing, as the sell form sends it. Prices are minor units (cents, bani) of Currency.
type CarListingRequest struct {
	Type         catalog.ListingType `json:"type"`
	Currency     string              `json:"currency"` // "" = EUR
	StartPrice   int64               `json:"startPrice"`
	ReservePrice int64               `json:"reservePrice"`
	BuyNowPrice  int64               `json:"buyNowPrice"`
	// The proposed auction window (auction types only). The form pre-fills the default;
	// both omitted = the default is applied when the listing is approved.
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`

	Make        string     `json:"make"`
	Model       string     `json:"model"`
	Year        int        `json:"year"`
	MileageKm   int        `json:"mileageKm"`
	Fuel        Fuel       `json:"fuel"`
	Gearbox     Gearbox    `json:"gearbox"`
	Drivetrain  Drivetrain `json:"drivetrain"`
	Body        string     `json:"body"`
	EngineCC    int        `json:"engineCc"`
	PowerHP     int        `json:"powerHp"`
	Color       Color      `json:"color"`
	VIN         string     `json:"vin"`
	Steering    Steering   `json:"steering"`
	Region      string     `json:"region"`
	Sector      string     `json:"sector"`
	Highlights  string     `json:"highlights"`
	Description string     `json:"description"`
}

// apply runs every builder step with the request's values (the request is the Director here).
func (req CarListingRequest) apply(b *CarListingBuilder) *CarListingBuilder {
	return b.
		Sale(req.Type, catalog.Prices{
			Currency: money.Currency(req.Currency), // an unknown code is reported by the factory
			Start:    req.StartPrice, Reserve: req.ReservePrice, BuyNow: req.BuyNowPrice,
		}).
		Schedule(catalog.Schedule{StartsAt: req.StartsAt, EndsAt: req.EndsAt}).
		Make(req.Make).Model(req.Model).Year(req.Year).MileageKm(req.MileageKm).
		Fuel(req.Fuel).Gearbox(req.Gearbox).Drivetrain(req.Drivetrain).Body(req.Body).
		Engine(req.EngineCC, req.PowerHP).Color(req.Color).VIN(req.VIN).Steering(req.Steering).
		Location(req.Region, req.Sector).Highlights(req.Highlights).Description(req.Description)
}

// Validate checks the request on its own, before the service touches the database: every
// field, all errors at once, keyed by these JSON names. It runs the same CarListingBuilder as
// the service, so the rules live in one place (Build), but without the category tree and the
// seller: whether the body is a body type under Cars is checked by the service's Build, and
// the seller comes from the session.
func (req CarListingRequest) Validate() error {
	_, err := req.apply(NewCarListingBuilder(nil)).Build()
	var verr ValidationError
	if !errors.As(err, &verr) {
		return err
	}
	delete(verr, "sellerId")
	if req.Body != "" { // set, but only the tree can tell whether it is a body type
		delete(verr, "body")
	}
	return verr.orNil()
}
