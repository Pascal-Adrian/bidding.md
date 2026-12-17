package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
)

// car is one seeded listing. Listings are created through the catalog repository, so the
// EUR price is filled the way production fills it.
type car struct {
	key                       string // name used in the tests
	typ                       catalog.ListingType
	prices                    catalog.Prices
	make, model               string
	year, mileage             int
	fuel, gearbox, drivetrain string
	region, sector            string
	approvedAgo               time.Duration // 0 = still a draft
	photo                     bool
}

var seed = []car{
	{key: "golf", typ: catalog.TypeEnglishAuction, prices: catalog.Prices{Start: 800_000},
		make: "Volkswagen", model: "Golf 8", year: 2020, mileage: 60_000, fuel: "petrol", gearbox: "manual",
		drivetrain: "fwd", region: "orhei", approvedAgo: 4 * time.Hour},
	{key: "bmw", typ: catalog.TypeEnglishAuction, prices: catalog.Prices{Start: 1_500_000},
		make: "BMW", model: "320d", year: 2018, mileage: 120_000, fuel: "diesel", gearbox: "automatic",
		drivetrain: "rwd", region: "chisinau", sector: "botanica", approvedAgo: 3 * time.Hour, photo: true},
	{key: "passat", typ: catalog.TypeReserveAuction, prices: catalog.Prices{Currency: "MDL", Start: 19_500_000, Reserve: 30_000_000},
		make: "Volkswagen", model: "Passat B8 Variant", year: 2016, mileage: 200_000, fuel: "diesel", gearbox: "manual",
		drivetrain: "fwd", region: "balti", approvedAgo: 2 * time.Hour},
	{key: "rav4", typ: catalog.TypeBuyItNow, prices: catalog.Prices{Currency: "USD", Start: 3_000_000, BuyNow: 3_500_000},
		make: "Toyota", model: "RAV4", year: 2021, mileage: 40_000, fuel: "hybrid", gearbox: "automatic",
		drivetrain: "awd", region: "chisinau", sector: "centru", approvedAgo: time.Hour, photo: true},
	{key: "draft", typ: catalog.TypeEnglishAuction, prices: catalog.Prices{Start: 100_000},
		make: "Dacia", model: "Logan", year: 2019, mileage: 90_000, fuel: "lpg", gearbox: "manual",
		drivetrain: "fwd", region: "orhei"},
}

// fixture seeds the listings in a rolled-back transaction and returns the service and the
// listing IDs by key (auction IDs as "auction:<key>").
func fixture(t *testing.T) (*Service, map[string]string) {
	t.Helper()
	svc, ids, _ := fixtureTx(t)
	return svc, ids
}

