package search

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// userID looks up a user the fixture created.
func userID(t *testing.T, tx pgx.Tx, email string) string {
	t.Helper()
	var id string
	if err := tx.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMyBids(t *testing.T) {
	svc, ids, tx := fixtureTx(t)
	ctx := context.Background()
	bidder := userID(t, tx, "bidder@example.md")

	bids, err := svc.MyBids(ctx, bidder)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]MyBid{}
	for _, b := range bids {
		got[b.ListingID] = b
	}
	if len(bids) != 2 || bids[0].ListingID != ids["golf"] { // running auctions first
		t.Fatalf("bids = %+v, want golf (running) then passat", bids)
	}
	if g := got[ids["golf"]]; g.Status != BidWinning || g.MyBid != 900_000 || g.HighBid != 900_000 || g.Title != "Volkswagen Golf 8" {
		t.Errorf("golf = %+v, want winning at 900,000 (the retracted 990,000 doesn't count)", g)
	}
	if p := got[ids["passat"]]; p.Status != BidLost || p.Currency != "MDL" {
		t.Errorf("passat = %+v, want lost (unsold)", p)
	}

	// Someone else bids more on the golf: outbid.
	if _, err := tx.Exec(ctx, `INSERT INTO users (email, password_hash) VALUES ('rival@example.md', 'x')`); err != nil {
		t.Fatal(err)
	}
	rival := userID(t, tx, "rival@example.md")
	if _, err := tx.Exec(ctx, `INSERT INTO bids (auction_id, bidder_id, amount_minor, placed_at) VALUES ($1, $2, 950000, now())`, ids["auction:golf"], rival); err != nil {
		t.Fatal(err)
	}
	bids, err = svc.MyBids(ctx, bidder)
	if err != nil {
		t.Fatal(err)
	}
	if bids[0].Status != BidOutbid || bids[0].HighBid != 950_000 || bids[0].MyBid != 900_000 {
		t.Errorf("golf after the rival's bid = %+v, want outbid", bids[0])
	}
	// The bidder bought the passat, then the deal went on or fell through: only an open deal
	// or a sale is "won" (buyer_id stays set after Unsold, Relisted and BuyerBackedOut).
	for _, tt := range []struct {
		state string
		want  BidStatus
	}{
		{"awaiting_completion", BidWon},
		{"negotiation", BidWon},
		{"second_chance_offer", BidWon},
		{"sold", BidWon},
		{"buyer_backed_out", BidLost},
		{"unsold", BidLost},
		{"relisted", BidLost},
	} {
		if _, err := tx.Exec(ctx, `UPDATE auctions SET state = $2, buyer_id = $3, price_minor = 1000000, reserve_met = true,
				deadline_at = CASE WHEN $2::auction_state IN ('negotiation', 'second_chance_offer') THEN now() + interval '1 day' END
			WHERE id = $1`,
			ids["auction:passat"], tt.state, bidder); err != nil {
			t.Fatalf("%s: %v", tt.state, err)
		}
		bids, err := svc.MyBids(ctx, bidder)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range bids {
			if b.ListingID == ids["passat"] && b.Status != tt.want {
				t.Errorf("passat %s, bidder is buyer_id: status %s, want %s", tt.state, b.Status, tt.want)
			}
		}
	}

	if mine, _ := svc.MyBids(ctx, userID(t, tx, "seller@example.md")); len(mine) != 0 {
		t.Errorf("seller's bids = %+v, want none", mine)
	}
}

func TestMyCars(t *testing.T) {
	svc, ids, tx := fixtureTx(t)
	cars, err := svc.MyCars(context.Background(), userID(t, tx, "seller@example.md"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]MyCar{}
	for _, c := range cars {
		got[c.ListingID] = c
	}
	want := map[string]CarStatus{"golf": CarLive, "bmw": CarLive, "passat": CarUnsold, "rav4": CarScheduled, "draft": CarDraft}
	if len(cars) != len(want) {
		t.Fatalf("cars = %d, want %d", len(cars), len(want))
	}
	for key, status := range want {
		if got[ids[key]].Status != status {
			t.Errorf("%s status = %s, want %s", key, got[ids[key]].Status, status)
		}
	}
	if g := got[ids["golf"]]; g.HighBid != 900_000 || g.BidCount != 2 || g.AuctionID != ids["auction:golf"] || g.EndsAt == nil {
		t.Errorf("golf = %+v, want its auction, high bid and 2 standing bids", g)
	}
	if d := got[ids["draft"]]; d.AuctionID != "" || d.StartsAt != nil {
		t.Errorf("draft = %+v, want no auction", d)
	}
	if b := got[ids["bmw"]]; b.PhotoURL != "/media/listings/"+ids["bmw"]+"/main" {
		t.Errorf("bmw photo = %q", b.PhotoURL)
	}
}

func TestWatchlist(t *testing.T) {
	svc, ids, tx := fixtureTx(t)
	ctx := context.Background()
	bidder := userID(t, tx, "bidder@example.md")
	if _, err := tx.Exec(ctx, `INSERT INTO watchlist (user_id, listing_id) VALUES ($1, $2)`, bidder, ids["bmw"]); err != nil {
		t.Fatal(err)
	}

	res, err := svc.Search(ctx, Filters{ViewerID: bidder, Sort: SortNewest, Page: 1, PageSize: 24})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Cards {
		if c.Watched != (c.ID == ids["bmw"]) {
			t.Errorf("%s watched = %v", c.Title, c.Watched)
		}
	}
	anon, _ := svc.Search(ctx, Filters{Sort: SortNewest, Page: 1, PageSize: 24})
	for _, c := range anon.Cards {
		if c.Watched {
			t.Errorf("anonymous search: %s watched", c.Title)
		}
	}
	only, err := svc.Search(ctx, Filters{ViewerID: bidder, WatchedOnly: true, Sort: SortNewest, Page: 1, PageSize: 24})
	if err != nil {
		t.Fatal(err)
	}
	if only.Total != 1 || only.Cards[0].ID != ids["bmw"] {
		t.Errorf("watchlist = %+v, want only the bmw", only.Cards)
	}
}
