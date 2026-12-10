package search

import (
	"context"
	"errors"
	"fmt"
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
	params := dbgen.SearchListingsParams{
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
