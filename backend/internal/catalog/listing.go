package catalog

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Factory Method pattern: one creator per listing type.
//
//   - Product: Listing, the interface the rest of the system uses.
//   - ConcreteProduct: *EnglishAuction, *ReserveAuction, *BuyItNow.
//   - Creator: ListingFactory, which declares the factory method New.
//   - ConcreteCreator: EnglishAuctionFactory, ReserveAuctionFactory, BuyItNowFactory. Each one
//     knows which prices its type needs and which product to build.
//
// The client (NewListing, the repository when it loads a row) picks the creator for a
// ListingType and never names a concrete product. Adding a type means one new product and
// one new creator, registered in factories; no switch elsewhere changes.

// ListingType says how a listing is sold. Stored in listings.type (Postgres enum listing_type).
type ListingType string

const (
	TypeEnglishAuction ListingType = "english_auction" // highest bid wins; no reserve, seller must sell
	TypeReserveAuction ListingType = "reserve_auction" // like English, but only sold if the hidden reserve is met
	TypeBuyItNow       ListingType = "buy_it_now"      // fixed price, no bidding
)

// MaxPriceMinor is the highest price a listing can have, in minor units of its currency
// (100 million EUR, USD or MDL). It keeps prices far from int64 overflow when they are
// converted to EUR or compared, so a typo comes back as a validation error.
const MaxPriceMinor = 100_000_000_00

// maxTitleLen is the longest title in characters (runes); the database checks it too.
const maxTitleLen = 120

// Core is what every listing has, whatever its type. ID, CreatedAt and Status are set by the
// repository; a listing that isn't stored yet has them empty.
type Core struct {
	ID              string // UUID
	SellerID        string // UUID of the user selling
	CategoryID      int32
	Title           string
	Description     string
	CreatedAt       time.Time
	Status          Status
	RejectionReason string // set while Status is StatusRejected
	// Schedule is the auction window: proposed by the seller, set for good on approval. Zero
	// when not proposed yet; always zero for a buy-it-now listing.
	Schedule Schedule
}

// Prices is the flat, storable form of a listing's prices: minor units in Currency, 0 = not
// set. Which fields a type needs is decided by its factory.
type Prices struct {
	Currency money.Currency // "" means money.Default (EUR)
	Start    int64          // auctions: the first bid must be at least this
	Reserve  int64          // reserve auction: hidden minimum for a sale
	BuyNow   int64          // buy-it-now: the fixed price
}

// Listing is the Product: what the rest of the system can ask of any listing.
type Listing interface {
	Type() ListingType
	Core() Core
	Prices() Prices
	// AcceptsBids is false for a fixed-price listing.
	AcceptsBids() bool
	// ReserveMet reports whether a high bid would sell the car: always true without a reserve.
	// It fails with ErrNotAuction for a listing that takes no bids, and with
	// money.ErrCurrencyMismatch for a bid in another currency.
	ReserveMet(highBid money.Money) (bool, error)
}

// ListPrice is the price a listing card shows before any bid: the start price of an auction,
// the fixed price of a buy-it-now.
func ListPrice(l Listing) money.Money {
	p := l.Prices()
	cur := p.Currency
	if cur == "" {
		cur = money.Default
	}
	if l.AcceptsBids() {
		return money.Money{Amount: p.Start, Currency: cur}
	}
	return money.Money{Amount: p.BuyNow, Currency: cur}
}

// ListingFactory is the Creator. New is the factory method: it checks the prices its type
// needs and returns the matching product.
type ListingFactory interface {
	Type() ListingType
	New(core Core, p Prices) (Listing, error)
}

// factories maps each type to its creator. NewListing reads it; it is never written after init.
var factories = map[ListingType]ListingFactory{
	TypeEnglishAuction: EnglishAuctionFactory{},
	TypeReserveAuction: ReserveAuctionFactory{},
	TypeBuyItNow:       BuyItNowFactory{},
}