// fixtureTx is fixture that also returns the transaction, for tests that change the seed.
func fixtureTx(t *testing.T) (*Service, map[string]string, pgx.Tx) {
	t.Helper()
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres search test")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx); _ = conn.Close(ctx) })

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	// Only the seeded listings count: hide whatever the dev database (or another package's test)
	// holds by making it a draft, which search never shows. Rolled back. Not a DELETE: listings
	// with an auction can't be deleted (auctions_listing_id_fkey).
	exec(`UPDATE listings SET status = 'draft' WHERE status = 'approved'`)

	var sellerID string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('seller@example.md', 'x') RETURNING id::text`).Scan(&sellerID); err != nil {
		t.Fatal(err)
	}
	var sedanID int32
	if err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE slug = 'sedan'`).Scan(&sedanID); err != nil {
		t.Fatal(err)
	}

	repo := catalog.NewPostgresRepository(tx, money.PlaceholderRates())
	ids := map[string]string{}
	for _, c := range seed {
		l, err := catalog.NewListing(c.typ, catalog.Core{SellerID: sellerID, CategoryID: sedanID, Title: c.make + " " + c.model}, c.prices)
		if err != nil {
			t.Fatalf("%s: %v", c.key, err)
		}
		created, err := repo.CreateListing(ctx, l)
		if err != nil {
			t.Fatalf("%s: %v", c.key, err)
		}
		id := created.Core().ID
		ids[c.key] = id
		exec(`INSERT INTO cars (listing_id, make, model, year, mileage_km, fuel, gearbox, drivetrain,
				engine_cc, power_hp, color, vin, steering, region, sector, highlights)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 1968, 150, 'grey', 'WVWZZZ3CZJE123456', 'left', $9, $10, $11)`,
			id, c.make, c.model, c.year, c.mileage, c.fuel, c.gearbox, c.drivetrain, c.region, c.sector, c.key+" highlights")
		if c.approvedAgo > 0 {
			exec(`UPDATE listings SET status = 'approved', reviewed_at = now() - $2::interval WHERE id = $1`,
				id, c.approvedAgo.String())
		}
		if c.photo {
			exec(`INSERT INTO listing_photos (listing_id, storage_key, position, content_type, width, height, size_bytes)
				VALUES ($1, $2, 0, 'image/jpeg', 640, 480, 1000), ($1, $2 || '-2', 1, 'image/jpeg', 640, 480, 1000)`,
				id, "listings/"+id+"/main")
		}
	}

	// Auctions (stored directly: the states are what search reads, not how they are reached).
	//   bmw    live, ends in 1 hour (ending today unless that is past midnight in Chișinău)
	//   golf   live, ends in 3 days, high bid €9,000 (under its €8,000 start… above it)
	//   passat ended unsold, reserve not met; high bid 214,500 lei = €11,000 at its stored rate
	//   rav4   scheduled, starts tomorrow
	var bidderID string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('bidder@example.md', 'x') RETURNING id::text`).Scan(&bidderID); err != nil {
		t.Fatal(err)
	}
	auction := func(key, state, startsIn, endsIn, reserveMet string) {
		t.Helper()
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO auctions (listing_id, state, starts_at, ends_at, reserve_met)
			VALUES ($1, $2, now() + $3::interval, now() + $4::interval, nullif($5, '')::boolean) RETURNING id::text`,
			ids[key], state, startsIn, endsIn, reserveMet).Scan(&id)
		if err != nil {
			t.Fatalf("auction %s: %v", key, err)
		}
		ids["auction:"+key] = id
	}
	auction("bmw", "active", "-1 day", "1 hour", "")
	auction("golf", "active", "-1 day", "3 days", "")
	auction("passat", "unsold", "-8 days", "-1 day", "false")
	auction("rav4", "scheduled", "1 day", "8 days", "")
	bid := func(key string, amount int64, retracted bool) {
		t.Helper()
		exec(`INSERT INTO bids (auction_id, bidder_id, amount_minor, placed_at, retracted_at)
			VALUES ($1, $2, $3, now() - interval '1 hour', CASE WHEN $4::boolean THEN now() END)`,
			ids["auction:"+key], bidderID, amount, retracted)
	}
	bid("golf", 850_000, false)
	bid("golf", 900_000, false)
	bid("golf", 990_000, true) // retracted: doesn't count
	bid("passat", 21_450_000, false)

	disk, err := storage.NewLocalDisk(t.TempDir(), "/media")
	if err != nil {
		t.Fatal(err)
	}
	return NewService(NewPostgresRepository(tx), disk), ids, tx
}

func keysOf(ids map[string]string, cards []Card) []string {
	byID := map[string]string{}
	for k, id := range ids {
		if !strings.HasPrefix(k, "auction:") {
			byID[id] = k
		}
	}
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = byID[c.ID]
	}
	return out
}

func TestSearchFiltersAndSorts(t *testing.T) {
	svc, ids := fixture(t)
	tests := []struct {
		query string
		want  []string
	}{
		{"", []string{"bmw", "golf", "rav4", "passat"}}, // ending soonest: running by end, upcoming, results; never the draft
		{"sort=newest", []string{"rav4", "passat", "bmw", "golf"}},
		{"sort=price_asc", []string{"golf", "passat", "bmw", "rav4"}}, // bid €9,000 · bid 214,500 lei = €11,000 · €15,000 · $30,000 = €27,600
		{"sort=price_desc", []string{"rav4", "bmw", "passat", "golf"}},
		{"sort=year_desc", []string{"rav4", "golf", "bmw", "passat"}},
		{"sort=mileage_asc", []string{"rav4", "golf", "bmw", "passat"}},
		{"make=bmw", []string{"bmw"}},
		{"make=volkswagen&model=passat", []string{"passat"}},
		{"model=golf", []string{"golf"}},
		{"model=Golf_", nil}, // _ is literal, not LIKE's any-character
		{"yearMin=2017&yearMax=2020", []string{"bmw", "golf"}},
		{"priceMax=1100000", []string{"golf", "passat"}}, // the MDL listing's bid at exactly €11,000
		{"priceMax=1000000", []string{"golf"}},           // the current bid counts, not the start price
		{"priceMin=1100001", []string{"bmw", "rav4"}},
		{"mileageMax=100000", []string{"golf", "rav4"}},
		{"fuel=diesel", []string{"bmw", "passat"}},
		{"fuel=hybrid,diesel", []string{"bmw", "rav4", "passat"}},
		{"gearbox=manual", []string{"golf", "passat"}},
		{"drivetrain=awd", []string{"rav4"}},
		{"region=chisinau", []string{"bmw", "rav4"}},
		{"region=chisinau&sector=centru", []string{"rav4"}},
		{"region=balti,orhei", []string{"golf", "passat"}},
		{"noReserve=true", []string{"bmw", "golf", "rav4"}}, // buy-it-now never has a reserve
		{"fuel=electric", nil},
		{"status=upcoming", []string{"rav4"}},
		{"status=live", []string{"bmw", "golf"}}, // includes the ones ending today
		{"status=ending_today", endingToday()},
		{"status=results", []string{"passat"}},
	}
	for _, tt := range tests {
		q, _ := url.ParseQuery(tt.query)
		f, err := ParseFilters(q)
		if err != nil {
			t.Fatalf("%q: %v", tt.query, err)
		}
		res, err := svc.Search(context.Background(), f)
		if err != nil {
			t.Fatalf("%q: %v", tt.query, err)
		}
		got := keysOf(ids, res.Cards)
		if !slices.Equal(got, tt.want) && !(len(got) == 0 && len(tt.want) == 0) {
			t.Errorf("%q: got %v, want %v", tt.query, got, tt.want)
		}
		if res.Total != len(tt.want) {
			t.Errorf("%q: total %d, want %d", tt.query, res.Total, len(tt.want))
		}
	}
}

