package search

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// PostgresRepository runs db/queries/search.sql.
type PostgresRepository struct {
	q *dbgen.Queries
}

// NewPostgresRepository works on a pool, a connection or a transaction.
func NewPostgresRepository(db dbgen.DBTX) *PostgresRepository {
	return &PostgresRepository{q: dbgen.New(db)}
}

var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) Search(ctx context.Context, f Filters) ([]Card, int, error) {
	words := make([]string, len(f.Words)) // LIKE patterns: % and _ typed in the box are literal
	for i, w := range f.Words {
		words[i] = escapeLike(w)
	}
	params := dbgen.SearchListingsParams{
		Words:       words,
		Make:        optionalText(f.Make),
		ModelPrefix: optionalText(escapeLike(f.Model)),
		YearMin:     optionalInt4(f.YearMin),
		YearMax:     optionalInt4(f.YearMax),
		PriceMin:    optionalInt8(f.PriceMinEUR),
		PriceMax:    optionalInt8(f.PriceMaxEUR),
		MileageMax:  optionalInt4(f.MileageMax),
		Fuels:       nonNil(f.Fuels),
		Gearboxes:   nonNil(f.Gearboxes),
		Drivetrains: nonNil(f.Drivetrains),
		Regions:     nonNil(f.Regions),
		Sector:      optionalText(f.Sector),
		NoReserve:   f.NoReserve,
		Status:      string(f.Status), // "" = every tab
		ViewerID:    optionalUUID(f.ViewerID),
		WatchedOnly: f.WatchedOnly,
		Sort:        string(f.Sort),
		PageOffset:  int32((f.Page - 1) * f.PageSize), // bounded by MaxPage × MaxPageSize
		PageSize:    int32(f.PageSize),
	}
	rows, err := r.q.SearchListings(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("search: query: %w", err)
	}

	// The total comes with every row (count(*) OVER ()). A page past the end has no rows, so
	// ask for the first row of page 1 to learn the total.
	if len(rows) == 0 && params.PageOffset > 0 {
		params.PageOffset, params.PageSize = 0, 1
		first, err := r.q.SearchListings(ctx, params)
		if err != nil {
			return nil, 0, fmt.Errorf("search: count: %w", err)
		}
		if len(first) == 0 {
			return []Card{}, 0, nil
		}
		return []Card{}, int(first[0].Total), nil
	}

	cards := make([]Card, len(rows))
	total := 0
	for i, row := range rows {
		cards[i] = toCard(row)
		total = int(row.Total)
	}
	return cards, total, nil
}

func toCard(row dbgen.SearchListingsRow) Card {
	c := Card{
		ID:         row.ID.String(),
		Type:       string(row.Type),
		Title:      row.Title,
		Highlights: row.Highlights,
		Region:     row.Region,
		Sector:     row.Sector,
		PhotoKey:   row.PhotoKey.String, // "" when the listing has no photo (NULL)
		Status:     Status(row.Status),
		Price:      row.StartPriceMinor.Int64, // every listing type is an auction with a start price
		Currency:   string(row.Currency),
		PriceEUR:   row.PriceEur,
		NoReserve:  row.Type != dbgen.ListingTypeReserveAuction, // buy-it-now never has a reserve
		Watched:    row.Watched,
	}
	if row.AuctionID.Valid {
		c.AuctionID = row.AuctionID.String()
		starts, ends := row.StartsAt.Time, row.EndsAt.Time
		c.StartsAt, c.EndsAt = &starts, &ends
	}
	if row.HighBidMinor > 0 {
		c.Price, c.PriceIsBid = row.HighBidMinor, true
	}
	return c
}

