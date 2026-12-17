package checkout

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// newTestTx returns a transaction rolled back when the test ends. Needs a migrated database
// (TestMain migrates); without DATABASE_URL the test is skipped.
func newTestTx(t *testing.T) pgx.Tx {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres repository test")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback(ctx)
		_ = conn.Close(ctx)
	})
	return tx
}

// fixture is a seller and a buyer (with a verified phone), a listing and its auction.
type fixture struct {
	seller, buyer        string
	buyerEmail           string
	listingID, auctionID string
}

func insertFixture(t *testing.T, tx pgx.Tx) fixture {
	t.Helper()
	ctx := context.Background()
	tag := strings.ToLower(rand.Text())
	f := fixture{buyerEmail: "checkout-buyer-" + tag + "@example.md"}
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`,
		"checkout-seller-"+tag+"@example.md").Scan(&f.seller); err != nil {
		t.Fatalf("insert seller: %v", err)
	}
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash, phone) VALUES ($1, 'x', $2) RETURNING id::text`,
		f.buyerEmail, "+3736"+tag[:7]).Scan(&f.buyer); err != nil {
		t.Fatalf("insert buyer: %v", err)
	}
	if err := tx.QueryRow(ctx, `INSERT INTO listings (seller_id, category_id, type, title, currency,
			start_price_minor, price_eur_minor, status)
		VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'), 'english_auction', '2018 Skoda Octavia',
			'EUR', 500000, 500000, 'approved') RETURNING id::text`, f.seller).Scan(&f.listingID); err != nil {
		t.Fatalf("insert listing: %v", err)
	}
	now := time.Now()
	if err := tx.QueryRow(ctx, `INSERT INTO auctions (listing_id, starts_at, ends_at) VALUES ($1, $2, $3) RETURNING id::text`,
		f.listingID, now, now.Add(time.Hour)).Scan(&f.auctionID); err != nil {
		t.Fatalf("insert auction: %v", err)
	}
	return f
}