// ListingTypes returns the known types, sorted.
func ListingTypes() []ListingType { return slices.Sorted(maps.Keys(factories)) }

// NewListing creates a listing of type t through its factory. Errors: ValidationError for bad
// input (unknown type included), keyed by the JSON field names a request will use.
func NewListing(t ListingType, core Core, p Prices) (Listing, error) {
	f, ok := factories[t]
	if !ok {
		// Still check the fields every type has, so a form gets all its errors in one answer.
		errs := ValidationError{"type": fmt.Sprintf("must be one of %v", ListingTypes())}
		checkCore(core, errs)
		checkCurrency(p.Currency, errs)
		return nil, errs
	}
	return f.New(core, p)
}

// --- shared checks used by every factory ---

// checkCore validates the fields every type has and returns the cleaned Core.
func checkCore(c Core, errs ValidationError) Core {
	c.Title = strings.TrimSpace(c.Title)
	c.Description = strings.TrimSpace(c.Description)
	c.Schedule = c.Schedule.UTC()
	if n := utf8.RuneCountInString(c.Title); n == 0 || n > maxTitleLen {
		errs["title"] = fmt.Sprintf("must be 1 to %d characters", maxTitleLen)
	}
	if c.SellerID == "" {
		errs["sellerId"] = "is required"
	}
	if c.CategoryID <= 0 {
		errs["categoryId"] = "is required"
	}
	return c
}

// checkCurrency returns the currency to use (Default when empty).
func checkCurrency(c money.Currency, errs ValidationError) money.Currency {
	cur, err := money.ParseCurrency(string(c))
	if err != nil {
		errs["currency"] = "must be EUR, USD or MDL"
	}
	return cur
}

// checkPrice requires a price above 0 and at most MaxPriceMinor.
func checkPrice(field string, v int64, errs ValidationError) {
	switch {
	case v <= 0:
		errs[field] = "must be greater than 0"
	case v > MaxPriceMinor:
		errs[field] = "must be at most 100 million"
	}
}

func requireUnset(field string, v int64, t ListingType, errs ValidationError) {
	if v != 0 {
		errs[field] = fmt.Sprintf("is not allowed for %s", t)
	}
}

// --- English auction ---

// EnglishAuction is a no-reserve auction: the highest bid wins and the seller must sell.
type EnglishAuction struct {
	core  Core
	start money.Money
}

// EnglishAuctionFactory creates English auctions: a start price, no reserve, no buy-now price.
type EnglishAuctionFactory struct{}

func (EnglishAuctionFactory) Type() ListingType { return TypeEnglishAuction }

func (EnglishAuctionFactory) New(core Core, p Prices) (Listing, error) {
	errs := ValidationError{}
	core = checkCore(core, errs)
	cur := checkCurrency(p.Currency, errs)
	checkPrice("startPrice", p.Start, errs)
	requireUnset("reservePrice", p.Reserve, TypeEnglishAuction, errs)
	requireUnset("buyNowPrice", p.BuyNow, TypeEnglishAuction, errs)
	checkScheduleShape(core.Schedule, errs)
	if err := errs.orNil(); err != nil {
		return nil, err
	}
	return &EnglishAuction{core: core, start: money.Money{Amount: p.Start, Currency: cur}}, nil
}

func (a *EnglishAuction) Type() ListingType { return TypeEnglishAuction }
func (a *EnglishAuction) Core() Core        { return a.core }
func (a *EnglishAuction) AcceptsBids() bool { return true }

func (a *EnglishAuction) Prices() Prices {
	return Prices{Currency: a.start.Currency, Start: a.start.Amount}
}

func (a *EnglishAuction) ReserveMet(highBid money.Money) (bool, error) {
	if _, err := highBid.Cmp(a.start); err != nil { // only checks the currency
		return false, err
	}
	return true, nil // no reserve: any winning bid sells
}

// --- Reserve auction ---

