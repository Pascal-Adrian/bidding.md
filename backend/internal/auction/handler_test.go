package auction

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// memRepo is an in-memory Repository for the handler tests: one auction, changed under a mutex
// like the row lock.
type memRepo struct {
	mu       sync.Mutex
	a        *Auction
	backouts []string
}

func (r *memRepo) get(id string) (*Auction, error) {
	if r.a == nil || r.a.details.ID != id {
		return nil, ErrNotFound
	}
	copied := *r.a
	return &copied, nil
}

func (r *memRepo) Create(context.Context, string, time.Time, time.Time) (bool, error) {
	return false, nil
}
func (r *memRepo) ByListing(context.Context, string) (*Auction, error) { return nil, ErrNotFound }
func (r *memRepo) Due(context.Context, time.Time) ([]Due, error)       { return nil, nil }

func (r *memRepo) ByID(_ context.Context, id string) (*Auction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.get(id)
}

func (r *memRepo) Change(ctx context.Context, id string, change ChangeFunc) (*Auction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.get(id)
	if err != nil {
		return nil, err
	}
	if err := change(ctx, nil, a); err != nil {
		return nil, err
	}
	stored := *a
	stored.events = nil
	r.a = &stored
	return a, nil
}

func (r *memRepo) RecordBackOut(_ context.Context, _ dbgen.DBTX, _, buyerID string, _ bool, _ time.Time) error {
	r.backouts = append(r.backouts, buyerID)
	return nil
}

func (r *memRepo) BackedOut(context.Context, dbgen.DBTX, string) ([]string, error) {
	return r.backouts, nil
}

// handlerRouter mounts the handler like cmd/api; the X-Test-User header stands in for
// RequireAuth (X-Test-Admin for the admin role).
func handlerRouter(h *Handler) http.Handler {
	asUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if id := r.Header.Get("X-Test-User"); id != "" {
				r = r.WithContext(auth.NewContext(r.Context(), auth.Identity{UserID: id, Role: "user"}))
			}
			next.ServeHTTP(w, r)
		})
	}
	r := chi.NewRouter()
	r.Use(asUser)
	r.Get("/api/auctions/{auctionID}/deal", h.Deal)
	r.Post("/api/auctions/{auctionID}/deal/offer", h.Offer)
	r.Post("/api/auctions/{auctionID}/deal/accept", h.Accept)
	r.Post("/api/auctions/{auctionID}/deal/decline", h.Decline)
	r.Post("/api/admin/auctions/{auctionID}/back-out", h.AdminBackOut)
	r.Post("/api/admin/auctions/{auctionID}/second-chance", h.AdminSecondChance)
	r.Post("/api/admin/auctions/{auctionID}/unsold", h.AdminUnsold)
	return r
}