// TestPostgresRepository walks one order through its life and checks the conditional updates.
func TestPostgresRepository(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx)
	f := insertFixture(t, tx)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)

	o, err := repo.CreateOrder(ctx, Order{AuctionID: f.auctionID, ListingID: f.listingID, BuyerID: f.buyer,
		SellerID: f.seller, Price: money.Money{Amount: 1_460_000, Currency: money.EUR},
		DeadlineAt: at.Add(DealDeadline), CreatedAt: at})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if o.ID == "" || o.Status != StatusAwaitingFee || o.Fee.Status != FeeUnpaid || !o.DeadlineAt.Equal(at.Add(DealDeadline)) {
		t.Fatalf("created %+v", o)
	}
	again, err := repo.CreateOrder(ctx, Order{AuctionID: f.auctionID, ListingID: f.listingID, BuyerID: f.buyer,
		SellerID: f.seller, Price: o.Price, DeadlineAt: at, CreatedAt: at})
	if err != nil || again.ID != o.ID {
		t.Errorf("second CreateOrder for the auction: %s, %v; want the same order", again.ID, err)
	}

	other := insertFixture(t, tx) // its auction has no order
	buyers, err := repo.OrderBuyers(ctx, []string{f.auctionID, other.auctionID})
	if err != nil || len(buyers) != 1 || buyers[f.auctionID] != f.buyer {
		t.Errorf("OrderBuyers = %v, %v; want only %s", buyers, err, f.auctionID)
	}

	openIDs := func() []string {
		t.Helper()
		open, err := repo.OpenOrders(ctx)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, len(open))
		for i, order := range open {
			ids[i] = order.ID
		}
		return ids
	}
	if ids := openIDs(); !slices.Contains(ids, o.ID) {
		t.Errorf("OpenOrders = %v, want the new order", ids)
	}

	d, err := repo.DetailsByAuction(ctx, f.auctionID, f.seller)
	if err != nil || d.ID != o.ID || d.ListingTitle != "2018 Skoda Octavia" || d.CategoryID == 0 ||
		d.Buyer.Email != f.buyerEmail || d.Buyer.Phone == "" || d.Seller.Phone != "" {
		t.Errorf("DetailsByAuction = %+v, %v", d, err)
	}
	if _, err := repo.Details(ctx, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Details(bad id): %v, want ErrNotFound", err)
	}

	// Steps are refused before the fee is paid.
	if _, err := repo.SetStep(ctx, o.ID, RoleBuyer, 1, true, at); !errors.Is(err, ErrConflict) {
		t.Errorf("SetStep before the fee: %v, want ErrConflict", err)
	}

	fee := Fee{Amount: money.Money{Amount: 43_800, Currency: money.EUR}, Provider: payment.MAIB, Ref: "maib-1",
		RedirectURL: "https://maib.example/pay/maib-1"}
	o, err = repo.StartFee(ctx, o.ID, fee, at)
	if err != nil || o.Fee.Status != FeePending || o.Fee.Ref != "maib-1" || !o.Fee.ChargedAt.Equal(at) || o.Fee.Amount != fee.Amount {
		t.Fatalf("StartFee = %+v, %v", o.Fee, err)
	}
	fee.Ref = "maib-2"
	if _, err := repo.StartFee(ctx, o.ID, fee, at.Add(time.Minute)); !errors.Is(err, ErrConflict) {
		t.Errorf("second charge while pending: %v, want ErrConflict", err)
	}
	if o, err = repo.StartFee(ctx, o.ID, fee, at.Add(ChargeExpiry+time.Second)); err != nil || o.Fee.Ref != "maib-2" {
		t.Fatalf("charge after ChargeExpiry: %+v, %v", o.Fee, err)
	}
	if got, err := repo.OrderByFeeRef(ctx, payment.MAIB, "maib-2"); err != nil || got.ID != o.ID {
		t.Errorf("OrderByFeeRef = %s, %v", got.ID, err)
	}
	if _, err := repo.SettleFee(ctx, payment.MAIB, "maib-1", FeePaid, at); !errors.Is(err, ErrNotFound) {
		t.Errorf("settling the replaced charge: %v, want ErrNotFound", err)
	}
	paidAt := at.Add(time.Hour)
	if o, err = repo.SettleFee(ctx, payment.MAIB, "maib-2", FeePaid, paidAt); err != nil ||
		o.Fee.Status != FeePaid || o.Status != StatusInProgress || !o.Fee.PaidAt.Equal(paidAt) {
		t.Fatalf("SettleFee(paid) = %+v, %v", o, err)
	}
	if _, err := repo.SettleFee(ctx, payment.MAIB, "maib-2", FeeFailed, paidAt); !errors.Is(err, ErrNotFound) {
		t.Errorf("settling twice: %v, want ErrNotFound", err)
	}

	// Steps: bits set and cleared atomically; confirming needs all four.
	for _, n := range []int{1, 2, 4} {
		if o, err = repo.SetStep(ctx, o.ID, RoleBuyer, n, true, at); err != nil {
			t.Fatal(err)
		}
	}
	if o.BuyerSteps != 0b1011 || o.SellerSteps != 0 {
		t.Errorf("steps buyer %04b seller %04b", o.BuyerSteps, o.SellerSteps)
	}
	if o, err = repo.SetStep(ctx, o.ID, RoleBuyer, 2, false, at); err != nil || o.BuyerSteps != 0b1001 {
		t.Errorf("clearing step 2: %04b, %v; want 1001", o.BuyerSteps, err)
	}
	if _, err := repo.Confirm(ctx, o.ID, RoleBuyer, at); !errors.Is(err, ErrConflict) {
		t.Errorf("confirm with 3 steps: %v, want ErrConflict", err)
	}
	if _, err := repo.Complete(ctx, o.ID, at); !errors.Is(err, ErrConflict) {
		t.Errorf("complete before both confirmed: %v, want ErrConflict", err)
	}
	for _, role := range []Role{RoleBuyer, RoleSeller} {
		for n := 1; n <= ChecklistSteps; n++ {
			if o, err = repo.SetStep(ctx, o.ID, role, n, true, at); err != nil {
				t.Fatal(err)
			}
		}
		if o, err = repo.Confirm(ctx, o.ID, role, at); err != nil {
			t.Fatalf("Confirm(%s): %v", role, err)
		}
	}
	if _, err := repo.SetStep(ctx, o.ID, RoleBuyer, 1, false, at); !errors.Is(err, ErrConflict) {
		t.Errorf("unticking after confirming: %v, want ErrConflict", err)
	}
	if n, err := repo.CompletedPurchases(ctx, f.buyer); err != nil || n != 0 {
		t.Errorf("CompletedPurchases before completing = %d, %v; want 0", n, err)
	}
	if o, err = repo.Complete(ctx, o.ID, paidAt); err != nil || o.Status != StatusCompleted || !o.CompletedAt.Equal(paidAt) {
		t.Fatalf("Complete = %+v, %v", o, err)
	}
	if ids := openIDs(); slices.Contains(ids, o.ID) {
		t.Errorf("OpenOrders = %v, still has the completed order", ids)
	}
	for _, tt := range []struct {
		user string
		want int
	}{{f.buyer, 1}, {f.seller, 0}, {"not-a-uuid", 0}} {
		if n, err := repo.CompletedPurchases(ctx, tt.user); err != nil || n != tt.want {
			t.Errorf("CompletedPurchases(%s) = %d, %v; want %d", tt.user, n, err, tt.want)
		}
	}
	if _, err := repo.Complete(ctx, o.ID, paidAt); !errors.Is(err, ErrConflict) {
		t.Errorf("completing twice: %v, want ErrConflict", err)
	}
}

