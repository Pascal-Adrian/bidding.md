package catalog

import (
	"context"
	"errors"
	"fmt"
	"time"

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

// NewPostgresRepository works on a pool, a single connection or a transaction. rates converts
// each saved listing's price to EUR; RatesJob converts them again when the rates change.
func NewPostgresRepository(db DB, rates money.Rates) *PostgresRepository {
	return &PostgresRepository{db: db, q: dbgen.New(db), rates: rates}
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
		AuctionStartsAt: optionalTime(core.Schedule.StartsAt),
		AuctionEndsAt:   optionalTime(core.Schedule.EndsAt),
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
		AuctionStartsAt: optionalTime(core.Schedule.StartsAt),
		AuctionEndsAt:   optionalTime(core.Schedule.EndsAt),
	})
	return oneListing("update listing", row, err)
}

func (r *PostgresRepository) DeleteListing(ctx context.Context, id, sellerID string) ([]Photo, error) {
	lid, sid, err := parseIDs(id, sellerID)
	if err != nil {
		return nil, err
	}
	var photos []Photo
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := lockEditable(ctx, q, lid, sid); err != nil {
			return err
		}
		// Read under the lock: no photo can be added between this list and the delete.
		rows, err := q.ListPhotos(ctx, lid)
		if err != nil {
			return err
		}
		photos = toPhotos(rows)
		_, err = q.DeleteListing(ctx, dbgen.DeleteListingParams{ID: lid, SellerID: sid}) // photo rows cascade
		return err
	})
	if err != nil {
		return nil, txError("delete listing", err)
	}
	return photos, nil
}

func (r *PostgresRepository) SubmitListing(ctx context.Context, id, sellerID string, minPhotos int) (Listing, error) {
	lid, sid, err := parseIDs(id, sellerID)
	if err != nil {
		return nil, err
	}
	var row dbgen.Listing
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		// Lock first, like the photo writes: the UPDATE below then starts after any photo
		// change in flight has committed, so its photo count sees it.
		if err := lockEditable(ctx, q, lid, sid); err != nil {
			return err
		}
		// The seller's row too (FOR SHARE): an account being deleted at the same moment either
		// sees this listing in review and refuses, or is seen here as deleted.
		canSell, err := q.LockSeller(ctx, sid)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lock seller: %w", err)
		}
		if !canSell {
			return ErrVerificationRequired
		}
		row, err = q.SubmitListing(ctx, dbgen.SubmitListingParams{
			ID: lid, SellerID: sid, MinPhotos: int32(minPhotos),
		})
		if errors.Is(err, pgx.ErrNoRows) { // locked, so editable: a photo was deleted since the caller counted
			return ValidationError{"photos": fmt.Sprintf("add at least %d photos", minPhotos)}
		}
		return err
	})
	if err != nil {
		return nil, txError("submit listing", err)
	}
	return toListing(row)
}

func (r *PostgresRepository) ReviewListing(ctx context.Context, id, reviewerID string, to Status, reason string, sched Schedule) (Listing, error) {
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
		AuctionStartsAt: optionalTime(sched.StartsAt), AuctionEndsAt: optionalTime(sched.EndsAt),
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

func (r *PostgresRepository) CreatePhoto(ctx context.Context, sellerID string, maxPhotos int, p Photo) (Photo, error) {
	lid, sid, err := parseIDs(p.ListingID, sellerID)
	if err != nil {
		return Photo{}, err
	}
	var created Photo
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := lockEditable(ctx, q, lid, sid); err != nil {
			return err
		}
		n, err := q.CountPhotos(ctx, lid)
		if err != nil {
			return err
		}
		if int(n) >= maxPhotos {
			return ErrTooManyPhotos
		}
		row, err := q.CreatePhoto(ctx, dbgen.CreatePhotoParams{
			ListingID:   lid,
			StorageKey:  p.Key,
			ContentType: p.ContentType,
			Width:       int32(p.Width),
			Height:      int32(p.Height),
			SizeBytes:   int32(p.SizeBytes),
		})
		created = toPhoto(row)
		return err
	})
	if err != nil {
		return Photo{}, txError("create photo", err)
	}
	return created, nil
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
	return toPhotos(rows), nil
}