// TestHandler walks a negotiation over HTTP: the views of both parties, a refused stranger, an
// offer below the high bid, a counter-offer, acceptance; then the moderator's actions.
func TestHandler(t *testing.T) {
	a := auctionIn(t, StateNegotiation) // high bid €11 500 by highBidder, reserve €12 000 (hidden)
	a.details.ID = "auction-1"
	repo := &memRepo{a: a}
	bid := Outcome{HighBidderID: nextBidder, HighBid: eur(1_100_000)}
	svc := NewService(repo, fixedBid{next: bid}, &recordingBus{}, discardLogger())
	svc.now = func() time.Time { return endsAt.Add(time.Hour) }
	router := handlerRouter(NewHandler(svc, discardLogger()))

	call := func(method, path, user, body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		return rec.Code, got
	}
	code := func(got map[string]any) any {
		e, _ := got["error"].(map[string]any)
		return e["code"]
	}
	deal := "/api/auctions/auction-1/deal"

	status, got := call(http.MethodGet, deal, seller, "")
	if status != http.StatusOK || got["state"] != "negotiation" || got["role"] != "seller" || got["price"] != float64(lowBid.Amount) ||
		got["reserveMet"] != false || got["offer"] != nil || got["deadlineAt"] == nil {
		t.Fatalf("seller GET: %d %v", status, got)
	}
	if _, leaked := got["reserve"]; leaked {
		t.Error("the hidden reserve was sent")
	}
	if status, _ := call(http.MethodGet, deal, nextBidder, ""); status != http.StatusNotFound {
		t.Errorf("stranger GET: %d, want 404", status)
	}
	if status, _ := call(http.MethodGet, deal, "", ""); status != http.StatusUnauthorized {
		t.Errorf("anonymous GET: %d, want 401", status)
	}

	tests := []struct {
		name, path, user, body string
		want                   int
		wantCode               string
	}{
		{"offer without currency", "/offer", highBidder, `{"amount": 1180000}`, http.StatusUnprocessableEntity, "validation_failed"},
		{"offer below the high bid", "/offer", highBidder, `{"amount": 1000000, "currency": "EUR"}`, http.StatusUnprocessableEntity, "deal_refused"},
		{"offer in another currency", "/offer", highBidder, `{"amount": 1180000, "currency": "USD"}`, http.StatusUnprocessableEntity, "deal_refused"},
		{"stranger's offer", "/offer", nextBidder, `{"amount": 1180000, "currency": "EUR"}`, http.StatusForbidden, "not_party"},
		{"bad body", "/offer", highBidder, `{"amount": "lots"}`, http.StatusBadRequest, "bad_request"},
		{"bidder offers", "/offer", highBidder, `{"amount": 1180000, "currency": "EUR"}`, http.StatusOK, ""},
		{"bidder can't accept their own offer", "/accept", highBidder, ``, http.StatusUnprocessableEntity, "deal_refused"},
		{"seller accepts", "/accept", seller, ``, http.StatusOK, ""},
		{"no more offers", "/offer", seller, `{"amount": 1190000, "currency": "EUR"}`, http.StatusConflict, "invalid_state"},
	}
	for _, tt := range tests {
		status, got := call(http.MethodPost, deal+tt.path, tt.user, tt.body)
		if status != tt.want || (tt.wantCode != "" && code(got) != tt.wantCode) {
			t.Errorf("%s: %d %v, want %d %s", tt.name, status, got, tt.want, tt.wantCode)
		}
	}
	if _, got := call(http.MethodGet, deal, highBidder, ""); got["state"] != "awaiting_completion" || got["price"] != float64(1_180_000) {
		t.Errorf("after accepting: %v, want awaiting_completion at the offer", got)
	}

	// Moderator: back-out, second chance to the next bidder (who then sees the offer).
	admin := "/api/admin/auctions/auction-1"
	if status, got := call(http.MethodPost, admin+"/second-chance", "admin-1", ""); status != http.StatusConflict || code(got) != "invalid_state" {
		t.Errorf("second chance before a back-out: %d %v", status, got)
	}
	if status, got := call(http.MethodPost, admin+"/back-out", "admin-1", ""); status != http.StatusOK || got["state"] != "buyer_backed_out" {
		t.Fatalf("back-out: %d %v", status, got)
	}
	status, got = call(http.MethodPost, admin+"/second-chance", "admin-1", "")
	if status != http.StatusOK || got["state"] != "second_chance_offer" || got["buyerId"] != nextBidder || got["price"] != float64(1_100_000) {
		t.Fatalf("second chance: %d %v", status, got)
	}
	if _, got := call(http.MethodGet, deal, nextBidder, ""); got["role"] != "buyer" || got["state"] != "second_chance_offer" {
		t.Errorf("next bidder's view: %v", got)
	}
	if status, got := call(http.MethodPost, deal+"/decline", nextBidder, ""); status != http.StatusOK || got["state"] != "unsold" {
		t.Errorf("next bidder declines: %d %v", status, got)
	}
	if status, _ := call(http.MethodPost, admin+"/unsold", "admin-1", ""); status != http.StatusConflict {
		t.Errorf("unsold twice: %d, want 409", status)
	}
	if status, _ := call(http.MethodPost, "/api/admin/auctions/nope/unsold", "admin-1", ""); status != http.StatusNotFound {
		t.Errorf("unknown auction: %d, want 404", status)
	}
}