// TestPostgresSettleLateFee: a replaced charge paid after all becomes the paid fee and opens
// the order; once the fee is paid, another late charge is refused (the facade refunds it).
func TestPostgresSettleLateFee(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx)
	f := insertFixture(t, tx)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)

	o, err := repo.CreateOrder(ctx, Order{AuctionID: f.auctionID, ListingID: f.listingID, BuyerID: f.buyer,
		SellerID: f.seller, Price: money.Money{Amount: 1_460_000, Currency: money.EUR},
		DeadlineAt: at.Add(DealDeadline), CreatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.StartFee(ctx, o.ID, Fee{Amount: money.Money{Amount: 43_800, Currency: money.EUR},
		Provider: payment.MAIB, Ref: "maib-current", RedirectURL: "https://maib.example/pay"}, at); err != nil {
		t.Fatal(err)
	}
	late := Fee{Amount: money.Money{Amount: 860_000, Currency: money.MDL}, Provider: payment.MIA, Ref: "mia-old"}
	paidAt := at.Add(time.Hour)
	o, err = repo.SettleLateFee(ctx, o.ID, late, paidAt)
	if err != nil || o.Fee.Status != FeePaid || o.Fee.Ref != "mia-old" || o.Fee.Provider != payment.MIA ||
		o.Fee.Amount != late.Amount || o.Fee.RedirectURL != "" || !o.Fee.PaidAt.Equal(paidAt) ||
		!o.Fee.ChargedAt.Equal(at) || o.Status != StatusInProgress {
		t.Fatalf("SettleLateFee = %+v, %v", o, err)
	}
	if got, err := repo.OrderByFeeRef(ctx, payment.MIA, "mia-old"); err != nil || got.ID != o.ID {
		t.Errorf("OrderByFeeRef(late charge) = %s, %v", got.ID, err)
	}
	late.Ref = "mia-older"
	if _, err := repo.SettleLateFee(ctx, o.ID, late, paidAt); !errors.Is(err, ErrConflict) {
		t.Errorf("SettleLateFee on a paid fee: %v, want ErrConflict", err)
	}
}

// TestPostgresPaidAfterCancel: a cancelled order's pending charge is never marked paid, by
// SettleFee or SettleLateFee; RefundFee records it as refunded, once.
func TestPostgresPaidAfterCancel(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx)
	f := insertFixture(t, tx)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	o, err := repo.CreateOrder(ctx, Order{AuctionID: f.auctionID, ListingID: f.listingID, BuyerID: f.buyer,
		SellerID: f.seller, Price: money.Money{Amount: 1_460_000, Currency: money.EUR},
		DeadlineAt: at.Add(DealDeadline), CreatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	fee := money.Money{Amount: 43_800, Currency: money.EUR}
	if _, err := repo.StartFee(ctx, o.ID, Fee{Amount: fee, Provider: payment.MAIB, Ref: "maib-1",
		RedirectURL: "https://maib.example/pay"}, at); err != nil {
		t.Fatal(err)
	}
	if err := repo.CancelOpen(ctx, f.auctionID, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	later := at.Add(time.Hour)
	if _, err := repo.SettleFee(ctx, payment.MAIB, "maib-1", FeePaid, later); !errors.Is(err, ErrNotFound) {
		t.Errorf("SettleFee(paid) on a cancelled order: %v, want ErrNotFound", err)
	}
	if _, err := repo.SettleLateFee(ctx, o.ID, Fee{Amount: fee, Provider: payment.MIA, Ref: "mia-old"}, later); !errors.Is(err, ErrConflict) {
		t.Errorf("SettleLateFee on a cancelled order: %v, want ErrConflict", err)
	}
	got, err := repo.RefundFee(ctx, payment.MAIB, "maib-1", later)
	if err != nil || got.Fee.Status != FeeRefunded || got.Status != StatusCancelled || !got.Fee.PaidAt.IsZero() {
		t.Fatalf("RefundFee = %+v, %v; want the cancelled order with the fee refunded", got, err)
	}
	if _, err := repo.RefundFee(ctx, payment.MAIB, "maib-1", later); !errors.Is(err, ErrNotFound) {
		t.Errorf("RefundFee twice: %v, want ErrNotFound", err)
	}
}

// TestOrdersConstraints: the CHECKs refuse rows the facade would never write.
func TestOrdersConstraints(t *testing.T) {
	tx := newTestTx(t)
	f := insertFixture(t, tx)
	ctx := context.Background()
	insert := `INSERT INTO orders (auction_id, listing_id, buyer_id, seller_id, price_minor, currency,
		deadline_at, created_at, updated_at, status, fee_status, fee_ref)
		VALUES ($1, $2, $3, $4, 100, 'EUR', now(), now(), now(), $5, $6, $7)`
	tests := []struct {
		name, buyer, status, feeStatus string
		ref                            *string
	}{
		{"buyer is the seller", f.seller, "awaiting_fee", "unpaid", nil},
		{"in progress without a paid fee", f.buyer, "in_progress", "unpaid", nil},
		{"pending without its charge fields", f.buyer, "awaiting_fee", "pending", ptr("maib-1")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sp, err := tx.Begin(ctx) // a savepoint: the failed insert aborts only it
			if err != nil {
				t.Fatal(err)
			}
			defer sp.Rollback(ctx)
			if _, err := sp.Exec(ctx, insert, f.auctionID, f.listingID, tt.buyer, f.seller, tt.status, tt.feeStatus, tt.ref); err == nil {
				t.Error("insert accepted")
			}
		})
	}
}

func ptr(s string) *string { return &s }

// TestPostgresCancel: a cancelled order frees the auction for a new one; each party finds the
// newest order they are in.
func TestPostgresCancel(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx)
	f := insertFixture(t, tx)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	newOrder := func(buyer string, at time.Time) Order {
		t.Helper()
		o, err := repo.CreateOrder(ctx, Order{AuctionID: f.auctionID, ListingID: f.listingID, BuyerID: buyer,
			SellerID: f.seller, Price: money.Money{Amount: 1_000_000, Currency: money.EUR}, DeadlineAt: at.Add(DealDeadline), CreatedAt: at})
		if err != nil {
			t.Fatalf("CreateOrder: %v", err)
		}
		return o
	}
	first := newOrder(f.buyer, at)
	if _, err := repo.Cancel(ctx, f.auctionID, f.seller, at); !errors.Is(err, ErrConflict) {
		t.Errorf("cancel for someone who isn't the buyer: %v, want ErrConflict", err)
	}
	c, err := repo.Cancel(ctx, f.auctionID, f.buyer, at.Add(time.Hour))
	if err != nil || c.Status != StatusCancelled || !c.CancelledAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("Cancel = %+v, %v", c, err)
	}
	if _, err := repo.Cancel(ctx, f.auctionID, f.buyer, at); !errors.Is(err, ErrConflict) {
		t.Errorf("cancelling twice: %v, want ErrConflict", err)
	}
	fee := Fee{Amount: money.Money{Amount: 5000, Currency: money.EUR}, Provider: payment.MAIB, Ref: "x", RedirectURL: "u"}
	if _, err := repo.StartFee(ctx, first.ID, fee, at); !errors.Is(err, ErrConflict) {
		t.Errorf("charging a cancelled order: %v, want ErrConflict", err)
	}

	var nextBuyer string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`,
		"checkout-next-"+strings.ToLower(rand.Text())+"@example.md").Scan(&nextBuyer); err != nil {
		t.Fatal(err)
	}
	second := newOrder(nextBuyer, at.Add(2*time.Hour))
	if second.ID == first.ID {
		t.Fatal("the second-chance buyer got the cancelled order")
	}
	if again := newOrder(nextBuyer, at.Add(3*time.Hour)); again.ID != second.ID {
		t.Errorf("a repeated AuctionWon made another open order")
	}
	if d, err := repo.DetailsByAuction(ctx, f.auctionID, f.seller); err != nil || d.ID != second.ID {
		t.Errorf("seller finds %s, %v; want the new order", d.ID, err)
	}
	if d, err := repo.DetailsByAuction(ctx, f.auctionID, f.buyer); err != nil || d.ID != first.ID || d.Status != StatusCancelled {
		t.Errorf("old buyer finds %s (%s), %v; want their cancelled order", d.ID, d.Status, err)
	}
}

// TestPostgresRefundDue: closing a deal with a paid fee cancels the order and marks the fee
// refund_due in one write; RefundFee settles it and the time it was paid stays. A buyer who
// backs out keeps the fee paid.
func TestPostgresRefundDue(t *testing.T) {
	at := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	paidOrder := func(t *testing.T) (*PostgresRepository, fixture, Order) {
		t.Helper()
		tx := newTestTx(t)
		repo, f, ctx := NewPostgresRepository(tx), insertFixture(t, tx), context.Background()
		o, err := repo.CreateOrder(ctx, Order{AuctionID: f.auctionID, ListingID: f.listingID, BuyerID: f.buyer,
			SellerID: f.seller, Price: money.Money{Amount: 1_460_000, Currency: money.EUR},
			DeadlineAt: at.Add(DealDeadline), CreatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartFee(ctx, o.ID, Fee{Amount: money.Money{Amount: 43_800, Currency: money.EUR},
			Provider: payment.MAIB, Ref: "maib-1", RedirectURL: "https://maib.example/pay"}, at); err != nil {
			t.Fatal(err)
		}
		if o, err = repo.SettleFee(ctx, payment.MAIB, "maib-1", FeePaid, at); err != nil {
			t.Fatal(err)
		}
		return repo, f, o
	}
	// The dev database may hold other refunds; only ours is checked.
	due := func(t *testing.T, repo *PostgresRepository, id string) bool {
		t.Helper()
		orders, err := repo.RefundsDue(context.Background())
		if err != nil {
			t.Fatalf("RefundsDue: %v", err)
		}
		return slices.ContainsFunc(orders, func(o Order) bool { return o.ID == id && o.Fee.Status == FeeRefundDue })
	}

	t.Run("deal closed", func(t *testing.T) {
		repo, f, o := paidOrder(t)
		ctx := context.Background()
		if err := repo.CancelOpen(ctx, f.auctionID, at.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if !due(t, repo, o.ID) {
			t.Fatal("the paid fee of a closed deal isn't due back")
		}
		got, err := repo.RefundFee(ctx, payment.MAIB, "maib-1", at.Add(2*time.Hour))
		if err != nil || got.Fee.Status != FeeRefunded || !got.Fee.PaidAt.Equal(at) {
			t.Fatalf("RefundFee = %+v, %v; want refunded, paid time kept", got.Fee, err)
		}
		if due(t, repo, o.ID) {
			t.Error("still due after RefundFee")
		}
	})
	t.Run("buyer backed out", func(t *testing.T) {
		repo, f, o := paidOrder(t)
		got, err := repo.Cancel(context.Background(), f.auctionID, f.buyer, at.Add(time.Hour))
		if err != nil || got.Fee.Status != FeePaid || due(t, repo, o.ID) {
			t.Errorf("Cancel = fee %s, %v; want the fee kept", got.Fee.Status, err)
		}
	})
}

// TestPostgresOverdueAndCancelOpen: MarkOverdue flags an open order past its deadline once;
// CancelOpen cancels it whoever the buyer, and is a no-op without an open order.
func TestPostgresOverdueAndCancelOpen(t *testing.T) {
	tx := newTestTx(t)
	repo := NewPostgresRepository(tx)
	f := insertFixture(t, tx)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	o, err := repo.CreateOrder(ctx, Order{AuctionID: f.auctionID, ListingID: f.listingID, BuyerID: f.buyer,
		SellerID: f.seller, Price: money.Money{Amount: 1_000_000, Currency: money.EUR}, DeadlineAt: at.Add(DealDeadline), CreatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	// The dev database may hold other open orders; only ours is checked.
	flagged := func(now time.Time) bool {
		t.Helper()
		orders, err := repo.MarkOverdue(ctx, now)
		if err != nil {
			t.Fatalf("MarkOverdue: %v", err)
		}
		for _, x := range orders {
			if x.ID == o.ID {
				return true
			}
		}
		return false
	}
	if flagged(o.DeadlineAt.Add(-time.Second)) {
		t.Error("flagged before the deadline")
	}
	if !flagged(o.DeadlineAt) {
		t.Error("not flagged at the deadline")
	}
	if flagged(o.DeadlineAt.Add(time.Hour)) {
		t.Error("flagged twice")
	}
	if err := repo.CancelOpen(ctx, f.auctionID, at.Add(DealDeadline+time.Hour)); err != nil {
		t.Fatalf("CancelOpen: %v", err)
	}
	d, err := repo.DetailsByAuction(ctx, f.auctionID, f.buyer)
	if err != nil || d.Status != StatusCancelled || d.OverdueAt.IsZero() {
		t.Errorf("after CancelOpen: %s overdue=%s, %v", d.Status, d.OverdueAt, err)
	}
	if err := repo.CancelOpen(ctx, f.auctionID, at); err != nil {
		t.Errorf("CancelOpen without an open order: %v", err)
	}
}
