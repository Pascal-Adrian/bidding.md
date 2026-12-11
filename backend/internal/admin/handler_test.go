package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
)

// handlerRouter mounts the handler like cmd/api, with the moderator already authenticated
// (RequireAuth and RequireRole are tested with the routes).
func handlerRouter(h *Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := auth.NewContext(r.Context(), auth.Identity{UserID: modID, Role: auth.RoleAdmin})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	r.Get("/api/admin/review-queue", h.ReviewQueue)
	r.Get("/api/admin/deals", h.Deals)
	r.Get("/api/admin/deals/{threadID}/reports", h.DealReports)
	r.Get("/api/admin/users", h.Users)
	r.Post("/api/admin/users/{userID}/suspend", h.Suspend)
	r.Post("/api/admin/users/{userID}/reactivate", h.Reactivate)
	r.Get("/api/admin/events", h.Events)
	return r
}

func TestHandler(t *testing.T) {
	h := newHarness()
	h.repo.queue = []QueueItem{{ListingID: "l1", Title: "2019 Dacia Logan", ReviewedAt: now,
		Photos: []string{"a.jpg"}, Car: Car{VIN: "UU1DJF00X6X123456", Year: 2019, MileageKm: 74_000}}}
	h.repo.deals = []Deal{{ThreadID: "t1", AuctionState: "awaiting_completion", CurrentBuyer: true, Reports: 1}}
	h.repo.reports["t1"] = []Report{{MessageID: "m1", ReporterRole: "buyer", Reason: "asks for a deposit"}}
	h.repo.users = []User{{ID: userID, Email: "ion@example.md", SuspendedUntil: now.AddDate(1, 0, 0)}}
	for range 3 {
		_ = h.svc.logEvent(t.Context(), sampleEvent{AuctionID: "a1"})
	}
	router := handlerRouter(NewHandler(h.svc, discardLogger()))

	call := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		return rec.Code, got
	}

	status, got := call(http.MethodGet, "/api/admin/review-queue", "")
	listings, _ := got["listings"].([]any)
	if status != http.StatusOK || len(listings) != 1 {
		t.Fatalf("review queue: %d %v", status, got)
	}
	item := listings[0].(map[string]any)
	checks, _ := item["checks"].([]any)
	if item["resubmitted"] != true || item["startsAt"] != nil || len(checks) != 4 ||
		item["photos"].([]any)[0] != "/media/a.jpg" {
		t.Errorf("queue item: %v", item)
	}

	status, got = call(http.MethodGet, "/api/admin/deals", "")
	if deals, _ := got["deals"].([]any); status != http.StatusOK || len(deals) != 1 ||
		deals[0].(map[string]any)["status"] != "reported" {
		t.Errorf("deals: %d %v", status, got)
	}
	status, got = call(http.MethodGet, "/api/admin/deals/t1/reports", "")
	if reports, _ := got["reports"].([]any); status != http.StatusOK || len(reports) != 1 {
		t.Errorf("reports: %d %v", status, got)
	}

	status, got = call(http.MethodGet, "/api/admin/users?q=ion", "")
	if users, _ := got["users"].([]any); status != http.StatusOK || len(users) != 1 ||
		users[0].(map[string]any)["suspended"] != true || got["total"] != 1.0 {
		t.Errorf("users: %d %v", status, got)
	}
	if status, _ := call(http.MethodGet, "/api/admin/users?page=x", ""); status != http.StatusUnprocessableEntity {
		t.Errorf("users?page=x: %d", status)
	}

	if status, _ := call(http.MethodPost, "/api/admin/users/"+userID+"/suspend", `{"days": 7}`); status != http.StatusNoContent {
		t.Errorf("suspend: %d", status)
	}
	status, got = call(http.MethodPost, "/api/admin/users/"+modID+"/suspend", `{"days": 7}`)
	if e, _ := got["error"].(map[string]any); status != http.StatusUnprocessableEntity || e["code"] != "request_refused" {
		t.Errorf("suspend yourself: %d %v", status, got)
	}
	if status, _ := call(http.MethodPost, "/api/admin/users/"+userID+"/suspend", `{`); status != http.StatusBadRequest {
		t.Errorf("bad JSON: %d", status)
	}
	if status, _ := call(http.MethodPost, "/api/admin/users/"+userID+"/reactivate", ""); status != http.StatusNoContent {
		t.Errorf("reactivate: %d", status)
	}
	if status, _ := call(http.MethodPost, "/api/admin/users/nobody/reactivate", ""); status != http.StatusNotFound {
		t.Errorf("reactivate unknown: %d", status)
	}

	// The event log: two pages of two (the suspension and the reactivation were not logged:
	// the recording bus doesn't deliver).
	status, got = call(http.MethodGet, "/api/admin/events?limit=2", "")
	events, _ := got["events"].([]any)
	if status != http.StatusOK || len(events) != 2 || got["nextBefore"] != 2.0 {
		t.Fatalf("events page 1: %d %v", status, got)
	}
	if e := events[0].(map[string]any); e["name"] != "test.sample" || e["payload"].(map[string]any)["AuctionID"] != "a1" {
		t.Errorf("event: %v", e)
	}
	status, got = call(http.MethodGet, "/api/admin/events?limit=2&before=2", "")
	if events, _ := got["events"].([]any); status != http.StatusOK || len(events) != 1 || got["nextBefore"] != nil {
		t.Errorf("events page 2: %d %v", status, got)
	}
}
