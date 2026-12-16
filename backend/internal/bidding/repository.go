package bidding

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Store reads and writes bids and the command log (sqlc-backed). The methods that take q run
// inside the auction's locked transaction; the others use the store's own connection.
type Store struct {
	db dbgen.DBTX
}

func NewStore(db dbgen.DBTX) *Store { return &Store{db: db} }

// bidContext is what a bid is checked against besides the auction: the listing's currency,
// start price and category path.
type bidContext struct {
	currency     money.Currency
	startPrice   money.Money
	categoryPath []string
}

func (s *Store) context(ctx context.Context, q dbgen.DBTX, auctionID pgtype.UUID) (bidContext, error) {
	row, err := dbgen.New(q).GetBidContext(ctx, auctionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return bidContext{}, auction.ErrNotFound
	}
	if err != nil {
		return bidContext{}, fmt.Errorf("bidding: bid context: %w", err)
	}
	cur := money.Currency(row.Currency)
	return bidContext{
		currency:     cur,
		startPrice:   money.Money{Amount: row.StartPriceMinor.Int64, Currency: cur},
		categoryPath: row.CategoryPath,
	}, nil
}

// lockBidder read-locks the bidder's users row in the transaction q (LockBidder in bids.sql)
// and reports whether the account still exists (not deleted). An unknown bidder doesn't.
func (s *Store) lockBidder(ctx context.Context, q dbgen.DBTX, bidderID string) (bool, error) {
	id, err := parseUUIDs(bidderID)
	if err != nil {
		return false, nil
	}
	ok, err := dbgen.New(q).LockBidder(ctx, id[0])
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("bidding: lock bidder: %w", err)
	}
	return ok, nil
}

// book loads every bid of the auction, retracted ones included, in the order placed.
func (s *Store) book(ctx context.Context, q dbgen.DBTX, auctionID pgtype.UUID, cur money.Currency) (*Book, error) {
	rows, err := dbgen.New(q).ListAuctionBids(ctx, auctionID)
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

// save writes an executed command: its effect on the bids table, then its log entry.
func (s *Store) save(ctx context.Context, q dbgen.DBTX, rec Record) error {
	ids, err := parseUUIDs(rec.AuctionID, rec.IssuedBy, rec.BidID)
	if err != nil {
		return err
	}
	auctionID, issuedBy, bidID := ids[0], ids[1], ids[2]
	at := pgtype.Timestamptz{Time: rec.At, Valid: true}
	queries := dbgen.New(q)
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

// Records returns the auction's command log, in execution order.
func (s *Store) Records(ctx context.Context, auctionID string) ([]Record, error) {
	id, err := parseUUIDs(auctionID)
	if err != nil {
		return nil, err
	}
	c, err := s.context(ctx, s.db, id[0])
	if err != nil {
		return nil, err
	}
	rows, err := dbgen.New(s.db).ListBidCommands(ctx, id[0])
	if err != nil {
		return nil, fmt.Errorf("bidding: list commands: %w", err)
	}
	recs := make([]Record, len(rows))
	for i, r := range rows {
		recs[i] = Record{Seq: r.Seq, Kind: Kind(r.Kind), AuctionID: r.AuctionID.String(),
			IssuedBy: r.IssuedBy.String(), BidID: r.BidID.String(), At: r.ExecutedAt.Time.UTC()}
		if r.AmountMinor.Valid {
			recs[i].Amount = money.Money{Amount: r.AmountMinor.Int64, Currency: c.currency}
		}
	}
	return recs, nil
}

// Book returns the auction's bids as stored.
func (s *Store) Book(ctx context.Context, auctionID string) (*Book, error) {
	id, err := parseUUIDs(auctionID)
	if err != nil {
		return nil, err
	}
	c, err := s.context(ctx, s.db, id[0])
	if err != nil {
		return nil, err
	}
	return s.book(ctx, s.db, id[0], c.currency)
}

// HighBid implements auction.Outcomes: the high bid when the auction ends, read in the
// auction's locked transaction q.
func (s *Store) HighBid(ctx context.Context, q dbgen.DBTX, auctionID string) (auction.Outcome, error) {
	id, err := parseUUIDs(auctionID)
	if err != nil {
		return auction.Outcome{}, err
	}
	c, err := s.context(ctx, q, id[0])
	if err != nil {
		return auction.Outcome{}, err
	}
	row, err := dbgen.New(q).GetHighBid(ctx, id[0])
	if errors.Is(err, pgx.ErrNoRows) {
		return auction.Outcome{}, nil // no standing bid
	}
	if err != nil {
		return auction.Outcome{}, fmt.Errorf("bidding: high bid: %w", err)
	}
	return auction.Outcome{HighBidderID: row.BidderID.String(),
		HighBid: money.Money{Amount: row.AmountMinor, Currency: c.currency}}, nil
}

// NextBid implements auction.Outcomes: the best standing bid from a bidder not in exclude
// (who a second-chance offer goes to), read in the auction's locked transaction q.
func (s *Store) NextBid(ctx context.Context, q dbgen.DBTX, auctionID string, exclude []string) (auction.Outcome, error) {
	ids, err := parseUUIDs(append([]string{auctionID}, exclude...)...)
	if err != nil {
		return auction.Outcome{}, err
	}
	c, err := s.context(ctx, q, ids[0])
	if err != nil {
		return auction.Outcome{}, err
	}
	row, err := dbgen.New(q).GetNextBid(ctx, dbgen.GetNextBidParams{AuctionID: ids[0], Exclude: ids[1:]})
	if errors.Is(err, pgx.ErrNoRows) {
		return auction.Outcome{}, nil // nobody left
	}
	if err != nil {
		return auction.Outcome{}, fmt.Errorf("bidding: next bid: %w", err)
	}
	return auction.Outcome{HighBidderID: row.BidderID.String(),
		HighBid: money.Money{Amount: row.AmountMinor, Currency: c.currency}}, nil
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
