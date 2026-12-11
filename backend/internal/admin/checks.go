package admin

import (
	"regexp"
	"time"
)

// CheckName identifies an automated check on a listing in the review queue. The frontend shows
// each with its own label (docs/design.md, Admin — moderation).
type CheckName string

const (
	CheckVIN     CheckName = "vin"     // a well-formed VIN: 17 characters, no I, O or Q
	CheckPhotos  CheckName = "photos"  // at least MinPhotos photos
	CheckMileage CheckName = "mileage" // mileage plausible for the car's age
	CheckPrice   CheckName = "price"   // a realistic starting price
)

// Check is the result of one automated check. A failed check doesn't block anything: it only
// points the moderator at what to look at.
type Check struct {
	Name CheckName
	OK   bool
}

// Thresholds of the checks. Placeholders, to be tuned with real listings.
const (
	MinPhotos = 5 // the same minimum as submitting a listing
	// A car drives between minKmPerYear and maxKmPerYear a year on average. Fewer
	// kilometres hint at a rolled-back odometer, so the minimum applies from minAgeForMinKm
	// years on (a new car may well have stood in a showroom).
	minKmPerYear   = 2_000
	maxKmPerYear   = 40_000
	minAgeForMinKm = 3
	// MinStartPriceEUR: below €500 (in EUR minor units) a start price is a typo or bait.
	MinStartPriceEUR = 500_00
)

// vinPattern is ISO 3779's shape: 17 digits and capital letters except I, O and Q. The
// builder already refuses other VINs; the check shows the moderator it holds.
var vinPattern = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)

// ReviewChecks runs the automated checks on a listing in the queue, in the order the review
// screen lists them. now gives the car's age.
func ReviewChecks(q QueueItem, now time.Time) []Check {
	return []Check{
		{Name: CheckVIN, OK: vinPattern.MatchString(q.Car.VIN)},
		{Name: CheckPhotos, OK: len(q.Photos) >= MinPhotos},
		{Name: CheckMileage, OK: plausibleMileage(q.Car.MileageKm, q.Car.Year, now)},
		{Name: CheckPrice, OK: q.StartPriceEUR >= MinStartPriceEUR},
	}
}

// plausibleMileage reports whether km is a believable odometer reading for a car built in year.
// The age counts whole years since the model year, at least one (a car of this year's or next
// year's model may already have done a year's driving).
func plausibleMileage(km, year int, now time.Time) bool {
	age := max(now.Year()-year, 1)
	if km < 0 || km > maxKmPerYear*age {
		return false
	}
	return age < minAgeForMinKm || km >= minKmPerYear*age
}
