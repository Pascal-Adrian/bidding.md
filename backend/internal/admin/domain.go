// Package admin is the moderators' back office: the review queue with automated checks, the
// list of finished-auction deals, the users list with suspend / reactivate, and the event log.
//
// Like search, it is a read side (docs/adr/0014-admin-read-side-and-event-log.md): read-only
// queries over the tables of catalog, vehicle, auction, checkout, messaging and user. The
// actions themselves stay with their owners: approving and rejecting are catalog's endpoints,
// deal actions are messaging's; admin only suspends and reactivates accounts, through the
// user module (Accounts). The one table admin writes is event_log, filled by a subscriber to
// every event on the bus (events.go).
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// QueueItem is a car listing waiting for review, with what the review screen shows.
type QueueItem struct {
	ListingID   string
	Title       string
	Description string
	Currency    string // the listing's: EUR, USD or MDL
	StartPrice  int64  // minor units, in Currency
	Reserve     int64  // 0 = no reserve
	BuyNow      int64  // 0 = no buy-now price
	// StartPriceEUR is the start price converted to EUR minor units (catalog stores it for
	// search); the price check compares it.
	StartPriceEUR int64
	SubmittedAt   time.Time
	// ReviewedAt is set when the listing was reviewed (rejected) before and resubmitted.
	ReviewedAt time.Time
	// StartsAt, EndsAt: the auction window the seller proposed; zero = the default window.
	StartsAt time.Time
	EndsAt   time.Time
	Car      Car
	Seller   Seller
	Photos   []string // URLs, main photo first
	Checks   []Check
}

// Resubmitted reports whether the seller sent the listing back after a rejection.
func (q QueueItem) Resubmitted() bool { return !q.ReviewedAt.IsZero() }

// Car is the vehicle's facts as the seller entered them.
type Car struct {
	Make, Model string
	Year        int
	MileageKm   int
	Fuel        string
	Gearbox     string
	Drivetrain  string
	Body        string // the category slug (sedan, suv…)
	EngineCC    int
	PowerHP     int
	Color       string
	VIN         string
	Region      string
	Sector      string
	Highlights  string
}

// Seller is the listing's owner as moderators see them.
type Seller struct {
	ID    string
	Email string
	Name  string // display name; "" until set in My account
	Since time.Time
	Sales int // completed sales
}

// DealStatus is the chip on a finished-auction deal.
type DealStatus string

const (
	DealInProgress  DealStatus = "in_progress" // the buyer and seller work through the checklist
	DealReported    DealStatus = "reported"    // a party reported a message
	DealOverdue     DealStatus = "overdue"     // not completed 7 days after the win
	DealNegotiation DealStatus = "negotiation" // reserve not met, or a second-chance offer open
	DealBackedOut   DealStatus = "backed_out"  // the buyer backed out; a moderator offers a second chance or closes
	DealResolved    DealStatus = "resolved"    // sold, unsold, or this buyer is out of the deal
)

// Deal is one finished-auction deal: a deal thread (auction + buyer) with its auction, its
// order and its reports.
type Deal struct {
	ThreadID     string
	AuctionID    string
	ListingID    string
	Title        string
	Currency     string
	AuctionState string // auction_state: awaiting_completion, negotiation, sold…
	EndedAt      time.Time
	// Price is the auction's price: the final price after a win, the high bid in a
	// negotiation; 0 when the auction has no buyer any more (unsold).
	Price      int64
	HasReserve bool
	ReserveMet bool
	// CurrentBuyer: the thread's buyer is still the auction's buyer (false after they backed
	// out and the car went to the next bidder).
	CurrentBuyer bool
	Buyer        Party
	Seller       Party
	OrderStatus  string    // "" = no order yet (negotiation, second-chance offer)
	DeadlineAt   time.Time // the order's 7-day deadline; zero without an order
	OpenedAt     time.Time
	ClosedAt     time.Time
	OverdueAt    time.Time
	Reports      int // reports on the thread's messages
	Status       DealStatus
}

// Party is the buyer or the seller of a deal with their checklist progress.
type Party struct {
	ID    string
	Email string
	Name  string
	Steps int // 0–5: the four checklist steps and the confirmation
}

// Report is a party's report on a message in a deal thread.
type Report struct {
	MessageID    string
	ReporterID   string
	ReporterRole string // buyer or seller
	Reason       string
	ReportedAt   time.Time
}

// User is an account in the users list.
type User struct {
	ID             string
	Email          string
	Name           string
	Role           string // user or admin
	CreatedAt      time.Time
	EmailVerified  bool
	PhoneVerified  bool
	SuspendedUntil time.Time // zero = never suspended
	Purchases      int       // completed
	Sales          int       // completed
	BackedOut      int       // auctions they backed out of as the buyer (auction_backouts)
}

// Suspended reports whether the user is suspended at now.
func (u User) Suspended(now time.Time) bool { return now.Before(u.SuspendedUntil) }

// UserFilter is a page of the users list.
type UserFilter struct {
	Query    string // words in the email or display name, lower-cased; "" = everyone
	Page     int    // from 1
	PageSize int
}

// Users list paging.
const (
	DefaultUserPageSize = 50
	MaxUserPageSize     = 100
	MaxUserQueryRunes   = 100
)

// LoggedEvent is one row of the event log.
type LoggedEvent struct {
	ID       int64
	Name     string          // EventName(), e.g. auction.ended
	Payload  json.RawMessage // the event as JSON
	LoggedAt time.Time
}

// Event log paging.
const (
	DefaultEventPageSize = 100
	MaxEventPageSize     = 200
)

// Suspension lengths a moderator can pick in the users list, as in messaging's suspend action.
const (
	MinSuspendDays = 1
	MaxSuspendDays = 30
	MaxNoteRunes   = 500
)

// Domain errors. The handler maps them to HTTP status codes in one place.
var (
	ErrNotFound = errors.New("admin: not found")
	// ErrInvalid: the request doesn't fit (suspending yourself or another admin). The text
	// after the prefix is shown to the moderator.
	ErrInvalid = errors.New("admin: invalid")
)

// ValidationError maps field names to problems.
type ValidationError map[string]string

func (ValidationError) Error() string { return "admin: invalid request" }

// Repository is the read side and the event log. PostgresRepository is the real one; service
// tests use a fake.
type Repository interface {
	// ReviewQueue returns the pending car listings, oldest submission first, with Photos as
	// storage keys (the service turns them into URLs) and no Checks.
	ReviewQueue(ctx context.Context) ([]QueueItem, error)
	// Deals returns the deal threads, newest first, without Status.
	Deals(ctx context.Context) ([]Deal, error)
	// DealReports returns the reports on the thread's messages, oldest first.
	DealReports(ctx context.Context, threadID string) ([]Report, error)
	// Users returns one page of accounts, newest first, and the number of matches.
	Users(ctx context.Context, f UserFilter) ([]User, int, error)
	// UserRole returns the account's role; ErrNotFound for an unknown or deleted account.
	UserRole(ctx context.Context, userID string) (string, error)
	// LogEvent appends an event to the event log.
	LogEvent(ctx context.Context, name string, payload []byte, at time.Time) error
	// Events returns up to limit events older than the event with ID before (0 = newest).
	Events(ctx context.Context, before int64, limit int) ([]LoggedEvent, error)
}

// Accounts is the user module's sanction API; *user.Service implements it. Suspend also ends
// every session of the user.
type Accounts interface {
	Suspend(ctx context.Context, userID string, until time.Time) error
	Reactivate(ctx context.Context, userID string) error
}
