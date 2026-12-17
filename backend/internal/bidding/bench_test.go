package bidding

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// BenchmarkPlaceBid measures one accepted bid through Service.Execute: the row lock, the
// validation chain, the two inserts and the commit, on committed rows. Each auction gets 100
// bids, then a new one starts, so the book has a realistic size. It needs DATABASE_URL and
// reports the median and the 95th percentile (docs/architecture.md §8, Concurrency):
//
//	go test -run '^$' -bench PlaceBid -benchtime 1000x ./internal/bidding
func BenchmarkPlaceBid(b *testing.B) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL(b))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	svc, auctions, _ := newServices(pool, &recordingBus{})

	var took []time.Duration
	var r running
	for n := 0; b.Loop(); n++ {
		i := n % 100
		if i == 0 {
			b.StopTimer()
			started := startAuction(b, pool, auctions)
			r = started
			b.Cleanup(func() {
				_, _ = pool.Exec(ctx, `DELETE FROM bid_commands WHERE auction_id = $1`, started.auctionID)
				_, _ = pool.Exec(ctx, `DELETE FROM bids WHERE auction_id = $1`, started.auctionID)
				_, _ = pool.Exec(ctx, `DELETE FROM auctions WHERE id = $1`, started.auctionID)
				_, _ = pool.Exec(ctx, `DELETE FROM listings WHERE id = $1`, started.listingID)
				_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1::uuid[])`, append(started.bidders[:], started.sellerID))
			})
			b.StartTimer()
		}
		start := time.Now()
		cmd := PlaceBid{r.auctionID, verified(r.bidders[i%3]), eur(int64(5_000_00 + i*500_00))}
		if _, err := svc.Execute(ctx, cmd); err != nil {
			b.Fatal(err)
		}
		took = append(took, time.Since(start))
	}
	slices.Sort(took)
	b.ReportMetric(float64(took[len(took)/2].Microseconds())/1000, "p50-ms")
	b.ReportMetric(float64(took[len(took)*95/100].Microseconds())/1000, "p95-ms")
}