func (r *PostgresRepository) Auction(ctx context.Context, auctionID string) (AuctionView, error) {
	var id pgtype.UUID
	if err := id.Scan(auctionID); err != nil {
		return AuctionView{}, ErrNotFound // not a UUID: can't be an auction
	}
	row, err := r.q.GetAuctionView(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return AuctionView{}, ErrNotFound
	}
	if err != nil {
		return AuctionView{}, fmt.Errorf("search: auction: %w", err)
	}
	photos, err := r.q.ListPhotos(ctx, row.ListingID)
	if err != nil {
		return AuctionView{}, fmt.Errorf("search: auction photos: %w", err)
	}

	v := AuctionView{
		ID:          row.ID.String(),
		ListingID:   row.ListingID.String(),
		Phase:       phaseOf(row.State),
		StartsAt:    row.StartsAt.Time,
		EndsAt:      row.EndsAt.Time,
		Type:        string(row.Type),
		Title:       row.Title,
		Description: row.Description,
		Currency:    string(row.Currency),
		StartPrice:  row.StartPriceMinor.Int64,
		BuyNowPrice: row.BuyNowMinor.Int64, // 0 when NULL
		Car: CarSpecs{
			Make: row.Make, Model: row.Model, Year: int(row.Year), MileageKm: int(row.MileageKm),
			Fuel: string(row.Fuel), Gearbox: string(row.Gearbox), Drivetrain: string(row.Drivetrain),
			Body: row.Body, Color: string(row.Color), EngineCC: int(row.EngineCc), PowerHP: int(row.PowerHp),
			Steering: string(row.Steering), VIN: row.Vin, Region: row.Region, Sector: row.Sector,
			Highlights: row.Highlights,
		},
		Photos: make([]Photo, len(photos)),
		Seller: Seller{EmailVerified: row.SellerEmailVerified, PhoneVerified: row.SellerPhoneVerified,
			Since: row.SellerSince.Time},
		HighBid:     row.HighBidMinor,
		HasReserve:  row.HasReserve,
		ReserveMet:  row.ReserveMet,
		BidCount:    int(row.BidCount),
		BidderCount: int(row.BidderCount),
	}
	for i, p := range photos {
		v.Photos[i] = Photo{Key: p.StorageKey, Width: int(p.Width), Height: int(p.Height)}
	}
	return v, nil
}

// phaseOf folds the auction module's states into the three public phases.
func phaseOf(s dbgen.AuctionState) Phase {
	switch s {
	case dbgen.AuctionStateScheduled:
		return PhaseUpcoming
	case dbgen.AuctionStateActive, dbgen.AuctionStateExtended:
		return PhaseLive
	default:
		return PhaseEnded
	}
}

// escapeLike makes s match literally inside a LIKE pattern: % and _ are wildcards, and
// backslash is LIKE's default escape character.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// optionalUUID is NULL for "" (or a malformed ID, which matches nothing either way).
func optionalUUID(s string) pgtype.UUID {
	var id pgtype.UUID
	if s != "" {
		_ = id.Scan(s)
	}
	return id
}

func (r *PostgresRepository) MyBids(ctx context.Context, userID string) ([]MyBid, error) {
	rows, err := r.q.MyBids(ctx, optionalUUID(userID))
	if err != nil {
		return nil, fmt.Errorf("search: my bids: %w", err)
	}
	out := make([]MyBid, len(rows))
	for i, row := range rows {
		b := MyBid{
			AuctionID: row.AuctionID.String(), ListingID: row.ListingID.String(),
			Title: row.Title, Highlights: row.Highlights, PhotoKey: row.PhotoKey,
			State: string(row.State), StartsAt: row.StartsAt.Time, EndsAt: row.EndsAt.Time,
			Currency: string(row.Currency), MyBid: row.MyBidMinor, HighBid: row.HighBidMinor,
			LastBidAt: row.LastBidAt.Time,
		}
		switch {
		case running(row.State) && row.Leading:
			b.Status = BidWinning
		case running(row.State):
			b.Status = BidOutbid
		case row.IsBuyer && dealOn(row.State):
			b.Status, b.Price = BidWon, row.PriceMinor
		default:
			b.Status = BidLost
		}
		out[i] = b
	}
	return out, nil
}

