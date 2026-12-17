package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/admin"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/checkout"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/live"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/messaging"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/notification"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/maib"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/config"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/ws"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/search"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle"
)

// testConfig is a development config with the default trusted proxy (loopback) and the
// given CORS origins.
func testConfig(corsOrigins []string) config.Config {
	return config.Config{
		Env:                config.EnvDevelopment,
		TrustedProxies:     []string{"127.0.0.1/8", "::1/128"},
		CORSAllowedOrigins: corsOrigins,
	}
}

type okPinger struct{}

func (okPinger) Ping(context.Context) error { return nil }

// noDBRepo satisfies user.Repository by embedding the (nil) interface: calling any method
// panics. Router tests only send requests that must be answered before the database.
type noDBRepo struct{ user.Repository }

// emptyCatalogRepo has no categories, so GET /api/categories answers 200 without a database.
// Other methods come from the embedded nil interface and would panic; no route calls them.
type emptyCatalogRepo struct{ catalog.Repository }

func (emptyCatalogRepo) ListCategories(context.Context) ([]catalog.CategoryRecord, error) {
	return nil, nil
}

// emptySearchRepo finds nothing: no listing matches, no auction exists.
type emptySearchRepo struct{}

func (emptySearchRepo) PublicAuctions(context.Context, int) ([]search.PublicAuction, error) {
	return nil, nil
}

func (emptySearchRepo) Search(context.Context, search.Filters) ([]search.Card, int, error) {
	return nil, 0, nil
}

func (emptySearchRepo) Auction(context.Context, string) (search.AuctionView, error) {
	return search.AuctionView{}, search.ErrNotFound
}

func (emptySearchRepo) MyBids(context.Context, string) ([]search.MyBid, error) { return nil, nil }

func (emptySearchRepo) MyCars(context.Context, string) ([]search.MyCar, error) { return nil, nil }

func testDeps() routerDeps {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := user.NewService(noDBRepo{}, nil, nil, nil, discard)
	catalogSvc := catalog.NewService(emptyCatalogRepo{}, nil, nil, discard)
	usersHandler := user.NewHandler(svc, discard, true)
	searchSvc := search.NewService(emptySearchRepo{}, nil)
	return routerDeps{
		DB:            okPinger{},
		Users:         usersHandler,
		Account:       user.NewAccountHandler(user.NewAccountService(svc, nil, nil), usersHandler),
		Catalog:       catalog.NewHandler(catalogSvc, discard),
		Vehicles:      vehicle.NewHandler(vehicle.NewService(nil, nil, catalogSvc), discard),
		Search:        search.NewHandler(searchSvc, discard),
		Sitemap:       sitemap(searchSvc, "https://auto.bidding.md", discard),
		Robots:        robots("https://auto.bidding.md"),
		Bidding:       bidding.NewHandler(bidding.NewService(nil, bidding.NewPostgresRepository(nil), nil, nil, nil, nil, discard), nil, discard),
		Notifications: notification.NewHandler(nil, discard),
		Media:         http.NotFoundHandler(),
		WS:            testHub(),
		Rates:         money.RatesHandler(money.NewCachedRates(fixedRates{}, time.Hour), discard),
		// No repository: the route tests never reach one (auth or webhook verification answers first).
		Checkout: checkout.NewHandler(checkout.NewCheckoutFacade(nil, nil, nil, payment.NewProviders(), nil, discard), discard),
		// No repository either: RequireAuth / RequireRole answer first.
		Auctions:  auction.NewHandler(auction.NewService(nil, auction.NoBids{}, nil, discard), discard),
		Messaging: messaging.NewHandler(messaging.NewService(nil, nil, nil, nil, discard), discard),
		Admin:     admin.NewHandler(admin.NewService(nil, nil, nil, nil, discard), discard),
	}
}

// fixedRates stands in for BNM in route tests.
type fixedRates struct{}

func (fixedRates) Latest(context.Context) (money.ExchangeRates, error) {
	return money.ExchangeRates{Date: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), MDLPer: map[money.Currency]money.Rate{
		money.EUR: {Num: 201169, Den: 10000}, money.USD: {Num: 185060, Den: 10000}}}, nil
}

func testHub() *ws.Hub {
	hub, err := ws.NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)), ws.Options{AllowTopic: live.AllowTopic})
	if err != nil {
		panic(err) // only fails without AllowTopic
	}
	return hub
}

