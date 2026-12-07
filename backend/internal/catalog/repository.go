package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// PostgresRepository implements Repository with the sqlc queries in
// db/queries/{categories,listings}.sql.
type PostgresRepository struct {
	q *dbgen.Queries
}

// NewPostgresRepository works on a pool, a single connection or a transaction (all dbgen.DBTX).
func NewPostgresRepository(db dbgen.DBTX) *PostgresRepository {
	return &PostgresRepository{q: dbgen.New(db)}
}

var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) ListCategories(ctx context.Context) ([]CategoryRecord, error) {
	rows, err := r.q.ListCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("catalog: list categories: %w", err)
	}
	records := make([]CategoryRecord, len(rows))
	for i, row := range rows {
		records[i] = CategoryRecord{
			ID:       row.ID,
			ParentID: row.ParentID.Int32, // 0 when NULL (Valid is false)
			Slug:     row.Slug,
			Name:     row.Name,
			Position: row.Position,
		}
	}
	return records, nil
}

func (r *PostgresRepository) CreateListing(ctx context.Context, l Listing) (Listing, error) {
	core, p := l.Core(), l.Prices()
	sellerID, err := parseUUID(core.SellerID)
	if err != nil {
		return nil, fmt.Errorf("catalog: create listing: seller: %w", err)
	}
	row, err := r.q.CreateListing(ctx, dbgen.CreateListingParams{
		SellerID:        sellerID,
		CategoryID:      core.CategoryID,
		Type:            dbgen.ListingType(l.Type()),
		Title:           core.Title,
		Description:     core.Description,
		Currency:        dbgen.CurrencyCode(p.Currency),
		StartPriceMinor: optional(p.Start),
		ReserveMinor:    optional(p.Reserve),
		BuyNowMinor:     optional(p.BuyNow),
	})
	if err != nil {
		return nil, fmt.Errorf("catalog: create listing: %w", err)
	}
	return toListing(row)
}

func (r *PostgresRepository) ListingByID(ctx context.Context, id string) (Listing, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetListing(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("catalog: get listing: %w", err)
	}
	return toListing(row)
}

// toListing rebuilds a stored row through its type's factory (the same code path as a new
// listing), so a loaded listing is always a valid product of the right concrete type.
func toListing(row dbgen.Listing) (Listing, error) {
	l, err := NewListing(ListingType(row.Type), Core{
		ID:          row.ID.String(),
		SellerID:    row.SellerID.String(),
		CategoryID:  row.CategoryID,
		Title:       row.Title,
		Description: row.Description,
		CreatedAt:   row.CreatedAt.Time,
	}, Prices{
		Currency: money.Currency(row.Currency),
		Start:    row.StartPriceMinor.Int64, // 0 when NULL
		Reserve:  row.ReserveMinor.Int64,
		BuyNow:   row.BuyNowMinor.Int64,
	})
	if err != nil {
		return nil, fmt.Errorf("catalog: stored listing %s is invalid: %w", row.ID.String(), err)
	}
	return l, nil
}

// optional maps "0 = not set" to SQL NULL.
func optional(minor int64) pgtype.Int8 {
	return pgtype.Int8{Int64: minor, Valid: minor != 0}
}

// parseUUID converts a UUID string into pgx's type. A malformed ID can't exist in the table,
// so it is reported as ErrNotFound rather than a database error.
func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, ErrNotFound
	}
	return id, nil
}