func (r *PostgresRepository) MyCars(ctx context.Context, sellerID string) ([]MyCar, error) {
	rows, err := r.q.MyCars(ctx, optionalUUID(sellerID))
	if err != nil {
		return nil, fmt.Errorf("search: my cars: %w", err)
	}
	out := make([]MyCar, len(rows))
	for i, row := range rows {
		c := MyCar{
			ListingID: row.ListingID.String(), Title: row.Title, Highlights: row.Highlights,
			PhotoKey: row.PhotoKey, RejectionReason: row.RejectionReason, Currency: string(row.Currency),
			StartPrice: row.StartPriceMinor.Int64, HighBid: row.HighBidMinor, BidCount: int(row.BidCount),
			Price: row.PriceMinor, CreatedAt: row.CreatedAt.Time,
		}
		if row.AuctionID.Valid {
			c.AuctionID = row.AuctionID.String()
			c.AuctionState = string(row.AuctionState.AuctionState)
			starts, ends := row.StartsAt.Time, row.EndsAt.Time
			c.StartsAt, c.EndsAt = &starts, &ends
		}
		c.Status = carStatus(row.Status, row.AuctionState)
		out[i] = c
	}
	return out, nil
}

// running reports whether bidding is open or about to open.
// dealOn reports whether the auction's buyer (buyer_id) still has a deal: being completed, sold,
// or being negotiated. buyer_id is kept when a deal falls through (Unsold, Relisted,
// BuyerBackedOut), so it alone doesn't mean "won".
func dealOn(s dbgen.AuctionState) bool {
	switch s {
	case dbgen.AuctionStateAwaitingCompletion, dbgen.AuctionStateSold,
		dbgen.AuctionStateNegotiation, dbgen.AuctionStateSecondChanceOffer:
		return true
	}
	return false
}

func running(s dbgen.AuctionState) bool {
	return s == dbgen.AuctionStateScheduled || s == dbgen.AuctionStateActive || s == dbgen.AuctionStateExtended
}

// carStatus is a listing's My cars status: its review status until approval, then its auction's.
func carStatus(status dbgen.ListingStatus, a dbgen.NullAuctionState) CarStatus {
	switch status {
	case dbgen.ListingStatusDraft:
		return CarDraft
	case dbgen.ListingStatusPendingReview:
		return CarInReview
	case dbgen.ListingStatusRejected:
		return CarRejected
	}
	if !a.Valid {
		return CarScheduled // approved a moment ago: the auction is being created
	}
	switch a.AuctionState {
	case dbgen.AuctionStateScheduled:
		return CarScheduled
	case dbgen.AuctionStateActive, dbgen.AuctionStateExtended:
		return CarLive
	case dbgen.AuctionStateSold:
		return CarSold
	case dbgen.AuctionStateUnsold:
		return CarUnsold
	case dbgen.AuctionStateRelisted:
		return CarRelisted
	case dbgen.AuctionStateCancelled:
		return CarCancelled
	}
	return CarDeal // ended, awaiting_completion, negotiation, buyer_backed_out, second_chance_offer
}

func optionalText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func optionalInt4(n int) pgtype.Int4 { return pgtype.Int4{Int32: int32(n), Valid: n != 0} }

func optionalInt8(n int64) pgtype.Int8 { return pgtype.Int8{Int64: n, Valid: n != 0} }

// nonNil turns a nil slice into an empty one: pgx sends nil as NULL, and cardinality(NULL)
// is NULL, not 0, which would filter out every row.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (r *PostgresRepository) PublicAuctions(ctx context.Context, limit int) ([]PublicAuction, error) {
	rows, err := r.q.SitemapAuctions(ctx, int32(min(limit, math.MaxInt32)))
	if err != nil {
		return nil, fmt.Errorf("search: public auctions: %w", err)
	}
	out := make([]PublicAuction, len(rows))
	for i, row := range rows {
		out[i] = PublicAuction{ID: row.ID.String(), UpdatedAt: row.UpdatedAt.Time}
	}
	return out, nil
}