// TestRoutes checks that routes are wired to the router; handler behaviour
// (DB up/down/timeout) is tested in internal/platform/httpx/health_test.go.
func TestRoutes(t *testing.T) {
	router := newRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testConfig(nil), testDeps())

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{name: "GET /api/health", method: http.MethodGet, path: "/api/health", wantStatus: http.StatusOK},
		{name: "POST /api/health not allowed", method: http.MethodPost, path: "/api/health", wantStatus: http.StatusMethodNotAllowed},
		{name: "GET /api/categories", method: http.MethodGet, path: "/api/categories", wantStatus: http.StatusOK},
		{name: "POST /api/categories not allowed", method: http.MethodPost, path: "/api/categories", wantStatus: http.StatusMethodNotAllowed},
		// status=live needs no database until auctions exist; an invalid filter never reaches it.
		{name: "GET /api/search is public", method: http.MethodGet, path: "/api/search?status=live", wantStatus: http.StatusOK},
		{name: "GET /api/rates is public", method: http.MethodGet, path: "/api/rates", wantStatus: http.StatusOK},
		{name: "POST /api/rates not allowed", method: http.MethodPost, path: "/api/rates", wantStatus: http.StatusMethodNotAllowed},
		{name: "GET /api/search bad filter", method: http.MethodGet, path: "/api/search?sort=cheapest", wantStatus: http.StatusUnprocessableEntity},
		// Listing and admin routes need a session (RequireAuth answers before any handler).
		{name: "POST /api/listings without session", method: http.MethodPost, path: "/api/listings", wantStatus: http.StatusUnauthorized},
		{name: "GET /api/listings/mine without session", method: http.MethodGet, path: "/api/listings/mine", wantStatus: http.StatusUnauthorized},
		{name: "GET /api/listings/{id} without session", method: http.MethodGet, path: "/api/listings/abc", wantStatus: http.StatusUnauthorized},
		{name: "PUT /api/listings/{id} without session", method: http.MethodPut, path: "/api/listings/abc", wantStatus: http.StatusUnauthorized},
		{name: "DELETE /api/listings/{id} without session", method: http.MethodDelete, path: "/api/listings/abc", wantStatus: http.StatusUnauthorized},
		{name: "POST submit without session", method: http.MethodPost, path: "/api/listings/abc/submit", wantStatus: http.StatusUnauthorized},
		{name: "POST photos without session", method: http.MethodPost, path: "/api/listings/abc/photos", wantStatus: http.StatusUnauthorized},
		{name: "PUT photo order without session", method: http.MethodPut, path: "/api/listings/abc/photos/order", wantStatus: http.StatusUnauthorized},
		{name: "DELETE photo without session", method: http.MethodDelete, path: "/api/listings/abc/photos/def", wantStatus: http.StatusUnauthorized},
		{name: "GET /api/admin/listings without session", method: http.MethodGet, path: "/api/admin/listings", wantStatus: http.StatusUnauthorized},
		{name: "POST approve without session", method: http.MethodPost, path: "/api/admin/listings/abc/approve", wantStatus: http.StatusUnauthorized},
		{name: "POST reject without session", method: http.MethodPost, path: "/api/admin/listings/abc/reject", wantStatus: http.StatusUnauthorized},
		{name: "old admin auction routes are gone", method: http.MethodPost, path: "/api/admin/auctions/abc/back-out", wantStatus: http.StatusNotFound},
		{name: "GET threads without session", method: http.MethodGet, path: "/api/threads", wantStatus: http.StatusUnauthorized},
		{name: "GET thread without session", method: http.MethodGet, path: "/api/threads/abc", wantStatus: http.StatusUnauthorized},
		{name: "POST message without session", method: http.MethodPost, path: "/api/threads/abc/messages", wantStatus: http.StatusUnauthorized},
		{name: "POST report without session", method: http.MethodPost, path: "/api/threads/abc/messages/def/report", wantStatus: http.StatusUnauthorized},
		{name: "GET admin threads without session", method: http.MethodGet, path: "/api/admin/threads", wantStatus: http.StatusUnauthorized},
		{name: "POST admin action without session", method: http.MethodPost, path: "/api/admin/threads/abc/actions", wantStatus: http.StatusUnauthorized},
		{name: "GET review queue without session", method: http.MethodGet, path: "/api/admin/review-queue", wantStatus: http.StatusUnauthorized},
		{name: "GET admin deals without session", method: http.MethodGet, path: "/api/admin/deals", wantStatus: http.StatusUnauthorized},
		{name: "GET deal reports without session", method: http.MethodGet, path: "/api/admin/deals/abc/reports", wantStatus: http.StatusUnauthorized},
		{name: "GET admin users without session", method: http.MethodGet, path: "/api/admin/users", wantStatus: http.StatusUnauthorized},
		{name: "POST suspend without session", method: http.MethodPost, path: "/api/admin/users/abc/suspend", wantStatus: http.StatusUnauthorized},
		{name: "POST reactivate without session", method: http.MethodPost, path: "/api/admin/users/abc/reactivate", wantStatus: http.StatusUnauthorized},
		{name: "GET event log without session", method: http.MethodGet, path: "/api/admin/events", wantStatus: http.StatusUnauthorized},
		{name: "GET deal without session", method: http.MethodGet, path: "/api/auctions/abc/deal", wantStatus: http.StatusUnauthorized},
		{name: "POST deal offer without session", method: http.MethodPost, path: "/api/auctions/abc/deal/offer", wantStatus: http.StatusUnauthorized},
		{name: "POST deal accept without session", method: http.MethodPost, path: "/api/auctions/abc/deal/accept", wantStatus: http.StatusUnauthorized},
		{name: "POST deal decline without session", method: http.MethodPost, path: "/api/auctions/abc/deal/decline", wantStatus: http.StatusUnauthorized},
		{name: "POST order back-out without session", method: http.MethodPost, path: "/api/orders/abc/back-out", wantStatus: http.StatusUnauthorized},
		{name: "GET bids is public", method: http.MethodGet, path: "/api/auctions/abc/bids", wantStatus: http.StatusNotFound}, // reaches the handler: no such auction
		{name: "GET /api/auctions/{id} is public", method: http.MethodGet, path: "/api/auctions/abc", wantStatus: http.StatusNotFound},
		{name: "POST bid without session", method: http.MethodPost, path: "/api/auctions/abc/bids", wantStatus: http.StatusUnauthorized},
		{name: "POST buy-now without session", method: http.MethodPost, path: "/api/auctions/abc/buy-now", wantStatus: http.StatusUnauthorized},
		{name: "DELETE bid without session", method: http.MethodDelete, path: "/api/auctions/abc/bids/def", wantStatus: http.StatusUnauthorized},
		{name: "GET notifications without session", method: http.MethodGet, path: "/api/notifications", wantStatus: http.StatusUnauthorized},
		{name: "POST read-all without session", method: http.MethodPost, path: "/api/notifications/read-all", wantStatus: http.StatusUnauthorized},
		{name: "POST mark read without session", method: http.MethodPost, path: "/api/notifications/abc/read", wantStatus: http.StatusUnauthorized},
		{name: "GET order without session", method: http.MethodGet, path: "/api/auctions/abc/order", wantStatus: http.StatusUnauthorized},
		{name: "POST fee without session", method: http.MethodPost, path: "/api/orders/abc/fee", wantStatus: http.StatusUnauthorized},
		{name: "PUT step without session", method: http.MethodPut, path: "/api/orders/abc/steps/1", wantStatus: http.StatusUnauthorized},
		{name: "POST confirm without session", method: http.MethodPost, path: "/api/orders/abc/confirm", wantStatus: http.StatusUnauthorized},
		{name: "payment webhook is public (verification answers)", method: http.MethodPost, path: "/api/payments/visa/webhook", wantStatus: http.StatusBadRequest},
		{name: "dev payments not registered without a handler", method: http.MethodPost, path: "/api/dev/payments/maib/x/complete", wantStatus: http.StatusNotFound},
		{name: "dev SMS hook not registered without a handler", method: http.MethodGet, path: "/api/dev/sms/latest?phone=%2B37369123456", wantStatus: http.StatusNotFound},
		{name: "dev admin hook not registered without a handler", method: http.MethodPost, path: "/api/dev/users/admin", wantStatus: http.StatusNotFound},
		{name: "dev fast-forward not registered without a handler", method: http.MethodPost, path: "/api/dev/auctions/x/fast-forward", wantStatus: http.StatusNotFound},
		{name: "GET /sitemap.xml", method: http.MethodGet, path: "/sitemap.xml", wantStatus: http.StatusOK},
		{name: "GET /robots.txt", method: http.MethodGet, path: "/robots.txt", wantStatus: http.StatusOK},
		{name: "no SPA without WEB_DIR", method: http.MethodGet, path: "/auctions/abc", wantStatus: http.StatusNotFound},
		{name: "GET /ws without upgrade", method: http.MethodGet, path: "/ws", wantStatus: http.StatusUpgradeRequired},
		{name: "ws only outside /api", method: http.MethodGet, path: "/api/ws", wantStatus: http.StatusNotFound},
		{name: "media is served outside /api", method: http.MethodGet, path: "/media/listings/x.jpg", wantStatus: http.StatusNotFound},
		{name: "unknown path", method: http.MethodGet, path: "/nope", wantStatus: http.StatusNotFound},
		{name: "health only under /api", method: http.MethodGet, path: "/health", wantStatus: http.StatusNotFound},
		{name: "GET /api/auth/me without session", method: http.MethodGet, path: "/api/auth/me", wantStatus: http.StatusUnauthorized},
		{name: "GET /api/auth/login not allowed", method: http.MethodGet, path: "/api/auth/login", wantStatus: http.StatusMethodNotAllowed},
		{name: "POST /api/auth/verify-email/send without session", method: http.MethodPost, path: "/api/auth/verify-email/send", wantStatus: http.StatusUnauthorized},
		{name: "POST /api/auth/verify-email without session", method: http.MethodPost, path: "/api/auth/verify-email", wantStatus: http.StatusUnauthorized},
		{name: "POST /api/auth/verify-phone/send without session", method: http.MethodPost, path: "/api/auth/verify-phone/send", wantStatus: http.StatusUnauthorized},
		{name: "POST /api/auth/verify-phone without session", method: http.MethodPost, path: "/api/auth/verify-phone", wantStatus: http.StatusUnauthorized},
		{name: "POST /api/auth/password-reset/send needs a body", method: http.MethodPost, path: "/api/auth/password-reset/send", wantStatus: http.StatusBadRequest},
		{name: "POST /api/auth/password-reset needs a body", method: http.MethodPost, path: "/api/auth/password-reset", wantStatus: http.StatusBadRequest},
		{name: "GET /api/me without session", method: http.MethodGet, path: "/api/me", wantStatus: http.StatusUnauthorized},
		{name: "DELETE /api/me without session", method: http.MethodDelete, path: "/api/me", wantStatus: http.StatusUnauthorized},
		{name: "PATCH /api/me/profile without session", method: http.MethodPatch, path: "/api/me/profile", wantStatus: http.StatusUnauthorized},
		{name: "PUT /api/me/avatar without session", method: http.MethodPut, path: "/api/me/avatar", wantStatus: http.StatusUnauthorized},
		{name: "DELETE /api/me/avatar without session", method: http.MethodDelete, path: "/api/me/avatar", wantStatus: http.StatusUnauthorized},
		{name: "PUT /api/me/notifications without session", method: http.MethodPut, path: "/api/me/notifications", wantStatus: http.StatusUnauthorized},
		{name: "POST /api/me/password without session", method: http.MethodPost, path: "/api/me/password", wantStatus: http.StatusUnauthorized},
		{name: "GET /api/me/sessions without session", method: http.MethodGet, path: "/api/me/sessions", wantStatus: http.StatusUnauthorized},
		{name: "DELETE /api/me/sessions/abc without session", method: http.MethodDelete, path: "/api/me/sessions/abc", wantStatus: http.StatusUnauthorized},
		{name: "POST /api/me/sessions/sign-out-others without session", method: http.MethodPost, path: "/api/me/sessions/sign-out-others", wantStatus: http.StatusUnauthorized},
		{name: "GET /api/me/bids without session", method: http.MethodGet, path: "/api/me/bids", wantStatus: http.StatusUnauthorized},
		{name: "GET /api/me/cars without session", method: http.MethodGet, path: "/api/me/cars", wantStatus: http.StatusUnauthorized},
		{name: "GET /api/me/watchlist without session", method: http.MethodGet, path: "/api/me/watchlist", wantStatus: http.StatusUnauthorized},
		{name: "PUT /api/me/watchlist/abc without session", method: http.MethodPut, path: "/api/me/watchlist/abc", wantStatus: http.StatusUnauthorized},
		{name: "DELETE /api/me/watchlist/abc without session", method: http.MethodDelete, path: "/api/me/watchlist/abc", wantStatus: http.StatusUnauthorized},
		{name: "POST /api/listings/abc/relist without session", method: http.MethodPost, path: "/api/listings/abc/relist", wantStatus: http.StatusUnauthorized},
		{name: "POST /api/auth/logout without session", method: http.MethodPost, path: "/api/auth/logout", wantStatus: http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

// TestClientIP checks which client IP the router records, and that a client
// can't choose it by sending forwarding headers.
func TestClientIP(t *testing.T) {
	const (
		direct = "192.0.2.1:1234" // a client connecting straight to the backend
		proxy  = "127.0.0.1:5678" // a trusted proxy (inside testConfig's TRUSTED_PROXIES)
	)
	tests := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		want       string
	}{
		{
			name:       "direct: TCP peer used, headers ignored",
			remoteAddr: direct,
			headers:    map[string]string{"X-Forwarded-For": "203.0.113.7", "True-Client-IP": "1.2.3.4"},
			want:       "192.0.2.1",
		},
		{
			name:       "via trusted proxy: entry added by the proxy used",
			remoteAddr: proxy,
			headers:    map[string]string{"X-Forwarded-For": "203.0.113.7"},
			want:       "203.0.113.7",
		},
		{
			name:       "via trusted proxy: spoofed left XFF entry ignored",
			remoteAddr: proxy,
			headers:    map[string]string{"X-Forwarded-For": "1.2.3.4, 203.0.113.7"},
			want:       "203.0.113.7",
		},
		{
			name:       "via trusted proxy: True-Client-IP and X-Real-IP ignored",
			remoteAddr: proxy,
			headers: map[string]string{
				"X-Forwarded-For": "203.0.113.7",
				"True-Client-IP":  "1.2.3.4",
				"X-Real-IP":       "5.6.7.8",
			},
			want: "203.0.113.7",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got, gotRemote string
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			router := newRouter(logger, testConfig(nil), testDeps()).(chi.Router)
			router.Get("/ip", func(w http.ResponseWriter, r *http.Request) {
				got = middleware.GetClientIP(r.Context())
				gotRemote = r.RemoteAddr
			})

			req := httptest.NewRequest(http.MethodGet, "/ip", nil)
			req.RemoteAddr = tt.remoteAddr
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			router.ServeHTTP(httptest.NewRecorder(), req)

			if got != tt.want {
				t.Errorf("client IP = %q, want %q", got, tt.want)
			}
			if gotRemote != tt.remoteAddr {
				t.Errorf("RemoteAddr changed to %q", gotRemote)
			}
		})
	}
}

