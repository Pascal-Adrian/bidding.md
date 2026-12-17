package bidding

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/uow"
)

// memRepo is a Repository in memory: one auction's bids and log. It ignores the Tx.
type memRepo struct {
	sheet   Sheet
	records []Record
	account Account
	saveErr error
}

func (r *memRepo) Sheet(context.Context, string) (Sheet, error) {
	s := r.sheet // a copy of the book, like rows read again
	s.Book = &Book{AuctionID: r.sheet.Book.AuctionID, Currency: r.sheet.Book.Currency, Bids: slices.Clone(r.sheet.Book.Bids)}
	return s, nil
}
func (r *memRepo) LockedSheet(ctx context.Context, _ uow.Tx, id string) (Sheet, error) {
	return r.Sheet(ctx, id)
}
func (r *memRepo) LockBidder(context.Context, uow.Tx, string) (Account, error) { return r.account, nil }
func (r *memRepo) Records(context.Context, string) ([]Record, error)           { return r.records, nil }
func (r *memRepo) Save(_ context.Context, _ uow.Tx, rec Record) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.records = append(r.records, rec)
	return rec.apply(r.sheet.Book)
}

// memAuctions is the auction module's side: an active auction, and no transaction (nil Tx).
type memAuctions struct{ locked auction.Locked }

func (a memAuctions) AcceptBid(ctx context.Context, _ string, place auction.PlaceFunc) (auction.Details, error) {
	return a.locked.Details, place(ctx, nil, a.locked)
}
func (a memAuctions) AcceptRetraction(ctx context.Context, _ string, retract auction.PlaceFunc) (auction.Details, error) {
	return a.locked.Details, retract(ctx, nil, a.locked)
}
func (a memAuctions) BuyNow(ctx context.Context, _, _ string, record auction.PlaceFunc) (auction.Details, error) {
	return a.locked.Details, record(ctx, nil, a.locked)
}

// TestExecuteInMemory runs the invoker without a database: an accepted bid is saved, logged and
// published; a refused one, or one that can't be saved, publishes nothing.
func TestExecuteInMemory(t *testing.T) {
	down := errors.New("down")
	active := Account{Active: true}
	tests := []struct {
		name    string
		account Account
		amount  int64
		saveErr error
		wantErr error
	}{
		{"accepted", active, 5_000_00, nil, nil},
		{"below the minimum", active, 4_999_00, nil, ErrBelowMinimum},
		{"deleted account", Account{}, 5_000_00, nil, ErrNotVerified},
		{"backed out before", Account{Active: true, BackedOut: true}, 5_000_00, nil, ErrBanned},
		{"saving fails", active, 5_000_00, down, down},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &memRepo{account: tt.account, saveErr: tt.saveErr, sheet: Sheet{StartPrice: eur(5_000_00),
				CategoryPath: []string{"vehicles", "cars"}, Book: &Book{AuctionID: "auction", Currency: money.EUR}}}
			auctions := memAuctions{auction.Locked{State: auction.StateActive, At: testNow, Details: auction.Details{
				ID: "auction", SellerID: "seller", Currency: money.EUR, EndsAt: testNow.Add(time.Hour)}}}
			bus := &recordingBus{}
			increments := DefaultIncrementSchedule()
			svc := NewService(auctions, repo, DefaultChain(increments, money.PlaceholderRates()),
				BuyNowChain(money.PlaceholderRates()), increments, bus, discardLogger())

			_, err := svc.Execute(context.Background(), PlaceBid{"auction", verified("ana"), eur(tt.amount)})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			want := 1
			if tt.wantErr != nil {
				want = 0
			}
			if len(repo.records) != want || len(repo.sheet.Book.Bids) != want || len(bus.names()) != want {
				t.Errorf("%d logged, %d bids, %d events; want %d of each", len(repo.records), len(repo.sheet.Book.Bids), len(bus.names()), want)
			}
		})
	}
}
