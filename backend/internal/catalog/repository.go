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

// DB is what the repository needs from Postgres: queries (dbgen.DBTX) and transactions.
// *pgxpool.Pool, *pgx.Conn and pgx.Tx all have both; on a pgx.Tx, Begin makes a savepoint.
type DB interface {
	dbgen.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository implements Repository with the sqlc queries in
// db/queries/{categories,listings,photos}.sql.
type PostgresRepository struct {
	db    DB
	q     *dbgen.Queries
	rates money.Rates // fills listings.price_eur_minor, which search filters and sorts on
}

// NewPostgresRepository works on a pool, a single connection or a transaction. Prices are
// converted to EUR with placeholder rates until the BNM exchange-rate adapter exists.
func NewPostgresRepository(db DB) *PostgresRepository {
	return &PostgresRepository{db: db, q: dbgen.New(db), rates: money.PlaceholderRates()}
}

// priceEUR is the listing's card price (ListPrice) in EUR minor units.
func (r *PostgresRepository) priceEUR(ctx context.Context, l Listing) (int64, error) {
	eur, err := r.rates.ToEUR(ctx, ListPrice(l))
	if err != nil {
		return 0, fmt.Errorf("catalog: price in EUR: %w", err)
	}
	return eur.Amount, nil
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
	priceEUR, err := r.priceEUR(ctx, l)
	if err != nil {
		return nil, err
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
		PriceEurMinor:   priceEUR,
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
	return oneListing("get listing", row, err)
}

func (r *PostgresRepository) UpdateListing(ctx context.Context, id string, l Listing) (Listing, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return nil, err
	}
	core, p := l.Core(), l.Prices()
	sellerID, err := parseUUID(core.SellerID)
	if err != nil {
		return nil, err
	}
	priceEUR, err := r.priceEUR(ctx, l)
	if err != nil {
		return nil, err
	}
	row, err := r.q.UpdateListing(ctx, dbgen.UpdateListingParams{
		ID:              uid,
		SellerID:        sellerID,
		CategoryID:      core.CategoryID,
		Type:            dbgen.ListingType(l.Type()),
		Title:           core.Title,
		Description:     core.Description,
		Currency:        dbgen.CurrencyCode(p.Currency),
		StartPriceMinor: optional(p.Start),
		ReserveMinor:    optional(p.Reserve),
		BuyNowMinor:     optional(p.BuyNow),
		PriceEurMinor:   priceEUR,
	})
	return oneListing("update listing", row, err)
}

func (r *PostgresRepository) DeleteListing(ctx context.Context, id, sellerID string) error {
	uid, err := parseUUID(id)
	if err != nil {
		return err
	}
	sid, err := parseUUID(sellerID)
	if err != nil {
		return err
	}
	n, err := r.q.DeleteListing(ctx, dbgen.DeleteListingParams{ID: uid, SellerID: sid})
	if err != nil {
		return fmt.Errorf("catalog: delete listing: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) SubmitListing(ctx context.Context, id, sellerID string, minPhotos int) (Listing, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return nil, err
	}
	sid, err := parseUUID(sellerID)
	if err != nil {
		return nil, err
	}
	row, err := r.q.SubmitListing(ctx, dbgen.SubmitListingParams{
		ID: uid, SellerID: sid, MinPhotos: int32(minPhotos),
	})
	return oneListing("submit listing", row, err)
}

func (r *PostgresRepository) ReviewListing(ctx context.Context, id, reviewerID string, to Status, reason string) (Listing, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return nil, err
	}
	rid, err := parseUUID(reviewerID)
	if err != nil {
		return nil, err
	}
	row, err := r.q.ReviewListing(ctx, dbgen.ReviewListingParams{
		ID: uid, ReviewedBy: rid, Status: dbgen.ListingStatus(to), RejectionReason: reason,
	})
	return oneListing("review listing", row, err)
}

func (r *PostgresRepository) ListingsBySeller(ctx context.Context, sellerID string) ([]Listing, error) {
	sid, err := parseUUID(sellerID)
	if err != nil {
		return nil, nil // a malformed ID owns nothing
	}
	rows, err := r.q.ListListingsBySeller(ctx, sid)
	return manyListings(rows, err)
}

func (r *PostgresRepository) ListingsByStatus(ctx context.Context, status Status) ([]Listing, error) {
	rows, err := r.q.ListListingsByStatus(ctx, dbgen.ListingStatus(status))
	return manyListings(rows, err)
}

func (r *PostgresRepository) CreatePhoto(ctx context.Context, p Photo) (Photo, error) {
	lid, err := parseUUID(p.ListingID)
	if err != nil {
		return Photo{}, err
	}
	row, err := r.q.CreatePhoto(ctx, dbgen.CreatePhotoParams{
		ListingID:   lid,
		StorageKey:  p.Key,
		ContentType: p.ContentType,
		Width:       int32(p.Width),
		Height:      int32(p.Height),
		SizeBytes:   int32(p.SizeBytes),
	})
	if err != nil {
		return Photo{}, fmt.Errorf("catalog: create photo: %w", err)
	}
	return toPhoto(row), nil
}

func (r *PostgresRepository) Photos(ctx context.Context, listingID string) ([]Photo, error) {
	lid, err := parseUUID(listingID)
	if err != nil {
		return nil, nil
	}
	rows, err := r.q.ListPhotos(ctx, lid)
	if err != nil {
		return nil, fmt.Errorf("catalog: list photos: %w", err)
	}
	photos := make([]Photo, len(rows))
	for i, row := range rows {
		photos[i] = toPhoto(row)
	}
	return photos, nil
}

func (r *PostgresRepository) DeletePhoto(ctx context.Context, listingID, photoID string) (Photo, error) {
	lid, err := parseUUID(listingID)
	if err != nil {
		return Photo{}, err
	}
	pid, err := parseUUID(photoID)
	if err != nil {
		return Photo{}, err
	}
	var deleted Photo
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.DeletePhoto(ctx, dbgen.DeletePhotoParams{ID: pid, ListingID: lid})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		deleted = toPhoto(row)
		return q.ShiftPhotosDown(ctx, dbgen.ShiftPhotosDownParams{ListingID: lid, Position: row.Position})
	})
	if errors.Is(err, ErrNotFound) {
		return Photo{}, ErrNotFound
	}
	if err != nil {
		return Photo{}, fmt.Errorf("catalog: delete photo: %w", err)
	}
	return deleted, nil
}

