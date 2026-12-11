// Package search is the read side for browsing listings: read-only queries over tables owned by
// catalog (listings, photos), vehicle (cars), auction (auctions), bidding (bids) and user
// (the seller's verification): the search results and the public auction page. It never writes; each
// module keeps writing its own tables. See docs/adr/0001-search-read-side.md.
package search

import (
	"context"
	"errors"
	"time"
)

// Status is the list tab a buyer picks (docs/design.md: Live now · Ending today · Coming soon
// · Results).
type Status string

const (
	StatusAll         Status = ""             // every approved listing
	StatusLive        Status = "live"         // auction running
	StatusEndingToday Status = "ending_today" // auction running and ending before midnight
	StatusUpcoming    Status = "upcoming"     // approved, auction not started (or not created yet)
	StatusResults     Status = "results"      // auction ended (whatever happened next)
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
	// Words of the header's search box (?q=), lower-cased: each must appear in the make,
	// model, title or VIN. Empty = no text search.
	Words       []string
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

	// Not from the query string: the logged-in caller (for Card.Watched; "" = anonymous) and
	// My activity → Watching (only the caller's watchlist).
	ViewerID    string
	WatchedOnly bool
}

// Card is one result: what the ListingCard in docs/design.md shows.
type Card struct {
	ID         string
	AuctionID  string // "" until the listing's auction exists (it is created on approval)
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
	Watched    bool // on the viewer's watchlist (false for anonymous callers)
}

// BidStatus is where the caller stands in an auction they bid on (My activity → My bids).
type BidStatus string

const (
	BidWinning BidStatus = "winning" // running, the caller holds the high bid
	BidOutbid  BidStatus = "outbid"  // running, someone bid more
	BidWon     BidStatus = "won"     // ended and the caller is the buyer of an open deal or a sale (not one that fell through)
	BidLost    BidStatus = "lost"    // ended without the caller winning
)

// MyBid is one auction of My bids.
type MyBid struct {
	AuctionID  string
	ListingID  string
	Title      string
	Highlights string
	PhotoKey   string
	PhotoURL   string // filled by the service
	State      string // the auction's state
	Status     BidStatus
	StartsAt   time.Time
	EndsAt     time.Time
	Currency   string
	MyBid      int64 // the caller's highest standing bid, minor units
	HighBid    int64 // the auction's high bid
	Price      int64 // the agreed price once won (0 before)
	LastBidAt  time.Time
}

// CarStatus is a listing's line in My activity → My cars, from its review status and auction.
type CarStatus string

const (
	CarDraft     CarStatus = "draft"
	CarInReview  CarStatus = "in_review"
	CarRejected  CarStatus = "needs_changes"
	CarScheduled CarStatus = "scheduled" // approved, the auction hasn't started (or doesn't exist yet)
	CarLive      CarStatus = "live"
	CarDeal      CarStatus = "deal" // bidding over, the deal is in progress (checkout, negotiation…)
	CarSold      CarStatus = "sold"
	CarUnsold    CarStatus = "unsold" // can be relisted
	CarRelisted  CarStatus = "relisted"
	CarCancelled CarStatus = "cancelled"
)

// MyCar is one listing of My cars.
type MyCar struct {
	ListingID       string
	AuctionID       string // "" without an auction
	Title           string
	Highlights      string
	PhotoKey        string
	PhotoURL        string
	Status          CarStatus
	AuctionState    string // "" without an auction
	RejectionReason string
	StartsAt        *time.Time
	EndsAt          *time.Time
	Currency        string
	StartPrice      int64
	HighBid         int64
	BidCount        int
	Price           int64 // the agreed price once sold or in a deal
	CreatedAt       time.Time
}

// Results is one page of cards and the number of matches over all pages.
type Results struct {
	Cards    []Card
	Total    int
	Page     int
	PageSize int
}

// Phase is where a public auction is: before, during or after bidding. The auction module's
// finer states (negotiation, awaiting completion…) are private to buyer, seller and moderators.
type Phase string

const (
	PhaseUpcoming Phase = "upcoming" // scheduled
	PhaseLive     Phase = "live"     // active or extended (anti-sniping)
	PhaseEnded    Phase = "ended"    // every state after the end
)

// AuctionView is the public auction page (docs/design.md §4 Auction page).
type AuctionView struct {
	ID, ListingID string
	Phase         Phase
	StartsAt      time.Time
	EndsAt        time.Time // moves later with each anti-sniping extension
	Type          string    // catalog listing type
	Title         string
	Description   string
	Currency      string
	StartPrice    int64 // minor units of Currency
	BuyNowPrice   int64 // 0 = none
	Car           CarSpecs
	Photos        []Photo // in order; the first is the main photo
	Seller        Seller
	HighBid       int64 // minor units of Currency; 0 = no standing bid
	HasReserve    bool  // the reserve itself is never shown
	ReserveMet    bool  // the high bid reached the reserve (false without a reserve)
	BidCount      int   // standing bids
	BidderCount   int   // distinct bidders with a standing bid
}

// CarSpecs are the Specs block. VIN is masked by the service (only the first 11 characters:
// make, model and year can be read from them, the serial number can't).
type CarSpecs struct {
	Make, Model             string
	Year, MileageKm         int
	Fuel, Gearbox           string
	Drivetrain, Body, Color string
	EngineCC, PowerHP       int
	Steering, VIN           string
	Region, Sector          string
	Highlights              string
}

// Photo is one gallery photo. Key is the storage key; the service fills URL.
type Photo struct {
	Key, URL      string
	Width, Height int
}

// Seller is what the page tells about the seller. Users have no public name, so only their
// verification and how long they have been members.
type Seller struct {
	EmailVerified, PhoneVerified bool
	Since                        time.Time
}

// ErrNotFound: no such auction, or not public (cancelled).
var ErrNotFound = errors.New("search: auction not found")

// Repository runs the read queries.
type Repository interface {
	// Search returns one page of matches and the total match count.
	Search(ctx context.Context, f Filters) ([]Card, int, error)
	// Auction returns the public view of one auction, or ErrNotFound.
	Auction(ctx context.Context, auctionID string) (AuctionView, error)
	// MyBids returns the auctions userID has standing bids on (at most 200).
	MyBids(ctx context.Context, userID string) ([]MyBid, error)
	// MyCars returns sellerID's listings (at most 200), newest first.
	MyCars(ctx context.Context, sellerID string) ([]MyCar, error)
	// PublicAuctions returns the auctions with a public page (at most limit), most recently
	// changed first, for sitemap.xml.
	PublicAuctions(ctx context.Context, limit int) ([]PublicAuction, error)
}

// PublicAuction is one auction page in sitemap.xml.
type PublicAuction struct {
	ID        string
	UpdatedAt time.Time
}

// ValidationError maps query parameter names to problems.
type ValidationError map[string]string

func (e ValidationError) Error() string { return "search: invalid filters" }