// serveLogged sends req through a router whose log lines go to a buffer, and returns the
// response and the decoded log lines. setup can add test routes.
func serveLogged(t *testing.T, corsOrigins []string, setup func(chi.Router), req *http.Request) (*httptest.ResponseRecorder, []map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	router := newRouter(logger, testConfig(corsOrigins), testDeps()).(chi.Router)
	if setup != nil {
		setup(router)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var lines []map[string]any
	for line := range bytes.Lines(buf.Bytes()) {
		var l map[string]any
		if err := json.Unmarshal(line, &l); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		lines = append(lines, l)
	}
	return rec, lines
}

// TestMiddlewareStack checks the assembled chain, not each library middleware: a panicking
// handler answers 500 (httplog recovers it), the response carries the request ID and the
// security headers (set by decorators further out than the panic), and the panic is logged
// once, as an error, with the same request ID.
func TestMiddlewareStack(t *testing.T) {
	setup := func(r chi.Router) {
		r.Get("/panic", func(http.ResponseWriter, *http.Request) { panic("boom") })
	}
	rec, lines := serveLogged(t, nil, setup, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	id := rec.Header().Get(middleware.RequestIDHeader)
	if id == "" {
		t.Error("response has no X-Request-Id")
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}

	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want 1: %v", len(lines), lines)
	}
	if lines[0]["level"] != "ERROR" {
		t.Errorf("log level = %v, want ERROR", lines[0]["level"])
	}
	if lines[0]["http.request.id"] != id {
		t.Errorf("logged request ID = %v, want %q", lines[0]["http.request.id"], id)
	}
}

// TestRequestIDFromProxy checks that an X-Request-Id sent by the proxy is kept and echoed,
// so Caddy's logs and ours share one ID.
func TestRequestIDFromProxy(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set(middleware.RequestIDHeader, "caddy-7f3a")
	rec, _ := serveLogged(t, nil, nil, req)

	if got := rec.Header().Get(middleware.RequestIDHeader); got != "caddy-7f3a" {
		t.Errorf("X-Request-Id = %q, want caddy-7f3a", got)
	}
}

// TestCORSMiddleware checks the CORS decorator: only configured origins get CORS headers,
// preflights are answered before routing, and an empty list never means "allow all".
func TestCORSMiddleware(t *testing.T) {
	const allowed = "https://preview.bidding.md"
	tests := []struct {
		name        string
		origins     []string
		method      string
		origin      string
		preflight   bool
		wantStatus  int
		wantAllowed bool // Access-Control-Allow-Origin == origin, with credentials
	}{
		{name: "simple request, allowed origin", origins: []string{allowed}, method: http.MethodGet, origin: allowed, wantStatus: http.StatusOK, wantAllowed: true},
		{name: "preflight, allowed origin", origins: []string{allowed}, method: http.MethodOptions, origin: allowed, preflight: true, wantStatus: http.StatusOK, wantAllowed: true},
		{name: "simple request, other origin", origins: []string{allowed}, method: http.MethodGet, origin: "https://evil.example", wantStatus: http.StatusOK},
		{name: "preflight, other origin", origins: []string{allowed}, method: http.MethodOptions, origin: "https://evil.example", preflight: true, wantStatus: http.StatusOK},
		{name: "no origins configured: off, not *", origins: nil, method: http.MethodGet, origin: "https://evil.example", wantStatus: http.StatusOK},
		{name: "same-origin request (no Origin header)", origins: []string{allowed}, method: http.MethodGet, wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/api/health", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.preflight {
				req.Header.Set("Access-Control-Request-Method", http.MethodPost)
				req.Header.Set("Access-Control-Request-Headers", "Content-Type")
			}
			rec, _ := serveLogged(t, tt.origins, nil, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			gotOrigin := rec.Header().Get("Access-Control-Allow-Origin")
			gotCreds := rec.Header().Get("Access-Control-Allow-Credentials")
			if tt.wantAllowed {
				if gotOrigin != tt.origin || gotCreds != "true" {
					t.Errorf("Allow-Origin = %q, Allow-Credentials = %q; want %q, true", gotOrigin, gotCreds, tt.origin)
				}
				if tt.preflight && rec.Header().Get("Access-Control-Allow-Methods") == "" {
					t.Error("preflight answer has no Access-Control-Allow-Methods")
				}
			} else if gotOrigin != "" {
				t.Errorf("Allow-Origin = %q, want none", gotOrigin)
			}
		})
	}
}

