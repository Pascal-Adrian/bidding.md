package search

import (
	"context"
	"encoding/json"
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

	"github.com/jackc/pgx/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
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
// listing IDs by key.
func fixture(t *testing.T) (*Service, map[string]string) {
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
	// Only the seeded listings count: hide whatever the dev database holds (rolled back).
	exec(`DELETE FROM listings`)

	var sellerID string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('seller@example.md', 'x') RETURNING id::text`).Scan(&sellerID); err != nil {
		t.Fatal(err)
	}
	var sedanID int32
	if err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE slug = 'sedan'`).Scan(&sedanID); err != nil {
		t.Fatal(err)
	}

	repo := catalog.NewPostgresRepository(tx)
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

	disk, err := storage.NewLocalDisk(t.TempDir(), "/media")
	if err != nil {
		t.Fatal(err)
	}
	return NewService(NewPostgresRepository(tx), disk), ids
}

func keysOf(ids map[string]string, cards []Card) []string {
	byID := map[string]string{}
	for k, id := range ids {
		byID[id] = k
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
		{"", []string{"golf", "bmw", "passat", "rav4"}}, // ending soonest: approved first; never the draft
		{"sort=newest", []string{"rav4", "passat", "bmw", "golf"}},
		{"sort=price_asc", []string{"golf", "passat", "bmw", "rav4"}}, // €8,000 · 195,000 lei = €10,000 · €15,000 · $30,000 = €27,600
		{"sort=price_desc", []string{"rav4", "bmw", "passat", "golf"}},
		{"sort=year_desc", []string{"rav4", "golf", "bmw", "passat"}},
		{"sort=mileage_asc", []string{"rav4", "golf", "bmw", "passat"}},
		{"make=bmw", []string{"bmw"}},
		{"make=volkswagen&model=passat", []string{"passat"}},
		{"model=golf", []string{"golf"}},
		{"model=Golf_", nil}, // _ is literal, not LIKE's any-character
		{"yearMin=2017&yearMax=2020", []string{"golf", "bmw"}},
		{"priceMax=1000000", []string{"golf", "passat"}}, // the MDL listing at exactly €10,000
		{"priceMin=1000001", []string{"bmw", "rav4"}},
		{"mileageMax=100000", []string{"golf", "rav4"}},
		{"fuel=diesel", []string{"bmw", "passat"}},
		{"fuel=hybrid,diesel", []string{"bmw", "passat", "rav4"}},
		{"gearbox=manual", []string{"golf", "passat"}},
		{"drivetrain=awd", []string{"rav4"}},
		{"region=chisinau", []string{"bmw", "rav4"}},
		{"region=chisinau&sector=centru", []string{"rav4"}},
		{"region=balti,orhei", []string{"golf", "passat"}},
		{"noReserve=true", []string{"golf", "bmw", "rav4"}}, // buy-it-now never has a reserve
		{"fuel=electric", nil},
		{"status=upcoming", []string{"golf", "bmw", "passat", "rav4"}}, // until auctions: every approved listing
		{"status=live", nil},
		{"status=results", nil},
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

func TestSearchPaging(t *testing.T) {
	svc, ids := fixture(t)
	for _, tt := range []struct {
		page int
		want []string
	}{{1, []string{"golf", "bmw"}}, {2, []string{"passat", "rav4"}}, {3, nil}} {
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

	bmw := cards[ids["bmw"]]
	if bmw.Title != "BMW 320d" || bmw.Highlights != "bmw highlights" || bmw.Region != "chisinau" || bmw.Sector != "botanica" ||
		bmw.PhotoURL != "/media/listings/"+ids["bmw"]+"/main" || !bmw.NoReserve || bmw.Status != StatusUpcoming ||
		bmw.Price != 1_500_000 || bmw.Currency != "EUR" || bmw.PriceEUR != 1_500_000 || bmw.PriceIsBid ||
		bmw.StartsAt != nil || bmw.EndsAt != nil {
		t.Errorf("bmw card = %+v", bmw)
	}
	passat := cards[ids["passat"]]
	if passat.Price != 19_500_000 || passat.Currency != "MDL" || passat.PriceEUR != 1_000_000 || passat.NoReserve || passat.PhotoURL != "" {
		t.Errorf("passat card (reserve, MDL, no photo) = %+v", passat)
	}
	rav4 := cards[ids["rav4"]]
	if rav4.Price != 3_000_000 || rav4.Currency != "USD" || rav4.PriceEUR != 2_760_000 || !rav4.NoReserve || rav4.Type != "buy_it_now" {
		t.Errorf("rav4 card (buy-it-now: start price, no reserve, USD) = %+v", rav4)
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
	if item["id"] != ids["bmw"] || item["photoUrl"] != "/media/listings/"+ids["bmw"]+"/main" || item["noReserve"] != true ||
		item["status"] != "upcoming" || item["priceEur"] != float64(1_500_000) {
		t.Errorf("item = %v", item)
	}
	for _, field := range []string{"startsAt", "endsAt"} {
		if v, ok := item[field]; !ok || v != nil {
			t.Errorf("%s = %v (present %v), want null", field, v, ok)
		}
	}

	if rec := get("status=live"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("status=live: %d %s, want an empty list", rec.Code, rec.Body)
	}
	if rec := get("make=dacia"); !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("draft listing found: %s", rec.Body)
	}
	if rec := get("priceMin=9&priceMax=1"); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"priceMax"`) {
		t.Errorf("bad filters: %d %s, want 422 naming priceMax", rec.Code, rec.Body)
	}
}
