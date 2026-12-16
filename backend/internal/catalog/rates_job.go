package catalog

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// DefaultRatesInterval is how often RatesJob looks for new rates. BNM publishes once a day and
// the provider is the caching proxy, so most looks are answered from memory.
const DefaultRatesInterval = 10 * time.Minute

// EURPrices is the storage RatesJob needs; PostgresRepository implements it.
type EURPrices interface {
	// RefreshEURPrices converts the stored EUR price of every listing in another currency again
	// and returns how many changed.
	RefreshEURPrices(ctx context.Context, rates money.Rates) (int64, error)
}

// RatesJob keeps the two things that depend on exchange rates but must not wait for them up to
// date: the snapshot that converts bids and saved prices, and the listings' stored EUR prices,
// which search filters and sorts on.
type RatesJob struct {
	provider money.RateProvider
	snapshot *money.SnapshotRates
	prices   EURPrices
	interval time.Duration
	logger   *slog.Logger
}

func NewRatesJob(provider money.RateProvider, snapshot *money.SnapshotRates, prices EURPrices, interval time.Duration, logger *slog.Logger) *RatesJob {
	return &RatesJob{provider: provider, snapshot: snapshot, prices: prices, interval: interval, logger: logger}
}

// Run refreshes at once and then every interval, until ctx ends.
func (j *RatesJob) Run(ctx context.Context) {
	t := time.NewTicker(j.interval)
	defer t.Stop()
	for {
		if err := j.Refresh(ctx); err != nil && ctx.Err() == nil {
			j.logger.WarnContext(ctx, "catalog: exchange rates not refreshed, using the earlier ones", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Refresh takes the latest rates and converts the stored prices with them. Every run compares
// all prices and writes only those that differ, so a run that failed halfway, or a listing saved
// with the previous rates at the same moment, is put right by the next one.
func (j *RatesJob) Refresh(ctx context.Context) error {
	rates, err := j.provider.Latest(ctx)
	if err != nil {
		return err
	}
	j.snapshot.Set(rates)
	n, err := j.prices.RefreshEURPrices(ctx, j.snapshot)
	if err != nil {
		return err
	}
	if n > 0 {
		j.logger.InfoContext(ctx, "catalog: EUR prices refreshed", "listings", n, "rates_date", rates.Date.Format(time.DateOnly))
	}
	return nil
}

var _ EURPrices = (*PostgresRepository)(nil)

func (r *PostgresRepository) RefreshEURPrices(ctx context.Context, rates money.Rates) (int64, error) {
	rows, err := r.q.ListForeignPrices(ctx)
	if err != nil {
		return 0, fmt.Errorf("catalog: list foreign prices: %w", err)
	}
	var p dbgen.UpdateEURPricesParams
	for _, row := range rows {
		eur, err := rates.ToEUR(ctx, money.Money{Amount: row.StartPriceMinor.Int64, Currency: money.Currency(row.Currency)})
		if err != nil {
			return 0, fmt.Errorf("catalog: price of listing %s in EUR: %w", row.ID.String(), err)
		}
		if eur.Amount == row.PriceEurMinor {
			continue
		}
		p.Ids = append(p.Ids, row.ID)
		p.Currencies = append(p.Currencies, string(row.Currency))
		p.Starts = append(p.Starts, row.StartPriceMinor.Int64)
		p.Eurs = append(p.Eurs, eur.Amount)
	}
	if len(p.Ids) == 0 {
		return 0, nil
	}
	n, err := r.q.UpdateEURPrices(ctx, p)
	if err != nil {
		return 0, fmt.Errorf("catalog: update EUR prices: %w", err)
	}
	return n, nil
}
