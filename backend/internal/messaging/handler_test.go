package messaging

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
)

// handlerRouter mounts the handler like cmd/api; the X-Test-User header stands in for
// RequireAuth and X-Test-Admin for the admin role (RequireRole is tested with the routes).
func handlerRouter(h *Handler) http.Handler {
	asUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if id := r.Header.Get("X-Test-User"); id != "" {
				role := auth.RoleUser
				if r.Header.Get("X-Test-Admin") != "" {
					role = auth.RoleAdmin
				}
				r = r.WithContext(auth.NewContext(r.Context(), auth.Identity{UserID: id, Role: role}))
			}
			next.ServeHTTP(w, r)
		})
	}
	r := chi.NewRouter()
	r.Use(asUser)
	r.Get("/api/threads", h.Threads)
	r.Get("/api/threads/{threadID}", h.Thread)
	r.Post("/api/threads/{threadID}/messages", h.Post)
	r.Post("/api/threads/{threadID}/messages/{messageID}/report", h.Report)
	r.Get("/api/admin/threads", h.AllThreads)
	r.Post("/api/admin/threads/{threadID}/actions", h.Act)
	return r
}

// TestHandler: the parties and moderators use the thread over HTTP; a non-participant gets
// 403 on every thread route.
func TestHandler(t *testing.T) {
	h := newHarness(t)
	router := handlerRouter(NewHandler(h.svc, discardLogger()))
	call := func(method, path, user string, admin bool, body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		if admin {
			req.Header.Set("X-Test-Admin", "1")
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
	thread := "/api/threads/" + h.thread.ID

	status, got := call(http.MethodPost, thread+"/messages", buyer, false, `{"body": "When can I see the car?"}`)
	if status != http.StatusCreated || got["authorRole"] != "buyer" || got["body"] != "When can I see the car?" {
		t.Fatalf("buyer posts: %d %v", status, got)
	}
	if _, leaked := got["reports"]; leaked {
		t.Error("report count sent to a party")
	}
	msgID, _ := got["id"].(string)

	// A non-participant: 403 everywhere, whatever the route.
	for _, tt := range []struct{ method, path, body string }{
		{http.MethodGet, thread, ""},
		{http.MethodPost, thread + "/messages", `{"body": "hi"}`},
		{http.MethodPost, thread + "/messages/" + msgID + "/report", `{"reason": "spam"}`},
	} {
		if status, got := call(tt.method, tt.path, stranger, false, tt.body); status != http.StatusForbidden || code(got) != "not_participant" {
			t.Errorf("stranger %s %s: %d %v, want 403 not_participant", tt.method, tt.path, status, got)
		}
	}

	tests := []struct {
		name, method, path, user string
		admin                    bool
		body                     string
		want                     int
		wantCode                 string
	}{
		{"anonymous", http.MethodGet, thread, "", false, "", http.StatusUnauthorized, "unauthenticated"},
		{"unknown thread", http.MethodGet, "/api/threads/nope", buyer, false, "", http.StatusNotFound, "thread_not_found"},
		{"empty body", http.MethodPost, thread + "/messages", seller, false, `{"body": " "}`, http.StatusUnprocessableEntity, "validation_failed"},
		{"bad JSON", http.MethodPost, thread + "/messages", seller, false, `{"body": 1}`, http.StatusBadRequest, "bad_request"},
		{"own message", http.MethodPost, thread + "/messages/" + msgID + "/report", buyer, false, `{"reason": "x"}`, http.StatusUnprocessableEntity, "request_refused"},
		{"seller reports", http.MethodPost, thread + "/messages/" + msgID + "/report", seller, false, `{"reason": "rude"}`, http.StatusNoContent, ""},
		{"warn needs a note", http.MethodPost, "/api/admin/threads/" + h.thread.ID + "/actions", moderator, true, `{"action": "warn", "userId": "seller-1"}`, http.StatusUnprocessableEntity, "validation_failed"},
		{"warn", http.MethodPost, "/api/admin/threads/" + h.thread.ID + "/actions", moderator, true, `{"action": "warn", "userId": "seller-1", "note": "Be polite."}`, http.StatusCreated, ""},
	}
	for _, tt := range tests {
		status, got := call(tt.method, tt.path, tt.user, tt.admin, tt.body)
		if status != tt.want || (tt.wantCode != "" && code(got) != tt.wantCode) {
			t.Errorf("%s: %d %v, want %d %s", tt.name, status, got, tt.want, tt.wantCode)
		}
	}

	// The user module's refusals of a suspension.
	for _, refusal := range []error{user.ErrAdminAccount, user.ErrNotFound} {
		h.accounts.err = refusal
		status, got := call(http.MethodPost, "/api/admin/threads/"+h.thread.ID+"/actions", moderator, true,
			`{"action": "suspend", "userId": "seller-1", "days": 3}`)
		if status != http.StatusUnprocessableEntity || code(got) != "request_refused" {
			t.Errorf("suspend refused with %v: %d %v, want 422 request_refused", refusal, status, got)
		}
	}

	// The auction refusing the action maps to 409.
	h.deals.err = auction.ErrInvalidTransition
	if status, got := call(http.MethodPost, "/api/admin/threads/"+h.thread.ID+"/actions", moderator, true, `{"action": "second_chance"}`); status != http.StatusConflict || code(got) != "invalid_state" {
		t.Errorf("refused transition: %d %v", status, got)
	}
	h.deals.err = auction.ErrNoNextBidder
	if status, got := call(http.MethodPost, "/api/admin/threads/"+h.thread.ID+"/actions", moderator, true, `{"action": "second_chance"}`); status != http.StatusConflict || code(got) != "no_next_bidder" {
		t.Errorf("no next bidder: %d %v", status, got)
	}

	// The moderator sees the report count and the action; the seller sees neither.
	_, got = call(http.MethodGet, thread, moderator, true, "")
	msgs, _ := got["messages"].([]any)
	first, _ := msgs[0].(map[string]any)
	actions, _ := got["actions"].([]any)
	if got["role"] != "moderator" || first["reports"] != float64(1) || len(actions) != 1 || len(msgs) != 2 { // + the warning note
		t.Errorf("moderator's view: %v", got)
	}
	_, got = call(http.MethodGet, thread, seller, false, "")
	msgs, _ = got["messages"].([]any)
	first, _ = msgs[0].(map[string]any)
	if _, leaked := first["reports"]; leaked || got["actions"] != nil || got["role"] != "seller" {
		t.Errorf("seller's view: %v", got)
	}

	_, got = call(http.MethodGet, "/api/threads", buyer, false, "")
	if threads, _ := got["threads"].([]any); len(threads) != 1 {
		t.Errorf("buyer's threads: %v", got)
	}
	_, got = call(http.MethodGet, "/api/threads", stranger, false, "")
	if threads, _ := got["threads"].([]any); len(threads) != 0 {
		t.Errorf("stranger's threads: %v", got)
	}
}
