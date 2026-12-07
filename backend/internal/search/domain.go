// Package search is the read side for browsing listings: one query over tables owned by
// catalog (listings, photos), vehicle (cars) and, later, auction. It never writes; each
// module keeps writing its own tables. See docs/adr/0001-search-read-side.md.
package search

import (
	"context"
	"time"
)

// Status is the list tab a buyer picks (docs/design.md: Live now · Ending today · Coming soon
// · Results).
type Status string

const (
	StatusAll         Status = ""             // every approved listing
	StatusLive        Status = "live"         // auction running
	StatusEndingToday Status = "ending_today" // auction running and ending before midnight
	StatusUpcoming    Status = "upcoming"     // approved, auction not started
	StatusResults     Status = "results"      // auction ended
)

// Sort is the order of the results.
type Sort string

const (
	SortEndingSoonest Sort = "ending_soonest" // the default
	SortNewest        Sort = "newest"
	SortPriceAsc      Sort = "price_asc"
	SortPriceDesc     Sort = "price_desc"
	SortYearDesc      Sort = "year_desc"
	SortMileageAsc    Sort = "mileage_asc"
)

// Paging limits.
const (
	DefaultPageSize = 24
	MaxPageSize     = 48
	MaxPage         = 500 // deeper pages mean the filters are too broad; keeps OFFSET bounded
)

// Filters is a validated search request (see ParseFilters). Zero values don't filter.
type Filters struct {
	Make        string
	Model       string // prefix: "Passat" finds "Passat B8 Variant"
	YearMin     int
	YearMax     int
	PriceMinEUR int64 // EUR minor units, compared with the card price converted to EUR
	PriceMaxEUR int64
	MileageMax  int
	Fuels       []string
	Gearboxes   []string
	Drivetrains []string
	Regions     []string
	Sector      string
	NoReserve   bool
	Status      Status
	Sort        Sort
	Page        int // from 1
	PageSize    int
}

// Card is one result: what the ListingCard in docs/design.md shows.
type Card struct {
	ID         string
	Type       string // catalog listing type
	Title      string
	Highlights string
	Region     string // slug, e.g. "chisinau"
	Sector     string // slug or locality, may be empty
	PhotoKey   string // storage key of the main photo; "" if none
	PhotoURL   string // filled by the service
	Status     Status // which tab the listing is in
	StartsAt   *time.Time
	EndsAt     *time.Time
	Price      int64 // minor units of Currency: current bid, else start price, else buy-now price
	Currency   string
	PriceEUR   int64 // Price in EUR minor units
	PriceIsBid bool  // Price is the current bid rather than the start price
	NoReserve  bool
}

// Results is one page of cards and the number of matches over all pages.
type Results struct {
	Cards    []Card
	Total    int
	Page     int
	PageSize int
}

// Repository runs the search query.
type Repository interface {
	// Search returns one page of matches and the total match count.
	Search(ctx context.Context, f Filters) ([]Card, int, error)
}

// ValidationError maps query parameter names to problems.
type ValidationError map[string]string

func (e ValidationError) Error() string { return "search: invalid filters" }
