package bidding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
)

// testRouter mounts the bid routes like routes.go, with a stand-in for RequireAuth: the caller
// is the user ID in the X-Test-User header (verified unless X-Test-Unverified is set), and a
// request without it has no identity.
func testRouter(h *Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if id := req.Header.Get("X-Test-User"); id != "" {
				req = req.WithContext(auth.NewContext(req.Context(), auth.Identity{
					UserID: id, Role: auth.RoleUser, Verified: req.Header.Get("X-Test-Unverified") == ""}))
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Route("/api/auctions/{auctionID}/bids", func(r chi.Router) {
		r.Get("/", h.History)
		r.Post("/", h.PlaceBid)
		r.Delete("/{bidID}", h.RetractBid)
	})
	r.Post("/api/auctions/{auctionID}/buy-now", h.BuyNow)
	return r
}

type apiError struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields"`
	} `json:"error"`
}

// fakePurchases is checkout's count of completed purchases, by user ID.
type fakePurchases map[string]int

func (p fakePurchases) CompletedPurchases(_ context.Context, userID string) (int, error) {
	return p[userID], nil
}

// TestBidEndpoints drives place, retract and history through HTTP against Postgres.
func TestBidEndpoints(t *testing.T) {
	tx := newTestTx(t)
	svc, auctions, _ := newServices(tx, &recordingBus{})
	r := startAuction(t, tx, auctions)
	purchases := fakePurchases{}
	router := testRouter(NewHandler(svc, purchases, discardLogger()))
	ana, bob := r.bidders[0], r.bidders[1]
	bids := "/api/auctions/" + r.auctionID + "/bids"

	do := func(method, path, user, body string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	wantError := func(rec *httptest.ResponseRecorder, status int, code string) apiError {
		t.Helper()
		var e apiError
		if rec.Code != status || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != code {
			t.Fatalf("got %d %s, want %d with code %s", rec.Code, rec.Body, status, code)
		}
		return e
	}
	history := func(user string) historyResponse {
		t.Helper()
		rec := do(http.MethodGet, bids, user, "")
		var h historyResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &h) != nil {
			t.Fatalf("history: %d %s", rec.Code, rec.Body)
		}
		return h
	}

	// Before any bid: no high bid, the minimum is the start price.
	if h := history(ana); h.HighBid != nil || h.MinimumBid != 500000 || h.Currency != "EUR" || len(h.Bids) != 0 {
		t.Fatalf("empty history = %+v", h)
	}

	// Requests that are refused before or by the validation chain.
	wantError(do(http.MethodPost, bids, "", `{"amount":500000,"currency":"EUR"}`), http.StatusUnauthorized, "unauthenticated")
	wantError(do(http.MethodPost, bids, ana, `{"amount":`), http.StatusBadRequest, "bad_request")
	if e := wantError(do(http.MethodPost, bids, ana, `{"amount":0,"currency":"GBP"}`), http.StatusUnprocessableEntity, "validation_failed"); len(e.Error.Fields) != 2 {
		t.Errorf("fields = %v, want amount and currency", e.Error.Fields)
	}
	wantError(do(http.MethodPost, bids, ana, `{"amount":922337203685477580,"currency":"USD"}`), http.StatusUnprocessableEntity, "validation_failed")
	wantError(do(http.MethodPost, bids, ana, `{"amount":500000,"currency":"MDL"}`), http.StatusUnprocessableEntity, "wrong_currency")
	wantError(do(http.MethodPost, bids, ana, `{"amount":500000,"currency":"EUR"}`, "X-Test-Unverified", "1"), http.StatusForbidden, "verification_required")
	wantError(do(http.MethodPost, bids, r.sellerID, `{"amount":500000,"currency":"EUR"}`), http.StatusForbidden, "own_auction")
	wantError(do(http.MethodPost, "/api/auctions/00000000-0000-0000-0000-000000000000/bids", ana, `{"amount":500000,"currency":"EUR"}`), http.StatusNotFound, "auction_not_found")
	wantError(do(http.MethodPost, "/api/auctions/not-a-uuid/bids", ana, `{"amount":500000,"currency":"EUR"}`), http.StatusNotFound, "auction_not_found")

	// ana opens at €5 000; bob must bid at least €5 100.
	rec := do(http.MethodPost, bids, ana, `{"amount":500000,"currency":"EUR"}`)
	var placed placedResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &placed) != nil || placed.ID == "" || placed.Amount != 500000 {
		t.Fatalf("ana's bid: %d %s", rec.Code, rec.Body)
	}
	if e := wantError(do(http.MethodPost, bids, bob, `{"amount":505000,"currency":"EUR"}`), http.StatusConflict, "below_minimum"); !strings.Contains(e.Error.Message, "5100.00 EUR") {
		t.Errorf("below_minimum message = %q, want it to name the minimum", e.Error.Message)
	}
	rec = do(http.MethodPost, bids, bob, `{"amount":510000,"currency":"EUR"}`)
	var bobs placedResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &bobs) != nil {
		t.Fatalf("bob's bid: %d %s", rec.Code, rec.Body)
	}

	// History as ana: newest first, bidders by number, her own bid marked.
	h := history(ana)
	if len(h.Bids) != 2 || h.Bids[0].ID != bobs.ID || h.Bids[0].BidderNumber != 2 || h.Bids[0].Mine ||
		h.Bids[1].BidderNumber != 1 || !h.Bids[1].Mine || h.HighBid == nil || h.HighBid.ID != bobs.ID || h.MinimumBid != 520000 {
		t.Fatalf("history = %+v", h)
	}
	// Anonymous (the route is public): the same bidder numbers, nothing marked as theirs.
	if h := history(""); len(h.Bids) != 2 || h.Bids[0].BidderNumber != 2 || h.Bids[0].Mine || h.Bids[1].Mine {
		t.Fatalf("anonymous history = %+v", h)
	}

	// Retractions: not someone else's, then bob's own (its ID in upper case is the same bid),
	// then not twice; something that isn't a bid ID is no bid.
	wantError(do(http.MethodDelete, bids+"/"+bobs.ID, ana, ""), http.StatusForbidden, "not_your_bid")
	wantError(do(http.MethodDelete, bids+"/not-a-uuid", bob, ""), http.StatusNotFound, "bid_not_found")
	if rec := do(http.MethodDelete, bids+"/"+strings.ToUpper(bobs.ID), bob, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("bob's retraction: %d %s", rec.Code, rec.Body)
	}
	wantError(do(http.MethodDelete, bids+"/"+bobs.ID, bob, ""), http.StatusConflict, "already_retracted")
	wantError(do(http.MethodDelete, bids+"/"+placed.ID+"0", ana, ""), http.StatusNotFound, "bid_not_found")

	h = history(bob)
	if h.HighBid == nil || h.HighBid.ID != placed.ID || h.MinimumBid != 510000 || h.Bids[0].RetractedAt.IsZero() || !h.Bids[0].Mine {
		t.Errorf("history after the retraction = %+v", h)
	}

	// The new-account limit (€100,000) ends with the first completed purchase.
	const overLimit = `{"amount":12000000,"currency":"EUR"}`
	wantError(do(http.MethodPost, bids, bob, overLimit), http.StatusForbidden, "bid_limit")
	purchases[bob] = 1
	if rec := do(http.MethodPost, bids, bob, overLimit); rec.Code != http.StatusCreated {
		t.Errorf("bid over the limit after a completed purchase: %d %s, want 201", rec.Code, rec.Body)
	}
}

