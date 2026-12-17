package auction

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/uow"
)

// Due is an auction with a deadline: the start of a scheduled one, the end of a running one.
type Due struct {
	AuctionID string
	At        time.Time
}

// ChangeFunc changes an auction while its row is locked. tx is that transaction,
// for a caller that writes its own rows with the change (bidding stores the bid).
type ChangeFunc func(ctx context.Context, tx uow.Tx, a *Auction) error

// Repository is the storage the auction service needs. PostgresRepository implements it.
type Repository interface {
	// Create stores a scheduled auction for the listing. It reports false, and stores nothing,
	// if the listing already has an auction.
	Create(ctx context.Context, listingID string, startsAt, endsAt time.Time) (bool, error)
	// CreateMissing creates the scheduled auction of every listing approved by approvedBefore
	// that has none, and returns those listings' IDs. A window that should have started
	// already starts at now instead and keeps its length.
	CreateMissing(ctx context.Context, approvedBefore, now time.Time) ([]string, error)
	// OpenDeals returns the auctions in Negotiation or AwaitingCompletion, last changed at
	// before or earlier.
	OpenDeals(ctx context.Context, before time.Time) ([]*Auction, error)
	// EndedDeals returns those of auctionIDs that have no deal to complete any more, last
	// changed at before or earlier.
	EndedDeals(ctx context.Context, auctionIDs []string, before time.Time) ([]EndedDeal, error)
	// ByListing returns the listing's auction, or ErrNotFound.
	ByListing(ctx context.Context, listingID string) (*Auction, error)
	// ByID returns the auction, or ErrNotFound. Not locked: for reading only.
	ByID(ctx context.Context, id string) (*Auction, error)
	// Change locks the auction (SELECT … FOR UPDATE), calls change and, if change returns nil
	// and changed the auction, saves it, all in one transaction. It returns the
	// auction with its recorded events, to publish after the commit. ErrNotFound if there is
	// no such auction; change's error is returned as it is and nothing is saved.
	Change(ctx context.Context, id string, change ChangeFunc) (*Auction, error)
	// Due returns the auctions whose next deadline is at or before before, in any order.
	Due(ctx context.Context, before time.Time) ([]Due, error)
	// RecordBackOut stores that buyerID backed out of the auction, in the transaction tx of the
	// change that moved it to BuyerBackedOut.
	RecordBackOut(ctx context.Context, tx uow.Tx, auctionID, buyerID string, byModerator bool, at time.Time) error
	// BackedOut returns the buyers who backed out of the auction, read in transaction tx.
	BackedOut(ctx context.Context, tx uow.Tx, auctionID string) ([]string, error)
}

// DB is what the repository needs from Postgres: queries and transactions. *pgxpool.Pool,
// *pgx.Conn and pgx.Tx all have both; on a pgx.Tx, Begin makes a savepoint.
type DB interface {
	dbgen.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository implements Repository with the sqlc queries in db/queries/auctions.sql.
type PostgresRepository struct {
	db DB
	q  *dbgen.Queries
}

// NewPostgresRepository works on a pool, a single connection or a transaction.
func NewPostgresRepository(conn DB) *PostgresRepository {
	return &PostgresRepository{db: conn, q: dbgen.New(conn)}
}

var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) Create(ctx context.Context, listingID string, startsAt, endsAt time.Time) (bool, error) {
	lid, err := parseUUID(listingID)
	if err != nil {
		return false, err
	}
	n, err := r.q.CreateAuction(ctx, dbgen.CreateAuctionParams{
		ListingID: lid,
		StartsAt:  pgtype.Timestamptz{Time: startsAt, Valid: true},
		EndsAt:    pgtype.Timestamptz{Time: endsAt, Valid: true},
	})
	if err != nil {
		return false, fmt.Errorf("auction: create: %w", err)
	}
	return n == 1, nil
}

