package checkout

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
)

// testRouter mounts the handler like cmd/api does; asUser stands in for RequireAuth.
func testRouter(h *Handler) http.Handler {
	asUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if id := r.Header.Get("X-Test-User"); id != "" {
				r = r.WithContext(auth.NewContext(r.Context(), auth.Identity{UserID: id, Role: "user", Verified: true}))
			}
			next.ServeHTTP(w, r)
		})
	}
	r := chi.NewRouter()
	r.With(asUser).Get("/api/auctions/{auctionID}/order", h.Order)
	r.With(asUser).Post("/api/orders/{orderID}/fee", h.PayFee)
	r.With(asUser).Put("/api/orders/{orderID}/steps/{step}", h.SetStep)
	r.With(asUser).Post("/api/orders/{orderID}/confirm", h.Confirm)
	r.Post("/api/payments/{provider}/webhook", h.Webhook)
	return r
}

func call(t *testing.T, router http.Handler, method, path, user, body string, header http.Header) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range header {
		req.Header[k] = v
	}
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var got map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s %s: body %q is not JSON", method, path, rec.Body.String())
		}
	}
	return rec, got
}

func TestHandler(t *testing.T) {
	hs := newHarness(t)
	o := hs.start(t)
	router := testRouter(NewHandler(hs.f, slog.New(slog.NewTextHandler(io.Discard, nil))))
	orderPath := "/api/auctions/" + auctionID + "/order"

	rec, got := call(t, router, http.MethodGet, orderPath, buyerID, "", nil)
	fee, _ := got["fee"].(map[string]any)
	if rec.Code != http.StatusOK || got["role"] != "buyer" || got["status"] != "awaiting_fee" || got["contact"] != nil ||
		fee["status"] != "unpaid" || fee["quoteEur"] != float64(43_800) {
		t.Fatalf("buyer GET: %d %v", rec.Code, got)
	}
	_, got = call(t, router, http.MethodGet, orderPath, sellerID, "", nil)
	if fee, _ := got["fee"].(map[string]any); len(fee) != 1 || fee["status"] != "unpaid" {
		t.Errorf("seller sees fee details: %v", got["fee"])
	}
	if rec, _ := call(t, router, http.MethodGet, orderPath, "stranger", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("stranger GET: %d, want 404", rec.Code)
	}
	if rec, _ := call(t, router, http.MethodGet, orderPath, "", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous GET: %d, want 401", rec.Code)
	}

	stepPath := "/api/orders/" + o.ID + "/steps/1"
	if rec, got := call(t, router, http.MethodPut, stepPath, buyerID, `{"done": true}`, nil); rec.Code != http.StatusConflict ||
		got["error"].(map[string]any)["code"] != "fee_not_paid" {
		t.Errorf("step before the fee: %d %v, want 409 fee_not_paid", rec.Code, got)
	}

	feePath := "/api/orders/" + o.ID + "/fee"
	if rec, _ := call(t, router, http.MethodPost, feePath, buyerID, `{"provider": "visa"}`, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown provider: %d, want 422", rec.Code)
	}
	if rec, _ := call(t, router, http.MethodPost, feePath, sellerID, `{"provider": "maib"}`, nil); rec.Code != http.StatusForbidden {
		t.Errorf("seller pays: %d, want 403", rec.Code)
	}
	rec, got = call(t, router, http.MethodPost, feePath, buyerID, `{"provider": "maib"}`, nil)
	if rec.Code != http.StatusOK || got["status"] != "pending" || got["redirectUrl"] == "" || got["amount"] != float64(43_800) {
		t.Fatalf("pay fee: %d %v", rec.Code, got)
	}

	// The provider's callback: tampered = 400, genuine = 204, then the contacts are visible.
	ref := hs.repo.orders[o.ID].Fee.Ref
	header, body, err := hs.complete[payment.MAIB](ref, true)
	if err != nil {
		t.Fatal(err)
	}
	webhook := "/api/payments/maib/webhook"
	tampered := bytes.Replace(body, []byte("OK"), []byte("NO"), 1)
	if rec, _ := call(t, router, http.MethodPost, webhook, "", string(tampered), header); rec.Code != http.StatusBadRequest {
		t.Errorf("tampered webhook: %d, want 400", rec.Code)
	}
	if rec, _ := call(t, router, http.MethodPost, webhook, "", string(body), header); rec.Code != http.StatusNoContent {
		t.Fatalf("webhook: %d, want 204", rec.Code)
	}
	_, got = call(t, router, http.MethodGet, orderPath, sellerID, "", nil)
	if c, _ := got["contact"].(map[string]any); got["status"] != "in_progress" || c["role"] != "buyer" || c["email"] != buyerContact.Email {
		t.Errorf("seller after the fee: %v", got)
	}

	if rec, _ := call(t, router, http.MethodPut, stepPath, buyerID, `{}`, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("step without done: %d, want 422", rec.Code)
	}
	if rec, _ := call(t, router, http.MethodPut, "/api/orders/"+o.ID+"/steps/x", buyerID, `{"done": true}`, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("step x: %d, want 422", rec.Code)
	}
	rec, got = call(t, router, http.MethodPut, stepPath, buyerID, `{"done": true}`, nil)
	if steps, _ := got["checklist"].(map[string]any)["steps"].([]any); rec.Code != http.StatusOK || len(steps) != 4 || steps[0] != true {
		t.Errorf("tick step 1: %d %v", rec.Code, got["checklist"])
	}
	if rec, got := call(t, router, http.MethodPost, "/api/orders/"+o.ID+"/confirm", buyerID, "", nil); rec.Code != http.StatusConflict ||
		got["error"].(map[string]any)["code"] != "checklist_incomplete" {
		t.Errorf("confirm early: %d %v, want 409 checklist_incomplete", rec.Code, got)
	}
}