// TestSearchQuery: the header's search box (?q=) matches every word in the make, model, title
// or VIN, case-insensitive; LIKE's wildcards are literal.
func TestSearchQuery(t *testing.T) {
	svc, ids, tx := fixtureTx(t)
	ctx := context.Background()
	if _, err := tx.Exec(ctx, `UPDATE cars SET vin = 'WBA8E1C55JA765432' WHERE listing_id = $1`, ids["bmw"]); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		q    string
		want []string
	}{
		{"volkswagen", []string{"golf", "passat"}},
		{"toyota passat", nil}, // every word must match
		{"Passat b8", []string{"passat"}},
		{"rav", []string{"rav4"}},
		{"wba8e1c55ja765432", []string{"bmw"}}, // a full VIN, any case
		{"WBA8E1", []string{"bmw"}},            // or its start
		{"golf_8", nil},                        // _ is literal
		{"%", nil},
		{"logan", nil}, // the draft is never shown
	}
	for _, tt := range tests {
		f, err := ParseFilters(url.Values{"q": {tt.q}})
		if err != nil {
			t.Fatalf("%q: %v", tt.q, err)
		}
		res, err := svc.Search(ctx, f)
		if err != nil {
			t.Fatalf("%q: %v", tt.q, err)
		}
		got := keysOf(ids, res.Cards)
		slices.Sort(got)
		want := slices.Clone(tt.want)
		slices.Sort(want)
		if !slices.Equal(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Errorf("q=%q: got %v, want %v", tt.q, got, want)
		}
	}
}

func TestSearchPaging(t *testing.T) {
	svc, ids := fixture(t)
	for _, tt := range []struct {
		page int
		want []string
	}{{1, []string{"bmw", "golf"}}, {2, []string{"rav4", "passat"}}, {3, nil}} {
		res, err := svc.Search(context.Background(), Filters{Sort: SortEndingSoonest, Page: tt.page, PageSize: 2})
		if err != nil {
			t.Fatal(err)
		}
		got := keysOf(ids, res.Cards)
		if (len(got) > 0 || len(tt.want) > 0) && !slices.Equal(got, tt.want) {
			t.Errorf("page %d: %v, want %v", tt.page, got, tt.want)
		}
		if res.Total != 4 || res.Page != tt.page || res.PageSize != 2 {
			t.Errorf("page %d: total %d, page %d, size %d; want total 4 (also past the last page)", tt.page, res.Total, res.Page, res.PageSize)
		}
	}
}