func (r *PostgresRepository) CreateMissing(ctx context.Context, approvedBefore, now time.Time) ([]string, error) {
	rows, err := r.q.CreateMissingAuctions(ctx, dbgen.CreateMissingAuctionsParams{
		ApprovedBefore: pgtype.Timestamptz{Time: approvedBefore, Valid: true},
		Now:            pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("auction: create missing: %w", err)
	}
	ids := make([]string, len(rows))
	for i, id := range rows {
		ids[i] = id.String()
	}
	return ids, nil
}

func (r *PostgresRepository) OpenDeals(ctx context.Context, before time.Time) ([]*Auction, error) {
	rows, err := r.q.ListOpenDeals(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("auction: open deals: %w", err)
	}
	auctions := make([]*Auction, len(rows))
	for i, row := range rows {
		if auctions[i], err = toAuction(row.Auction, row.Listing); err != nil {
			return nil, err
		}
	}
	return auctions, nil
}

func (r *PostgresRepository) EndedDeals(ctx context.Context, auctionIDs []string, before time.Time) ([]EndedDeal, error) {
	ids := make([]pgtype.UUID, len(auctionIDs))
	for i, id := range auctionIDs {
		var err error
		if ids[i], err = parseUUID(id); err != nil {
			return nil, err
		}
	}
	rows, err := r.q.ListEndedDeals(ctx, dbgen.ListEndedDealsParams{AuctionIds: ids,
		Before: pgtype.Timestamptz{Time: before, Valid: true}})
	if err != nil {
		return nil, fmt.Errorf("auction: ended deals: %w", err)
	}
	ended := make([]EndedDeal, len(rows))
	for i, row := range rows {
		ended[i] = EndedDeal{AuctionID: row.ID.String()}
		for _, buyer := range row.BackedOut {
			ended[i].BackedOut = append(ended[i].BackedOut, buyer.String())
		}
	}
	return ended, nil
}

func (r *PostgresRepository) ByListing(ctx context.Context, listingID string) (*Auction, error) {
	lid, err := parseUUID(listingID)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetAuctionByListing(ctx, lid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("auction: by listing: %w", err)
	}
	return toAuction(row.Auction, row.Listing)
}

func (r *PostgresRepository) ByID(ctx context.Context, id string) (*Auction, error) {
	aid, err := parseUUID(id)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetAuctionByID(ctx, aid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("auction: by id: %w", err)
	}
	return toAuction(row.Auction, row.Listing)
}

func (r *PostgresRepository) RecordBackOut(ctx context.Context, tx uow.Tx, auctionID, buyerID string, byModerator bool, at time.Time) error {
	aid, err := parseUUID(auctionID)
	if err != nil {
		return err
	}
	bid, err := parseUUID(buyerID)
	if err != nil {
		return err
	}
	err = db.Queries(tx).InsertAuctionBackout(ctx, dbgen.InsertAuctionBackoutParams{
		AuctionID: aid, BuyerID: bid, ByModerator: byModerator,
		BackedOutAt: pgtype.Timestamptz{Time: at, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("auction: record back-out: %w", err)
	}
	return nil
}

func (r *PostgresRepository) BackedOut(ctx context.Context, tx uow.Tx, auctionID string) ([]string, error) {
	aid, err := parseUUID(auctionID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Queries(tx).ListAuctionBackouts(ctx, aid)
	if err != nil {
		return nil, fmt.Errorf("auction: backed out: %w", err)
	}
	ids := make([]string, len(rows))
	for i, id := range rows {
		ids[i] = id.String()
	}
	return ids, nil
}

func (r *PostgresRepository) Change(ctx context.Context, id string, change ChangeFunc) (*Auction, error) {
	aid, err := parseUUID(id)
	if err != nil {
		return nil, err
	}
	var a *Auction
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.GetAuctionForUpdate(ctx, aid)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("auction: lock: %w", err)
		}
		if a, err = toAuction(row.Auction, row.Listing); err != nil {
			return err
		}
		before := a.details // an early bid changes HasBids without an event
		if err := change(ctx, db.Tx(tx), a); err != nil {
			return err
		}
		if len(a.events) == 0 && a.details == before { // nothing happened (e.g. a timer that fired too early)
			return nil
		}
		return save(ctx, q, a)
	})
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (r *PostgresRepository) Due(ctx context.Context, before time.Time) ([]Due, error) {
	rows, err := r.q.ListAuctionsDue(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("auction: due: %w", err)
	}
	due := make([]Due, len(rows))
	for i, row := range rows {
		due[i] = Due{AuctionID: row.ID.String(), At: row.DueAt.Time}
	}
	return due, nil
}

// save writes the auction's state and outcome back to its row.
func save(ctx context.Context, q *dbgen.Queries, a *Auction) error {
	d := a.details
	id, err := parseUUID(d.ID)
	if err != nil {
		return err
	}
	var buyer, offerBy pgtype.UUID
	if d.BuyerID != "" {
		if buyer, err = parseUUID(d.BuyerID); err != nil {
			return fmt.Errorf("auction: save: buyer: %w", err)
		}
	}
	if d.OfferBy != "" {
		if offerBy, err = parseUUID(d.OfferBy); err != nil {
			return fmt.Errorf("auction: save: offer by: %w", err)
		}
	}
	err = q.UpdateAuction(ctx, dbgen.UpdateAuctionParams{
		ID:         id,
		State:      dbgen.AuctionState(a.State()),
		StartsAt:   pgtype.Timestamptz{Time: d.StartsAt, Valid: true},
		EndsAt:     pgtype.Timestamptz{Time: d.EndsAt, Valid: true},
		BuyerID:    buyer,
		PriceMinor: pgtype.Int8{Int64: d.Price.Amount, Valid: d.BuyerID != ""},
		// NULL until bidding has ended (CHECK auctions_outcome_matches_state).
		ReserveMet: pgtype.Bool{Bool: d.ReserveMet, Valid: biddingOver(a.State())},
		HasBids:    d.HasBids,
		OfferMinor: pgtype.Int8{Int64: d.Offer.Amount, Valid: d.OfferBy != ""},
		OfferBy:    offerBy,
		DeadlineAt: pgtype.Timestamptz{Time: d.DeadlineAt, Valid: !d.DeadlineAt.IsZero()},
	})
	if err != nil {
		return fmt.Errorf("auction: save: %w", err)
	}
	return nil
}

// biddingOver reports whether the outcome of bidding is known in state s.
func biddingOver(s StateName) bool {
	switch s {
	case StateScheduled, StateActive, StateExtended, StateCancelled:
		return false
	}
	return true
}

// toAuction rebuilds a stored auction (Restore) from its row and its listing's. The listing goes
// through catalog's factory for its type, so the auction gets that type's own sale rules.
func toAuction(row dbgen.Auction, l dbgen.Listing) (*Auction, error) {
	c := money.Currency(l.Currency)
	terms, err := catalog.NewListing(catalog.ListingType(l.Type),
		catalog.Core{SellerID: l.SellerID.String(), CategoryID: l.CategoryID, Title: l.Title},
		catalog.Prices{Currency: c, Start: l.StartPriceMinor.Int64, Reserve: l.ReserveMinor.Int64, BuyNow: l.BuyNowMinor.Int64}) // 0 when NULL
	if err != nil {
		return nil, fmt.Errorf("auction: stored listing %s is invalid: %w", l.ID.String(), err)
	}
	d := Details{
		ID:         row.ID.String(),
		ListingID:  row.ListingID.String(),
		SellerID:   l.SellerID.String(),
		Currency:   c,
		StartsAt:   row.StartsAt.Time.UTC(),
		EndsAt:     row.EndsAt.Time.UTC(),
		Terms:      terms,
		HasBids:    row.HasBids,
		BuyerID:    row.BuyerID.String(), // "" when NULL
		ReserveMet: row.ReserveMet.Bool,
	}
	if row.PriceMinor.Valid {
		d.Price = money.Money{Amount: row.PriceMinor.Int64, Currency: c}
	}
	if row.OfferMinor.Valid {
		d.Offer = money.Money{Amount: row.OfferMinor.Int64, Currency: c}
		d.OfferBy = row.OfferBy.String()
	}
	if row.DeadlineAt.Valid {
		d.DeadlineAt = row.DeadlineAt.Time.UTC()
	}
	a, err := Restore(d, StateName(row.State))
	if err != nil {
		return nil, fmt.Errorf("auction: stored auction %s is invalid: %w", d.ID, err)
	}
	return a, nil
}

// parseUUID parses an ID from outside; one that isn't a UUID can't exist, so it is ErrNotFound.
func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, ErrNotFound
	}
	return id, nil
}
