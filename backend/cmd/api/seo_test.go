package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/spa"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/search"
)

// fakeViews knows one auction (a1) and lists it for the sitemap.
type fakeViews struct{ err error }

func (f fakeViews) Auction(_ context.Context, id string) (search.AuctionView, error) {
	if f.err != nil {
		return search.AuctionView{}, f.err
	}
	if id != "a1" {
		return search.AuctionView{}, search.ErrNotFound
	}
	return search.AuctionView{
		ID: "a1", Title: "2018 Volkswagen Passat B8 Variant",
		Car:    search.CarSpecs{Year: 2018, MileageKm: 148000, Fuel: "diesel", Gearbox: "automatic", Highlights: "2.0 TDI, DSG, one owner."},
		Photos: []search.Photo{{URL: "/media/listings/l1/p1.jpg"}, {URL: "/media/listings/l1/p2.jpg"}},
	}, nil
}

func (f fakeViews) PublicAuctions(_ context.Context, limit int) ([]search.PublicAuction, error) {
	if f.err != nil {
		return nil, f.err
	}
	if limit != spa.MaxSitemapURLs-len(staticPages) {
		return nil, errors.New("unexpected limit")
	}
	return []search.PublicAuction{{ID: "a1", UpdatedAt: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}}, nil
}

func TestPageMeta(t *testing.T) {
	meta := pageMeta(fakeViews{}, "https://auto.bidding.md")
	tests := []struct {
		path    string
		want    spa.Meta
		wantErr error
	}{
		{"/auctions/a1", spa.Meta{
			Title:       "2018 Volkswagen Passat B8 Variant | auto.bidding.md",
			Description: "2.0 TDI, DSG, one owner. 2018 · 148,000 km · diesel · automatic. No-reserve auction on auto.bidding.md.",
			Image:       "https://auto.bidding.md/media/listings/l1/p1.jpg",
			Type:        "product",
		}, nil},
		{"/auctions/zz", spa.Meta{}, spa.ErrNotFound},
		{"/auctions/a1/extra", spa.Meta{}, nil},
		{"/auctions/", spa.Meta{}, nil},
		{"/", spa.Meta{}, nil},
		{"/activity", spa.Meta{}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got, err := meta(context.Background(), tt.path)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("meta = %+v\nwant   %+v", got, tt.want)
			}
		})
	}

	failing := pageMeta(fakeViews{err: errors.New("db down")}, "https://auto.bidding.md")
	if _, err := failing(context.Background(), "/auctions/a1"); err == nil || errors.Is(err, spa.ErrNotFound) {
		t.Errorf("a failing lookup = %v, want its error", err)
	}
}

func TestAuctionDescriptionWithReserve(t *testing.T) {
	v := search.AuctionView{HasReserve: true, Car: search.CarSpecs{Year: 2012, MileageKm: 1_250_000, Fuel: "petrol_lpg"}}
	want := "2012 · 1,250,000 km · petrol lpg. Auction on auto.bidding.md."
	if got := auctionDescription(v); got != want {
		t.Errorf("description = %q, want %q", got, want)
	}
}

func TestSitemapAndRobots(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := httptest.NewRecorder()
	sitemap(fakeViews{}, "https://auto.bidding.md", discard).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/xml") {
		t.Fatalf("sitemap: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, s := range []string{
		"<loc>https://auto.bidding.md/</loc>", "<loc>https://auto.bidding.md/terms</loc>",
		"<loc>https://auto.bidding.md/auctions/a1</loc>", "<lastmod>2026-12-10T12:00:00Z</lastmod>",
	} {
		if !strings.Contains(rec.Body.String(), s) {
			t.Errorf("sitemap lacks %s\n%s", s, rec.Body)
		}
	}

	rec = httptest.NewRecorder()
	sitemap(fakeViews{err: errors.New("db down")}, "https://auto.bidding.md", discard).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("sitemap with a failing database: %d, want 500", rec.Code)
	}

	rec = httptest.NewRecorder()
	robots("https://auto.bidding.md").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	for _, s := range []string{"User-agent: *\n", "Disallow: /account\n", "Sitemap: https://auto.bidding.md/sitemap.xml\n"} {
		if !strings.Contains(rec.Body.String(), s) {
			t.Errorf("robots.txt lacks %q\n%s", s, rec.Body)
		}
	}
}

// TestSPARoutes: with WEB_DIR the app answers every page URL, while /api, /ws and /media keep
// their own handlers.
func TestSPARoutes(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><head><title>x</title></head><body><div id=\"root\"></div></body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	app, err := spa.New(dir, "https://auto.bidding.md", siteMeta, pageMeta(fakeViews{}, "https://auto.bidding.md"), discard)
	if err != nil {
		t.Fatal(err)
	}
	deps := testDeps()
	deps.Web = app
	router := newRouter(discard, testConfig(nil), deps)

	tests := []struct {
		path       string
		wantStatus int
		wantApp    bool
	}{
		{"/", http.StatusOK, true},
		{"/activity", http.StatusOK, true},
		{"/auctions/a1", http.StatusOK, true},
		{"/auctions/zz", http.StatusNotFound, true},
		{"/api/nope", http.StatusNotFound, false},
		{"/api/health", http.StatusOK, false},
		{"/media/listings/x.jpg", http.StatusNotFound, false},
		{"/ws", http.StatusUpgradeRequired, false},
		{"/sitemap.xml", http.StatusOK, false},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if isApp := strings.Contains(rec.Body.String(), `<div id="root">`); isApp != tt.wantApp {
				t.Errorf("served the app = %t, want %t", isApp, tt.wantApp)
			}
		})
	}
}