// ReserveAuction sells only if the high bid reaches the hidden reserve; otherwise the seller
// and the high bidder may negotiate.
type ReserveAuction struct {
	core    Core
	start   money.Money
	reserve money.Money
}

// ReserveAuctionFactory creates reserve auctions: a start price and a reserve above it.
type ReserveAuctionFactory struct{}

func (ReserveAuctionFactory) Type() ListingType { return TypeReserveAuction }

func (ReserveAuctionFactory) New(core Core, p Prices) (Listing, error) {
	errs := ValidationError{}
	core = checkCore(core, errs)
	cur := checkCurrency(p.Currency, errs)
	checkPrice("startPrice", p.Start, errs)
	checkPrice("reservePrice", p.Reserve, errs)
	if p.Start > 0 && p.Reserve > 0 && p.Reserve <= p.Start {
		// A reserve at or below the start price is met by the first bid: that's an English auction.
		errs["reservePrice"] = "must be higher than the start price"
	}
	requireUnset("buyNowPrice", p.BuyNow, TypeReserveAuction, errs)
	checkScheduleShape(core.Schedule, errs)
	if err := errs.orNil(); err != nil {
		return nil, err
	}
	return &ReserveAuction{
		core:    core,
		start:   money.Money{Amount: p.Start, Currency: cur},
		reserve: money.Money{Amount: p.Reserve, Currency: cur},
	}, nil
}

func (a *ReserveAuction) Type() ListingType { return TypeReserveAuction }
func (a *ReserveAuction) Core() Core        { return a.core }
func (a *ReserveAuction) AcceptsBids() bool { return true }

func (a *ReserveAuction) Prices() Prices {
	return Prices{Currency: a.start.Currency, Start: a.start.Amount, Reserve: a.reserve.Amount}
}

func (a *ReserveAuction) ReserveMet(highBid money.Money) (bool, error) {
	c, err := highBid.Cmp(a.reserve)
	if err != nil {
		return false, err
	}
	return c >= 0, nil
}

// --- Buy-It-Now ---

// BuyItNow is a fixed-price listing: no bidding.
type BuyItNow struct {
	core  Core
	price money.Money
}

// BuyItNowFactory creates fixed-price listings: a buy-now price only.
type BuyItNowFactory struct{}

func (BuyItNowFactory) Type() ListingType { return TypeBuyItNow }

func (BuyItNowFactory) New(core Core, p Prices) (Listing, error) {
	errs := ValidationError{}
	core = checkCore(core, errs)
	cur := checkCurrency(p.Currency, errs)
	checkPrice("buyNowPrice", p.BuyNow, errs)
	requireUnset("startPrice", p.Start, TypeBuyItNow, errs)
	requireUnset("reservePrice", p.Reserve, TypeBuyItNow, errs)
	if !core.Schedule.IsZero() {
		errs["startsAt"] = "is not allowed for buy_it_now: it has no auction"
	}
	if err := errs.orNil(); err != nil {
		return nil, err
	}
	return &BuyItNow{core: core, price: money.Money{Amount: p.BuyNow, Currency: cur}}, nil
}

func (b *BuyItNow) Type() ListingType { return TypeBuyItNow }
func (b *BuyItNow) Core() Core        { return b.core }
func (b *BuyItNow) AcceptsBids() bool { return false }

func (b *BuyItNow) Prices() Prices {
	return Prices{Currency: b.price.Currency, BuyNow: b.price.Amount}
}

func (b *BuyItNow) ReserveMet(money.Money) (bool, error) { return false, ErrNotAuction }

// Compile-time checks.
var (
	_ ListingFactory = EnglishAuctionFactory{}
	_ ListingFactory = ReserveAuctionFactory{}
	_ ListingFactory = BuyItNowFactory{}
	_ Listing        = (*EnglishAuction)(nil)
	_ Listing        = (*ReserveAuction)(nil)
	_ Listing        = (*BuyItNow)(nil)
)
