package bidding

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/uow"
)

// Repository is the storage the bidding service needs. PostgresRepository implements it; the
// service's unit tests use one in memory. The methods that take tx run inside the auction's
// locked transaction.
type Repository interface {
	// Sheet returns what a bid on the auction is checked against. auction.ErrNotFound if there
	// is no such auction. LockedSheet is the same, read in tx.
	Sheet(ctx context.Context, auctionID string) (Sheet, error)
	LockedSheet(ctx context.Context, tx uow.Tx, auctionID string) (Sheet, error)
	// LockBidder keeps the bidder's account from being deleted until tx ends, and returns its
	// standing. The zero Account for an unknown bidder.
	LockBidder(ctx context.Context, tx uow.Tx, bidderID string) (Account, error)
	// Save stores an executed command: its effect on the bids, and its log entry.
	Save(ctx context.Context, tx uow.Tx, rec Record) error
	// Records returns the auction's command log, in execution order.
	Records(ctx context.Context, auctionID string) ([]Record, error)
}

// Sheet is an auction as bidding stores it: its bids (retracted ones included, in the order
// placed), start price and category path.
type Sheet struct {
	Book         *Book
	StartPrice   money.Money
	CategoryPath []string // slugs from the root, e.g. vehicles, cars, sedan
}

// Account is a bidder's standing, read when they bid.
type Account struct {
	Active    bool // the account exists and isn't deleted
	BackedOut bool // they backed out of an auction they had won
}

// PostgresRepository implements Repository, and auction.Outcomes, with the sqlc queries in
// db/queries/bids.sql.
type PostgresRepository struct {
	q *dbgen.Queries
}

// NewPostgresRepository works on a pool, a single connection or a transaction (all dbgen.DBTX).
func NewPostgresRepository(conn dbgen.DBTX) *PostgresRepository {
	return &PostgresRepository{q: dbgen.New(conn)}
}

var (
	_ Repository       = (*PostgresRepository)(nil)
	_ auction.Outcomes = (*PostgresRepository)(nil)
)

func (r *PostgresRepository) Sheet(ctx context.Context, auctionID string) (Sheet, error) {
	return sheet(ctx, r.q, auctionID)
}

func (r *PostgresRepository) LockedSheet(ctx context.Context, tx uow.Tx, auctionID string) (Sheet, error) {
	return sheet(ctx, db.Queries(tx), auctionID)
}

func sheet(ctx context.Context, q *dbgen.Queries, auctionID string) (Sheet, error) {
	id, err := parseUUIDs(auctionID)
	if err != nil {
		return Sheet{}, err
	}
	row, err := bidContext(ctx, q, id[0])
	if err != nil {
		return Sheet{}, err
	}
	cur := money.Currency(row.Currency)
	b, err := book(ctx, q, id[0], cur)
	if err != nil {
		return Sheet{}, err
	}
	return Sheet{Book: b, StartPrice: money.Money{Amount: row.StartPriceMinor.Int64, Currency: cur},
		CategoryPath: row.CategoryPath}, nil
}

func bidContext(ctx context.Context, q *dbgen.Queries, auctionID pgtype.UUID) (dbgen.GetBidContextRow, error) {
	row, err := q.GetBidContext(ctx, auctionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return dbgen.GetBidContextRow{}, auction.ErrNotFound
	}
	if err != nil {
		return dbgen.GetBidContextRow{}, fmt.Errorf("bidding: bid context: %w", err)
	}
	return row, nil
}

func (r *PostgresRepository) LockBidder(ctx context.Context, tx uow.Tx, bidderID string) (Account, error) {
	id, err := parseUUIDs(bidderID)
	if err != nil {
		return Account{}, nil // no such account
	}
	row, err := db.Queries(tx).LockBidder(ctx, id[0])
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, nil
	}
	if err != nil {
		return Account{}, fmt.Errorf("bidding: lock bidder: %w", err)
	}
	return Account{Active: row.Active, BackedOut: row.BackedOut}, nil
}

// book loads every bid of the auction, retracted ones included, in the order placed.
func book(ctx context.Context, q *dbgen.Queries, auctionID pgtype.UUID, cur money.Currency) (*Book, error) {
	rows, err := q.ListAuctionBids(ctx, auctionID)
	if err != nil {
		return nil, fmt.Errorf("bidding: list bids: %w", err)
	}
	b := &Book{AuctionID: auctionID.String(), Currency: cur, Bids: make([]Bid, len(rows))}
	for i, r := range rows {
		b.Bids[i] = Bid{ID: r.ID.String(), BidderID: r.BidderID.String(),
			Amount: money.Money{Amount: r.AmountMinor, Currency: cur}, PlacedAt: r.PlacedAt.Time.UTC()}
		if r.RetractedAt.Valid {
			b.Bids[i].RetractedAt = r.RetractedAt.Time.UTC()
		}
	}
	return b, nil
}