func (r *PostgresRepository) PhotosByListings(ctx context.Context, listingIDs []string) (map[string][]Photo, error) {
	ids := make([]pgtype.UUID, 0, len(listingIDs))
	for _, id := range listingIDs {
		if uid, err := parseUUID(id); err == nil { // a malformed ID has no photos
			ids = append(ids, uid)
		}
	}
	if len(ids) == 0 {
		return map[string][]Photo{}, nil
	}
	rows, err := r.q.ListPhotosByListingIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("catalog: list photos: %w", err)
	}
	photos := make(map[string][]Photo)
	for _, row := range rows { // ordered by position within each listing
		p := toPhoto(row)
		photos[p.ListingID] = append(photos[p.ListingID], p)
	}
	return photos, nil
}

func (r *PostgresRepository) DeletePhoto(ctx context.Context, listingID, sellerID, photoID string) (Photo, error) {
	lid, sid, err := parseIDs(listingID, sellerID)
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
		if err := lockEditable(ctx, q, lid, sid); err != nil {
			return err
		}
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
	if err != nil {
		return Photo{}, txError("delete photo", err)
	}
	return deleted, nil
}

func (r *PostgresRepository) ReorderPhotos(ctx context.Context, listingID, sellerID string, photoIDs []string) error {
	lid, sid, err := parseIDs(listingID, sellerID)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := lockEditable(ctx, q, lid, sid); err != nil {
			return err
		}
		// The caller checked photoIDs against the photos it read before the lock. Under the lock,
		// the same count and every ID updating one row mean it is still exactly the listing's
		// photos (IDs are unique, the caller checked that too).
		n, err := q.CountPhotos(ctx, lid)
		if err != nil {
			return err
		}
		if int(n) != len(photoIDs) {
			return ErrPhotosChanged
		}
		// The (listing_id, position) constraint is checked at commit, so positions may collide
		// while this loop runs.
		for i, id := range photoIDs {
			pid, err := parseUUID(id)
			if err != nil {
				return ErrPhotosChanged
			}
			n, err := q.SetPhotoPosition(ctx, dbgen.SetPhotoPositionParams{ID: pid, ListingID: lid, Position: int32(i)})
			if err != nil {
				return err
			}
			if n == 0 {
				return ErrPhotosChanged
			}
		}
		return nil
	})
	if err != nil {
		return txError("reorder photos", err)
	}
	return nil
}

// lockEditable locks the seller's draft or rejected listing until tx ends
// (LockEditableListing). No row is ErrNotEditable: the caller already checked that the listing
// exists and is the seller's, so it was submitted or deleted in parallel.
func lockEditable(ctx context.Context, q *dbgen.Queries, listingID, sellerID pgtype.UUID) error {
	_, err := q.LockEditableListing(ctx, dbgen.LockEditableListingParams{ID: listingID, SellerID: sellerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotEditable
	}
	return err
}

// txError returns the catalog's own errors from a transaction as they are, and wraps the rest.
func txError(op string, err error) error {
	for _, sentinel := range []error{ErrNotFound, ErrNotEditable, ErrTooManyPhotos, ErrPhotosChanged, ErrVerificationRequired} {
		if errors.Is(err, sentinel) {
			return sentinel
		}
	}
	return fmt.Errorf("catalog: %s: %w", op, err)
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

func toPhotos(rows []dbgen.ListingPhoto) []Photo {
	photos := make([]Photo, len(rows))
	for i, row := range rows {
		photos[i] = toPhoto(row)
	}
	return photos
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
		Schedule:        Schedule{StartsAt: row.AuctionStartsAt.Time, EndsAt: row.AuctionEndsAt.Time}, // zero when NULL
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

// optionalTime maps the zero time to SQL NULL.
func optionalTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

// parseIDs parses a listing ID and a seller ID (see parseUUID).
func parseIDs(listingID, sellerID string) (pgtype.UUID, pgtype.UUID, error) {
	lid, err := parseUUID(listingID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, err
	}
	sid, err := parseUUID(sellerID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, err
	}
	return lid, sid, nil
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