func TestSearchCards(t *testing.T) {
	svc, ids := fixture(t)
	res, err := svc.Search(context.Background(), Filters{Sort: SortEndingSoonest, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	cards := map[string]Card{}
	for _, c := range res.Cards {
		cards[c.ID] = c
	}

	bmwStatus := StatusLive
	if len(endingToday()) > 0 {
		bmwStatus = StatusEndingToday
	}
	bmw := cards[ids["bmw"]]
	if bmw.Title != "BMW 320d" || bmw.Highlights != "bmw highlights" || bmw.Region != "chisinau" || bmw.Sector != "botanica" ||
		bmw.PhotoURL != "/media/listings/"+ids["bmw"]+"/main" || !bmw.NoReserve || bmw.Status != bmwStatus ||
		bmw.Price != 1_500_000 || bmw.Currency != "EUR" || bmw.PriceEUR != 1_500_000 || bmw.PriceIsBid ||
		bmw.AuctionID != ids["auction:bmw"] || bmw.StartsAt == nil || bmw.EndsAt == nil || !bmw.EndsAt.After(time.Now()) {
		t.Errorf("bmw card (live, no bids: start price) = %+v", bmw)
	}
	golf := cards[ids["golf"]]
	if golf.Status != StatusLive || golf.Price != 900_000 || !golf.PriceIsBid || golf.PriceEUR != 900_000 {
		t.Errorf("golf card (live, the retracted €9,900 doesn't count) = %+v", golf)
	}
	passat := cards[ids["passat"]]
	if passat.Status != StatusResults || passat.Price != 21_450_000 || passat.Currency != "MDL" || passat.PriceEUR != 1_100_000 ||
		!passat.PriceIsBid || passat.NoReserve || passat.PhotoURL != "" {
		t.Errorf("passat card (ended, reserve, MDL bid scaled to EUR, no photo) = %+v", passat)
	}
	rav4 := cards[ids["rav4"]]
	if rav4.Status != StatusUpcoming || rav4.Price != 3_000_000 || rav4.Currency != "USD" || rav4.PriceEUR != 2_760_000 ||
		!rav4.NoReserve || rav4.Type != "buy_it_now" || rav4.StartsAt == nil {
		t.Errorf("rav4 card (scheduled buy-it-now: start price, no reserve, USD) = %+v", rav4)
	}
}

func TestSearchHandler(t *testing.T) {
	svc, ids := fixture(t)
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	get := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.Search(rec, httptest.NewRequest(http.MethodGet, "/api/search?"+query, nil))
		return rec
	}

	rec := get("make=bmw")
	var body struct {
		Items []map[string]any `json:"items"`
		Page  int              `json:"page"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 || body.Total != 1 || len(body.Items) != 1 {
		t.Fatalf("make=bmw: %d %s", rec.Code, rec.Body)
	}
	item := body.Items[0]
	if item["id"] != ids["bmw"] || item["auctionId"] != ids["auction:bmw"] || item["photoUrl"] != "/media/listings/"+ids["bmw"]+"/main" ||
		item["noReserve"] != true || item["priceEur"] != float64(1_500_000) || item["startsAt"] == nil || item["endsAt"] == nil {
		t.Errorf("item = %v", item)
	}

	if rec := get("status=upcoming&make=bmw"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("status=upcoming&make=bmw: %d %s, want an empty list", rec.Code, rec.Body)
	}
	if rec := get("make=dacia"); !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("draft listing found: %s", rec.Body)
	}
	if rec := get("priceMin=9&priceMax=1"); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"priceMax"`) {
		t.Errorf("bad filters: %d %s, want 422 naming priceMax", rec.Code, rec.Body)
	}
}

// endingToday is the expected ending_today tab: bmw ends in an hour, which is still today in
// Chișinău unless the test runs in the last hour before midnight there.
func endingToday() []string {
	loc, err := time.LoadLocation("Europe/Chisinau")
	if err != nil {
		panic(err)
	}
	now := time.Now().In(loc)
	if now.Add(time.Hour).Day() == now.Day() {
		return []string{"bmw"}
	}
	return nil
}

func TestAuctionView(t *testing.T) {
	svc, ids := fixture(t)
	ctx := context.Background()

	golf, err := svc.Auction(ctx, ids["auction:golf"])
	if err != nil {
		t.Fatal(err)
	}
	if golf.ListingID != ids["golf"] || golf.Phase != PhaseLive || golf.Title != "Volkswagen Golf 8" || golf.Currency != "EUR" ||
		golf.StartPrice != 800_000 || golf.BuyNowPrice != 0 || golf.HighBid != 900_000 || golf.BidCount != 2 || golf.BidderCount != 1 ||
		golf.HasReserve || golf.ReserveMet || !golf.EndsAt.After(time.Now()) {
		t.Errorf("golf (live, two standing bids by one bidder) = %+v", golf)
	}
	if c := golf.Car; c.Make != "Volkswagen" || c.Year != 2020 || c.Fuel != "petrol" || c.Body != "Sedan" || c.EngineCC != 1968 ||
		c.PowerHP != 150 || c.Color != "grey" || c.Steering != "left" || c.VIN != "WVWZZZ3CZJE••••••" || c.Highlights != "golf highlights" {
		t.Errorf("golf car (VIN masked) = %+v", c)
	}
	if golf.Seller.EmailVerified || golf.Seller.PhoneVerified || golf.Seller.Since.IsZero() {
		t.Errorf("golf seller = %+v", golf.Seller)
	}

	bmw, err := svc.Auction(ctx, ids["auction:bmw"])
	if err != nil {
		t.Fatal(err)
	}
	if len(bmw.Photos) != 2 || bmw.Photos[0].URL != "/media/listings/"+ids["bmw"]+"/main" || bmw.Photos[0].Width != 640 || bmw.HighBid != 0 {
		t.Errorf("bmw (photos in order, no bids) = %+v", bmw)
	}

	passat, err := svc.Auction(ctx, ids["auction:passat"])
	if err != nil {
		t.Fatal(err)
	}
	if passat.Phase != PhaseEnded || !passat.HasReserve || passat.ReserveMet || passat.HighBid != 21_450_000 {
		t.Errorf("passat (ended, reserve not met) = %+v", passat)
	}

	rav4, err := svc.Auction(ctx, ids["auction:rav4"])
	if err != nil {
		t.Fatal(err)
	}
	if rav4.Phase != PhaseUpcoming || rav4.BuyNowPrice != 3_500_000 || rav4.HasReserve {
		t.Errorf("rav4 (scheduled buy-it-now) = %+v", rav4)
	}

	for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		if _, err := svc.Auction(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Auction(%q) = %v, want ErrNotFound", id, err)
		}
	}
}