func (r *PostgresRepository) Save(ctx context.Context, tx uow.Tx, rec Record) error {
	ids, err := parseUUIDs(rec.AuctionID, rec.IssuedBy, rec.BidID)
	if err != nil {
		return err
	}
	auctionID, issuedBy, bidID := ids[0], ids[1], ids[2]
	at := pgtype.Timestamptz{Time: rec.At, Valid: true}
	queries := db.Queries(tx)
	var amount pgtype.Int8
	switch rec.Kind {
	case KindPlaceBid, KindBuyNow:
		amount = pgtype.Int8{Int64: rec.Amount.Amount, Valid: true}
		err = queries.InsertBid(ctx, dbgen.InsertBidParams{ID: bidID, AuctionID: auctionID,
			BidderID: issuedBy, AmountMinor: rec.Amount.Amount, PlacedAt: at})
	case KindRetractBid:
		var n int64
		n, err = queries.RetractBid(ctx, dbgen.RetractBidParams{ID: bidID, RetractedAt: at})
		if err == nil && n != 1 {
			err = ErrAlreadyRetracted // the book said it stood: the row lock makes this a bug
		}
	default:
		err = fmt.Errorf("unknown command kind %q", rec.Kind)
	}
	if err != nil {
		return fmt.Errorf("bidding: save %s: %w", rec.Kind, err)
	}
	err = queries.InsertBidCommand(ctx, dbgen.InsertBidCommandParams{AuctionID: auctionID,
		Kind: dbgen.BidCommandKind(rec.Kind), IssuedBy: issuedBy, BidID: bidID, AmountMinor: amount, ExecutedAt: at})
	if err != nil {
		return fmt.Errorf("bidding: log %s: %w", rec.Kind, err)
	}
	return nil
}

func (r *PostgresRepository) Records(ctx context.Context, auctionID string) ([]Record, error) {
	id, err := parseUUIDs(auctionID)
	if err != nil {
		return nil, err
	}
	c, err := bidContext(ctx, r.q, id[0])
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListBidCommands(ctx, id[0])
	if err != nil {
		return nil, fmt.Errorf("bidding: list commands: %w", err)
	}
	recs := make([]Record, len(rows))
	for i, row := range rows {
		recs[i] = Record{Seq: row.Seq, Kind: Kind(row.Kind), AuctionID: row.AuctionID.String(),
			IssuedBy: row.IssuedBy.String(), BidID: row.BidID.String(), At: row.ExecutedAt.Time.UTC()}
		if row.AmountMinor.Valid {
			recs[i].Amount = money.Money{Amount: row.AmountMinor.Int64, Currency: money.Currency(c.Currency)}
		}
	}
	return recs, nil
}

// HighBid implements auction.Outcomes: the high bid when the auction ends, read in the
// auction's locked transaction tx.
func (r *PostgresRepository) HighBid(ctx context.Context, tx uow.Tx, auctionID string) (auction.Outcome, error) {
	id, err := parseUUIDs(auctionID)
	if err != nil {
		return auction.Outcome{}, err
	}
	q := db.Queries(tx)
	c, err := bidContext(ctx, q, id[0])
	if err != nil {
		return auction.Outcome{}, err
	}
	row, err := q.GetHighBid(ctx, id[0])
	if errors.Is(err, pgx.ErrNoRows) {
		return auction.Outcome{}, nil // no standing bid
	}
	if err != nil {
		return auction.Outcome{}, fmt.Errorf("bidding: high bid: %w", err)
	}
	return auction.Outcome{HighBidderID: row.BidderID.String(),
		HighBid: money.Money{Amount: row.AmountMinor, Currency: money.Currency(c.Currency)}}, nil
}

// NextBid implements auction.Outcomes: the best standing bid from a bidder not in exclude
// (who a second-chance offer goes to), read in the auction's locked transaction tx.
func (r *PostgresRepository) NextBid(ctx context.Context, tx uow.Tx, auctionID string, exclude []string) (auction.Outcome, error) {
	ids, err := parseUUIDs(append([]string{auctionID}, exclude...)...)
	if err != nil {
		return auction.Outcome{}, err
	}
	q := db.Queries(tx)
	c, err := bidContext(ctx, q, ids[0])
	if err != nil {
		return auction.Outcome{}, err
	}
	row, err := q.GetNextBid(ctx, dbgen.GetNextBidParams{AuctionID: ids[0], Exclude: ids[1:]})
	if errors.Is(err, pgx.ErrNoRows) {
		return auction.Outcome{}, nil // nobody left
	}
	if err != nil {
		return auction.Outcome{}, fmt.Errorf("bidding: next bid: %w", err)
	}
	return auction.Outcome{HighBidderID: row.BidderID.String(),
		HighBid: money.Money{Amount: row.AmountMinor, Currency: money.Currency(c.Currency)}}, nil
}

func parseUUIDs(ss ...string) ([]pgtype.UUID, error) {
	ids := make([]pgtype.UUID, len(ss))
	for i, s := range ss {
		if err := ids[i].Scan(s); err != nil {
			return nil, fmt.Errorf("%w: id %q", auction.ErrNotFound, s)
		}
	}
	return ids, nil
}
