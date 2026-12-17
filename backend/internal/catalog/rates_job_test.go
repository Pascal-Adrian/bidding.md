package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

type stubRates struct {
	rates money.ExchangeRates
	err   error
}

func (s *stubRates) Latest(context.Context) (money.ExchangeRates, error) { return s.rates, s.err }

// TestRatesJobRefresh: new rates reach the snapshot and the stored EUR prices of listings in
// other currencies; while the provider fails, both keep the earlier ones.
func TestRatesJobRefresh(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	snapshot := &money.SnapshotRates{}
	repo := NewPostgresRepository(tx, snapshot)
	var sellerID string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('rates-job@example.md', 'x')
		RETURNING id::text`).Scan(&sellerID); err != nil {
		t.Fatal(err)
	}
	var category int32
	if err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE slug = 'sedan'`).Scan(&category); err != nil {
		t.Fatal(err)
	}
	create := func(c money.Currency) string {
		l, err := NewListing(TypeEnglishAuction, Core{SellerID: sellerID, CategoryID: category, Title: "Car"},
			Prices{Currency: c, Start: 1_000_000})
		if err != nil {
			t.Fatal(err)
		}
		if l, err = repo.CreateListing(ctx, l); err != nil {
			t.Fatal(err)
		}
		return l.Core().ID
	}
	lei, euro := create(money.MDL), create(money.EUR)
	want := func(when string, leiInEUR int64) {
		t.Helper()
		for id, price := range map[string]int64{lei: leiInEUR, euro: 1_000_000} {
			var got int64
			if err := tx.QueryRow(ctx, `SELECT price_eur_minor FROM listings WHERE id = $1`, id).Scan(&got); err != nil || got != price {
				t.Errorf("%s: EUR price %d, %v; want %d", when, got, err, price)
			}
		}
	}
	want("placeholder rates", 51_282)

	provider := &stubRates{rates: money.ExchangeRates{MDLPer: map[money.Currency]money.Rate{
		money.EUR: {Num: 20, Den: 1}, money.USD: {Num: 18, Den: 1}}}}
	job := NewRatesJob(provider, snapshot, repo, DefaultRatesInterval, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := job.Refresh(ctx); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	want("at 20 lei", 50_000)
	if n, err := repo.RefreshEURPrices(ctx, snapshot); err != nil || n != 0 {
		t.Errorf("same rates again: %d changed, %v; want 0", n, err)
	}

	provider.err = errors.New("BNM is down")
	if err := job.Refresh(ctx); err == nil {
		t.Error("Refresh hid the provider's error")
	}
	want("while BNM is down", 50_000)
	if eur, err := snapshot.ToEUR(ctx, money.Money{Amount: 2_000, Currency: money.MDL}); err != nil || eur.Amount != 100 {
		t.Errorf("snapshot while BNM is down: %v, %v; want the earlier rates", eur, err)
	}
}