func (r *PostgresRepository) ReorderPhotos(ctx context.Context, listingID string, photoIDs []string) error {
	lid, err := parseUUID(listingID)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		// The (listing_id, position) constraint is checked at commit, so positions may collide
		// while this loop runs.
		for i, id := range photoIDs {
			pid, err := parseUUID(id)
			if err != nil {
				return err
			}
			n, err := q.SetPhotoPosition(ctx, dbgen.SetPhotoPositionParams{ID: pid, ListingID: lid, Position: int32(i)})
			if err != nil {
				return err
			}
			if n == 0 {
				return ErrNotFound
			}
		}
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("catalog: reorder photos: %w", err)
	}
	return nil
}

// oneListing converts the result of a single-row listing query: no row is ErrNotFound.
func oneListing(op string, row dbgen.Listing, err error) (Listing, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("catalog: %s: %w", op, err)
	}
	return toListing(row)
}

func manyListings(rows []dbgen.Listing, err error) ([]Listing, error) {
	if err != nil {
		return nil, fmt.Errorf("catalog: list listings: %w", err)
	}
	listings := make([]Listing, len(rows))
	for i, row := range rows {
		l, err := toListing(row)
		if err != nil {
			return nil, err
		}
		listings[i] = l
	}
	return listings, nil
}

func toPhoto(row dbgen.ListingPhoto) Photo {
	return Photo{
		ID:          row.ID.String(),
		ListingID:   row.ListingID.String(),
		Key:         row.StorageKey,
		Position:    int(row.Position),
		ContentType: row.ContentType,
		Width:       int(row.Width),
		Height:      int(row.Height),
		SizeBytes:   int(row.SizeBytes),
	}
}

// toListing rebuilds a stored row through its type's factory (the same code path as a new
// listing), so a loaded listing is always a valid product of the right concrete type.
func toListing(row dbgen.Listing) (Listing, error) {
	l, err := NewListing(ListingType(row.Type), Core{
		ID:              row.ID.String(),
		SellerID:        row.SellerID.String(),
		CategoryID:      row.CategoryID,
		Title:           row.Title,
		Description:     row.Description,
		CreatedAt:       row.CreatedAt.Time,
		Status:          Status(row.Status),
		RejectionReason: row.RejectionReason,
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
