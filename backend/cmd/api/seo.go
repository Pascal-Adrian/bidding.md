package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/spa"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/search"
)

// siteMeta is the preview of every page that has nothing more specific (spa.New's defaults).
var siteMeta = spa.Meta{
	Title:       "auto.bidding.md",
	Description: "Car auctions in Moldova: bid live on cars checked by our moderators, then meet the seller.",
}

// auctionViews is the part of the search read side the SEO adapters use.
type auctionViews interface {
	Auction(ctx context.Context, auctionID string) (search.AuctionView, error)
	PublicAuctions(ctx context.Context, limit int) ([]search.PublicAuction, error)
}

// pageMeta adapts the search read side to spa.MetaFunc: an auction page (/auctions/{id}) gets
// the car's title, a one-line description and its main photo; every other page the defaults.
func pageMeta(views auctionViews, publicURL string) spa.MetaFunc {
	return func(ctx context.Context, path string) (spa.Meta, error) {
		id, ok := strings.CutPrefix(path, "/auctions/")
		if !ok || id == "" || strings.Contains(id, "/") {
			return spa.Meta{}, nil
		}
		v, err := views.Auction(ctx, id)
		if errors.Is(err, search.ErrNotFound) {
			return spa.Meta{}, spa.ErrNotFound
		}
		if err != nil {
			return spa.Meta{}, err
		}
		m := spa.Meta{Title: v.Title + " | " + siteMeta.Title, Description: auctionDescription(v), Type: "product"}
		if len(v.Photos) > 0 {
			m.Image = absoluteURL(publicURL, v.Photos[0].URL)
		}
		return m, nil
	}
}

// auctionDescription is e.g. "2.0 TDI, DSG, one owner. 2018 · 148,000 km · diesel · automatic.
// No-reserve auction on auto.bidding.md." The reserve itself is never told, only whether
// there is one (like the auction page).
func auctionDescription(v search.AuctionView) string {
	var b strings.Builder
	if h := strings.TrimSpace(v.Car.Highlights); h != "" {
		b.WriteString(strings.TrimSuffix(h, "."))
		b.WriteString(". ")
	}
	facts := []string{strconv.Itoa(v.Car.Year), groupThousands(v.Car.MileageKm) + " km"}
	for _, f := range []string{v.Car.Fuel, v.Car.Gearbox} {
		if f != "" {
			facts = append(facts, strings.ReplaceAll(f, "_", " "))
		}
	}
	b.WriteString(strings.Join(facts, " · "))
	if v.HasReserve {
		b.WriteString(". Auction on " + siteMeta.Title + ".")
	} else {
		b.WriteString(". No-reserve auction on " + siteMeta.Title + ".")
	}
	return b.String()
}

// groupThousands writes n with commas: 148000 → "148,000".
func groupThousands(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return "-" + groupThousands(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// absoluteURL makes a storage URL ("/media/…") absolute; one that already is (S3 later) stays.
func absoluteURL(publicURL, u string) string {
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	return publicURL + u
}

// staticPages are the public pages that exist without data, in sitemap.xml.
var staticPages = []string{"/", "/terms", "/privacy"}

// sitemap serves GET /sitemap.xml: the static pages and every public auction page. The list
// is built per request (a few thousand rows at most for now); a cache can come later.
func sitemap(views auctionViews, publicURL string, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auctions, err := views.PublicAuctions(r.Context(), spa.MaxSitemapURLs-len(staticPages))
		if err != nil {
			logger.ErrorContext(r.Context(), "sitemap", "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		urls := make([]spa.SitemapURL, 0, len(staticPages)+len(auctions))
		for _, p := range staticPages {
			urls = append(urls, spa.SitemapURL{Loc: publicURL + p})
		}
		for _, a := range auctions {
			urls = append(urls, spa.SitemapURL{Loc: publicURL + "/auctions/" + a.ID, LastMod: a.UpdatedAt})
		}
		var buf bytes.Buffer
		if err := spa.WriteSitemap(&buf, urls); err != nil {
			logger.ErrorContext(r.Context(), "sitemap: write", "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(buf.Bytes())
	}
}

// privatePages are the app's pages behind a login (and the auth forms): nothing for a search
// engine there.
var privatePages = []string{"/account", "/activity", "/deals/", "/notifications", "/sell", "/login", "/register", "/reset-password", "/api/"}

// robots serves GET /robots.txt, pointing crawlers at the sitemap.
func robots(publicURL string) http.HandlerFunc {
	var b strings.Builder
	b.WriteString("User-agent: *\n")
	for _, p := range privatePages {
		fmt.Fprintf(&b, "Disallow: %s\n", p)
	}
	fmt.Fprintf(&b, "\nSitemap: %s/sitemap.xml\n", publicURL)
	body := b.String()
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(body))
	}
}
