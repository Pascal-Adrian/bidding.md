package spa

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
)

// index is what Vite builds: a <title>, the bundle in <head>.
const index = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <title>auto.bidding.md</title>
    <script type="module" crossorigin src="/assets/index-abc123.js"></script>
  </head>
  <body><div id="root"></div></body>
</html>
`

func newTestHandler(t *testing.T, meta MetaFunc) *Handler {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", index)
	write("favicon.svg", "<svg/>")
	write("assets/index-abc123.js", "console.log(1)")

	h, err := New(dir, "https://auto.bidding.md",
		Meta{Title: "auto.bidding.md", Description: "Car auctions in Moldova."}, meta,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// carMeta knows one auction; another id is not found; "boom" fails.
func carMeta(_ context.Context, p string) (Meta, error) {
	switch p {
	case "/auctions/a1":
		return Meta{
			Title: `2018 VW Passat <script>alert("x")</script>`, Description: "2.0 TDI, DSG & one owner",
			Image: "https://auto.bidding.md/media/listings/l1/p1.jpg", Type: "product",
		}, nil
	case "/auctions/gone":
		return Meta{}, ErrNotFound
	case "/auctions/boom":
		return Meta{}, errors.New("database down")
	}
	return Meta{}, nil
}

func TestHandler(t *testing.T) {
	h := newTestHandler(t, carMeta)
	tests := []struct {
		name, method, path string
		wantStatus         int
		wantCache          string
		want, notWant      []string
	}{
		{
			name: "auction page gets the car's tags, escaped", path: "/auctions/a1?utm_source=x", wantStatus: 200, wantCache: "no-cache",
			want: []string{
				`<title>2018 VW Passat &lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;</title>`,
				`<meta name="description" content="2.0 TDI, DSG &amp; one owner" />`,
				`<link rel="canonical" href="https://auto.bidding.md/auctions/a1" />`,
				`<meta property="og:type" content="product" />`,
				`<meta property="og:url" content="https://auto.bidding.md/auctions/a1" />`,
				`<meta property="og:image" content="https://auto.bidding.md/media/listings/l1/p1.jpg" />`,
				`<meta name="twitter:card" content="summary_large_image" />`,
				`<script type="module" crossorigin src="/assets/index-abc123.js"></script>`,
				`<div id="root"></div>`,
			},
			notWant: []string{"<title>auto.bidding.md</title>", "<script>alert", "noindex"},
		},
		{
			name: "other page gets the defaults", path: "/", wantStatus: 200,
			want:    []string{"<title>auto.bidding.md</title>", `content="Car auctions in Moldova."`, `og:type" content="website"`, `twitter:card" content="summary"`},
			notWant: []string{"og:image", "noindex"},
		},
		{
			name: "client-side route without a file", path: "/activity", wantStatus: 200,
			want: []string{`<link rel="canonical" href="https://auto.bidding.md/activity" />`},
		},
		{name: "unknown auction is 404 and noindex", path: "/auctions/gone", wantStatus: 404, want: []string{`<meta name="robots" content="noindex" />`, `<div id="root">`}},
		{name: "failing lookup still serves the app", path: "/auctions/boom", wantStatus: 200, want: []string{"<title>auto.bidding.md</title>"}},
		{name: "a built asset is cached forever", path: "/assets/index-abc123.js", wantStatus: 200, wantCache: "public, max-age=31536000, immutable", want: []string{"console.log(1)"}},
		{name: "a public file", path: "/favicon.svg", wantStatus: 200, want: []string{"<svg/>"}},
		{name: "a missing asset is 404, not the app", path: "/assets/index-old.js", wantStatus: 404, notWant: []string{"<div id=\"root\">"}},
		{name: "path tricks stay inside the build", path: "/../../etc/passwd", wantStatus: 200, want: []string{`<div id="root">`}},
		{name: "POST is refused", method: http.MethodPost, path: "/", wantStatus: 405},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.method
			if method == "" {
				method = http.MethodGet
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, tt.path, nil))
			body := rec.Body.String()
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d\n%s", rec.Code, tt.wantStatus, body)
			}
			if tt.wantCache != "" && rec.Header().Get("Cache-Control") != tt.wantCache {
				t.Errorf("Cache-Control = %q, want %q", rec.Header().Get("Cache-Control"), tt.wantCache)
			}
			for _, s := range tt.want {
				if !strings.Contains(body, s) {
					t.Errorf("body lacks %s\n%s", s, body)
				}
			}
			for _, s := range tt.notWant {
				if strings.Contains(body, s) {
					t.Errorf("body has %s\n%s", s, body)
				}
			}
		})
	}
}

func TestNewChecksTheBuild(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	defaults := Meta{Title: "t", Description: "d"}
	if _, err := New(t.TempDir(), "https://x", defaults, carMeta, logger); err == nil {
		t.Error("New on a directory without index.html succeeded")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><body></body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir, "https://x", defaults, carMeta, logger); err == nil {
		t.Error("New on an index.html without </head> succeeded")
	}
}

func TestWriteSitemap(t *testing.T) {
	var b strings.Builder
	err := WriteSitemap(&b, []SitemapURL{
		{Loc: "https://auto.bidding.md/"},
		{Loc: "https://auto.bidding.md/auctions/a1?x=1&y=2", LastMod: time.Date(2026, 12, 10, 12, 0, 0, 0, time.FixedZone("EET", 7200))},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url>
    <loc>https://auto.bidding.md/</loc>
  </url>
  <url>
    <loc>https://auto.bidding.md/auctions/a1?x=1&amp;y=2</loc>
    <lastmod>2026-12-10T10:00:00Z</lastmod>
  </url>
</urlset>
`
	if b.String() != want {
		t.Errorf("sitemap =\n%s\nwant\n%s", b.String(), want)
	}
}