// TestBuyNowEndpoint: a purchase ends the auction for the buyer, is logged and replays to the
// same bids; once there is a bid (or no buy-now price) it is refused and leaves no trace.
func TestBuyNowEndpoint(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	bus := &recordingBus{}
	svc, auctions, store := newServices(tx, bus)
	router := testRouter(NewHandler(svc, fakePurchases{}, discardLogger()))
	buy := func(auctionID, user string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/api/auctions/"+auctionID+"/buy-now", nil)
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var e apiError
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		return rec.Code, e.Error.Code
	}
	price := int64(900_000)

	r := startAuctionOf(t, tx, auctions, "buy_it_now", &price)
	if status, code := buy(r.auctionID, ""); status != http.StatusUnauthorized {
		t.Errorf("anonymous: %d %s, want 401", status, code)
	}
	if status, code := buy(r.auctionID, r.sellerID); status != http.StatusForbidden || code != "own_auction" {
		t.Errorf("the seller: %d %s, want 403 own_auction", status, code)
	}
	bus.events = nil
	if status, code := buy(r.auctionID, r.bidders[0]); status != http.StatusCreated {
		t.Fatalf("buy now: %d %s, want 201", status, code)
	}
	if names := bus.names(); !slices.Equal(names, []string{"auction.ended", "auction.won"}) {
		t.Errorf("events %v, want ended, won", names)
	}
	deal, err := auctions.Deal(ctx, r.auctionID, r.bidders[0])
	if err != nil || deal.State != auction.StateAwaitingCompletion || deal.Price != eur(price) {
		t.Errorf("deal = %s at %s, %v; want awaiting_completion at the buy-now price", deal.State, deal.Price, err)
	}
	stored, err := storedBook(ctx, store, r.auctionID)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := svc.Replay(ctx, r.auctionID)
	if err != nil || len(stored.Bids) != 1 || !reflect.DeepEqual(stored, replayed) {
		t.Errorf("stored %+v, replayed %+v, %v; want the same single purchase", stored, replayed, err)
	}
	if status, code := buy(r.auctionID, r.bidders[1]); status != http.StatusConflict || code != "auction_not_open" {
		t.Errorf("buying a sold car: %d %s, want 409 auction_not_open", status, code)
	}

	// Someone bid first: refused, and the purchase record is rolled back.
	r = startAuctionOf(t, tx, auctions, "buy_it_now", &price)
	if _, err := svc.Execute(ctx, PlaceBid{r.auctionID, verified(r.bidders[0]), eur(5_000_00)}); err != nil {
		t.Fatal(err)
	}
	if status, code := buy(r.auctionID, r.bidders[1]); status != http.StatusConflict || code != "buy_now_closed" {
		t.Errorf("after a bid: %d %s, want 409 buy_now_closed", status, code)
	}
	if book, err := storedBook(ctx, store, r.auctionID); err != nil || len(book.Bids) != 1 {
		t.Errorf("bids after the refusal: %+v, %v; want only the first bid", book, err)
	}

	r = startAuction(t, tx, auctions)
	if status, code := buy(r.auctionID, r.bidders[0]); status != http.StatusConflict || code != "no_buy_now" {
		t.Errorf("an auction without buy-now: %d %s, want 409 no_buy_now", status, code)
	}
}
