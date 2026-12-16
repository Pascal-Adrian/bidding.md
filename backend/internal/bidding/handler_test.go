package bidding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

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