// TestAuthRateLimit checks that register and login answer 429 once a client IP has used its
// budget, and that another IP is unaffected. The bodies are invalid ({} → 422), so no request
// reaches the database or argon2; the limiter counts them anyway because it runs first.
func TestAuthRateLimit(t *testing.T) {
	tests := []struct {
		path  string
		limit int
	}{
		{path: "/api/auth/register", limit: registerLimit},
		{path: "/api/auth/login", limit: loginLimit},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			router := newRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testConfig(nil), testDeps())
			post := func(remoteAddr string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader("{}"))
				req.Header.Set("Content-Type", "application/json")
				req.RemoteAddr = remoteAddr
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}

			for i := range tt.limit {
				if rec := post("203.0.113.7:1000"); rec.Code != http.StatusUnprocessableEntity {
					t.Fatalf("request %d: status = %d, want 422 (under the limit)", i+1, rec.Code)
				}
			}
			rec := post("203.0.113.7:1001")
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("request %d: status = %d, want 429", tt.limit+1, rec.Code)
			}
			if rec.Header().Get("Retry-After") == "" {
				t.Error("429 without Retry-After")
			}
			var body struct {
				Error struct{ Code string } `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != "rate_limited" {
				t.Errorf("429 body = %s, want error code rate_limited", rec.Body)
			}

			if rec := post("198.51.100.9:1000"); rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("other IP: status = %d, want 422 (own budget)", rec.Code)
			}
		})
	}
}

// TestVerifyRateLimitByIP checks that the per-IP limit on the verification routes runs before
// RequireAuth: requests without a session are 401 until the IP's budget is used, then 429.
// The per-user limit is tested in internal/platform/auth (TestLimitByUser).
func TestVerifyRateLimitByIP(t *testing.T) {
	tests := []struct {
		path  string
		limit int
	}{
		{path: "/api/auth/verify-email/send", limit: sendCodeIPLimit},
		{path: "/api/auth/verify-email", limit: checkCodeIPLimit},
		{path: "/api/auth/verify-phone/send", limit: sendCodeIPLimit},
		{path: "/api/auth/verify-phone", limit: checkCodeIPLimit},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			router := newRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testConfig(nil), testDeps())
			post := func() int {
				req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(`{"code":"123456"}`))
				req.Header.Set("Content-Type", "application/json")
				req.RemoteAddr = "203.0.113.7:1000"
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec.Code
			}
			for i := range tt.limit {
				if got := post(); got != http.StatusUnauthorized {
					t.Fatalf("request %d: status = %d, want 401 (under the limit)", i+1, got)
				}
			}
			if got := post(); got != http.StatusTooManyRequests {
				t.Errorf("request %d: status = %d, want 429", tt.limit+1, got)
			}
		})
	}
}

// TestPasswordResetRateLimit checks both limits on the password reset routes: per client IP
// (each request uses another email, so only the IP budget runs out) and per email (the same
// email from different IPs). The emails are invalid (→ 422), so nothing reaches the database;
// the limiters count the requests anyway because they run first.
func TestPasswordResetRateLimit(t *testing.T) {
	tests := []struct {
		path       string
		ipLimit    int
		emailLimit int
	}{
		{path: "/api/auth/password-reset/send", ipLimit: sendCodeIPLimit, emailLimit: resetSendEmailLimit},
		{path: "/api/auth/password-reset", ipLimit: checkCodeIPLimit, emailLimit: resetCheckEmailLimit},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			router := newRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testConfig(nil), testDeps())
			post := func(remoteAddr, email string) int {
				req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(`{"email":"`+email+`"}`))
				req.Header.Set("Content-Type", "application/json")
				req.RemoteAddr = remoteAddr
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec.Code
			}

			t.Run("per IP", func(t *testing.T) {
				for i := range tt.ipLimit {
					if got := post("203.0.113.7:1000", fmt.Sprintf("user%d@", i)); got != http.StatusUnprocessableEntity {
						t.Fatalf("request %d: status = %d, want 422 (under the limit)", i+1, got)
					}
				}
				if got := post("203.0.113.7:1000", "fresh@"); got != http.StatusTooManyRequests {
					t.Errorf("request %d from the same IP: status = %d, want 429", tt.ipLimit+1, got)
				}
			})
			t.Run("per email", func(t *testing.T) {
				for i := range tt.emailLimit {
					if got := post(fmt.Sprintf("198.51.100.%d:1000", i+1), "Victim@"); got != http.StatusUnprocessableEntity {
						t.Fatalf("request %d: status = %d, want 422 (under the limit)", i+1, got)
					}
				}
				// Same email in another case: the key is the normalized email.
				if got := post("198.51.100.200:1000", " victim@ "); got != http.StatusTooManyRequests {
					t.Errorf("request %d for the same email: status = %d, want 429", tt.emailLimit+1, got)
				}
				if got := post("198.51.100.201:1000", "other@"); got != http.StatusUnprocessableEntity {
					t.Errorf("other email: status = %d, want 422 (own budget)", got)
				}
			})
		})
	}
}

// TestAuthRequiresJSON checks the content-type guard on /api/auth (CSRF defence in depth).
func TestAuthRequiresJSON(t *testing.T) {
	router := newRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testConfig(nil), testDeps())
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader("email=a&password=b"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("status = %d, want 415", rec.Code)
	}
}

// sessionRepo answers every session lookup with a user whose ID comes from the token, so each
// cookie value is its own user. Everything else panics (embedded nil interface).
type sessionRepo struct{ user.Repository }

// TouchSession: Authenticate records when a session was last used; nothing to record here.
func (sessionRepo) TouchSession(context.Context, []byte, time.Time, time.Time) error { return nil }

func (sessionRepo) UserBySession(_ context.Context, tokenHash []byte, _ time.Time) (user.User, error) {
	return user.User{ID: fmt.Sprintf("user-%x", tokenHash[:4]), Role: user.RoleUser}, nil
}

// TestBidRateLimit checks that placing and retracting a bid are limited per user ID, after
// RequireAuth, each with its own budget. The requests are refused by the handler before it
// reaches the bidding service (no amount: 422; a bid ID that isn't a UUID: 404), so the 429
// comes from the limiter in front of it. Another user keeps their own budget.
func TestBidRateLimit(t *testing.T) {
	tests := []struct {
		method, path string
		limit        int
		underLimit   int // the handler's answer while under the limit
	}{
		{http.MethodPost, "/api/auctions/abc/bids", bidUserLimit, http.StatusUnprocessableEntity},
		{http.MethodDelete, "/api/auctions/abc/bids/not-a-uuid", retractUserLimit, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			discard := slog.New(slog.NewTextHandler(io.Discard, nil))
			deps := testDeps()
			deps.Users = user.NewHandler(user.NewService(sessionRepo{}, nil, nil, nil, discard), discard, true)
			router := newRouter(discard, testConfig(nil), deps)
			send := func(token string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(tt.method, tt.path, strings.NewReader("{}"))
				req.Header.Set("Content-Type", "application/json")
				req.AddCookie(&http.Cookie{Name: user.SessionCookie, Value: token})
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}

			for i := range tt.limit {
				if rec := send("ana"); rec.Code != tt.underLimit {
					t.Fatalf("request %d: status = %d, want %d (under the limit)", i+1, rec.Code, tt.underLimit)
				}
			}
			rec := send("ana")
			if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
				t.Fatalf("request %d: status = %d (Retry-After %q), want 429 with Retry-After", tt.limit+1, rec.Code, rec.Header().Get("Retry-After"))
			}
			if rec := send("bob"); rec.Code != tt.underLimit {
				t.Errorf("another user: status = %d, want %d (own budget)", rec.Code, tt.underLimit)
			}
		})
	}
}

// TestWebSocketRoute upgrades GET /ws through the whole middleware stack (httplog, security
// headers… wrap the ResponseWriter, and the upgrade must still reach the connection) and
// receives a broadcast on an auction topic.
func TestWebSocketRoute(t *testing.T) {
	deps := testDeps()
	hub := testHub()
	deps.WS = hub
	srv := httptest.NewServer(newRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testConfig(nil), deps))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hub.Shutdown(ctx)
		srv.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatalf("Dial /ws: %v", err)
	}
	defer conn.CloseNow()

	topic := live.AuctionTopic("0193a3c4-5b6d-7e8f-9a0b-1c2d3e4f5a6b")
	type message struct {
		Type  string `json:"type"`
		Topic string `json:"topic"`
	}
	if err := wsjson.Write(ctx, conn, message{Type: "subscribe", Topic: topic}); err != nil {
		t.Fatal(err)
	}
	var got message
	if err := wsjson.Read(ctx, conn, &got); err != nil || got.Type != "subscribed" {
		t.Fatalf("subscribe reply = %+v, %v", got, err)
	}
	if err := hub.Broadcast(topic, message{Type: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := wsjson.Read(ctx, conn, &got); err != nil || got.Type != "hello" {
		t.Errorf("broadcast = %+v, %v", got, err)
	}
}

// TestDevPayments: the development payment simulator's own checks (it is only registered
// outside production). A real completion goes through CheckoutFacade.HandleWebhook, tested in
// the checkout package.
func TestDevPayments(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := maib.NewClient([]byte("secret"))
	deps := testDeps()
	deps.DevPayments = devPayments(map[payment.Provider]paymentCompleter{payment.MAIB: client.Complete}, nil, discard)
	router := newRouter(discard, testConfig(nil), deps)

	tests := []struct {
		name, path, body string
		want             int
	}{
		{"unknown provider", "/api/dev/payments/visa/maib-1/complete", `{"paid": true}`, http.StatusNotFound},
		{"paid missing", "/api/dev/payments/maib/maib-1/complete", `{}`, http.StatusBadRequest},
		{"unknown charge", "/api/dev/payments/maib/maib-404/complete", `{"paid": true}`, http.StatusConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d (%s)", rec.Code, tt.want, rec.Body)
			}
		})
	}
}