// TestAuctionReserve: while the auction runs, reserveMet follows the high bid against the
// hidden reserve; cancelled auctions are neither public nor in search.
func TestAuctionReserve(t *testing.T) {
	svc, ids, tx := fixtureTx(t)
	ctx := context.Background()
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	get := func(id string) *httptest.ResponseRecorder {
		r := chi.NewRouter()
		r.Get("/api/auctions/{auctionID}", h.Auction)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auctions/"+id, nil))
		return rec
	}

	rec := get(ids["auction:passat"])
	var body map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("passat: %d %s", rec.Code, rec.Body)
	}
	if body["noReserve"] != false || body["reserveMet"] != false || body["phase"] != "ended" || body["highBid"] != float64(21_450_000) ||
		body["buyNowPrice"] != nil || strings.Contains(rec.Body.String(), "30000000") || strings.Contains(rec.Body.String(), "reservePrice") {
		t.Errorf("passat body (the reserve itself never sent) = %s", rec.Body)
	}
	if rec := get(ids["auction:bmw"]); !strings.Contains(rec.Body.String(), `"highBid":null`) {
		t.Errorf("bmw without bids: %s", rec.Body)
	}
	if rec := get("00000000-0000-0000-0000-000000000000"); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "auction_not_found") {
		t.Errorf("unknown: %d %s", rec.Code, rec.Body)
	}

	// The running golf becomes a reserve auction (reserve €9,500): its €9,000 bid doesn't meet
	// it, a €9,600 bid does.
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`UPDATE listings SET type = 'reserve_auction', reserve_minor = 950000 WHERE id = $1`, ids["golf"])
	if v, err := svc.Auction(ctx, ids["auction:golf"]); err != nil || !v.HasReserve || v.ReserveMet {
		t.Errorf("golf under its reserve = %+v, %v", v, err)
	}
	exec(`INSERT INTO bids (auction_id, bidder_id, amount_minor, placed_at)
		SELECT $1, bidder_id, 960000, now() FROM bids WHERE auction_id = $1 LIMIT 1`, ids["auction:golf"])
	if v, err := svc.Auction(ctx, ids["auction:golf"]); err != nil || !v.ReserveMet || v.HighBid != 960_000 {
		t.Errorf("golf at its reserve = %+v, %v", v, err)
	}

	exec(`UPDATE auctions SET state = 'cancelled' WHERE id = $1`, ids["auction:rav4"])
	if rec := get(ids["auction:rav4"]); rec.Code != http.StatusNotFound {
		t.Errorf("cancelled auction: %d, want 404", rec.Code)
	}
	res, err := svc.Search(ctx, Filters{Sort: SortEndingSoonest, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got := keysOf(ids, res.Cards); slices.Contains(got, "rav4") {
		t.Errorf("search shows the cancelled auction: %v", got)
	}
}
