package notification

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// fakeRepo is an in-memory Repository with the same semantics as the Postgres one
// (repository_test.go tests that one).
type fakeRepo struct {
	mu    sync.Mutex
	ns    []Notification   // oldest first; UUIDv7 strings sort by time
	prefs map[string]Prefs // per user; missing = every switch on
}

func (f *fakeRepo) Prefs(_ context.Context, userID string) (Prefs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.prefs[userID]; ok {
		return p, nil
	}
	return Prefs{Outbid: true, Results: true}, nil
}

func (f *fakeRepo) Create(_ context.Context, n Notification) (Notification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n.ListingTitle = "2016 VW Passat"
	f.ns = append(f.ns, n)
	return n, nil
}

func (f *fakeRepo) List(_ context.Context, userID, before string, limit int) ([]Notification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Notification
	for _, n := range slices.Backward(f.ns) {
		if n.UserID == userID && (before == "" || n.ID < before) && len(out) < limit {
			out = append(out, n)
		}
	}
	return out, nil
}

func (f *fakeRepo) CountUnread(_ context.Context, userID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, n := range f.ns {
		if n.UserID == userID && n.ReadAt.IsZero() {
			count++
		}
	}
	return count, nil
}

func (f *fakeRepo) MarkRead(_ context.Context, userID, id string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, n := range f.ns {
		if n.ID == id && n.UserID == userID {
			if n.ReadAt.IsZero() {
				f.ns[i].ReadAt = now
			}
			return nil
		}
	}
	return ErrNotFound
}

func (f *fakeRepo) MarkAllRead(_ context.Context, userID string, now time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for i, n := range f.ns {
		if n.UserID == userID && n.ReadAt.IsZero() {
			f.ns[i].ReadAt = now
			count++
		}
	}
	return count, nil
}

// testRouter mounts the routes like routes.go, with a stand-in for RequireAuth: the caller is
// the user ID in the X-Test-User header; without it the request has no identity.
func testRouter(h *Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if id := req.Header.Get("X-Test-User"); id != "" {
				req = req.WithContext(auth.NewContext(req.Context(), auth.Identity{UserID: id, Role: auth.RoleUser}))
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Route("/api/notifications", func(r chi.Router) {
		r.Get("/", h.List)
		r.Post("/read-all", h.MarkAllRead)
		r.Post("/{notificationID}/read", h.MarkRead)
	})
	return r
}

type page struct {
	Notifications []map[string]any `json:"notifications"`
	UnreadCount   int              `json:"unreadCount"`
	NextBefore    *string          `json:"nextBefore"`
}

func TestNotificationEndpoints(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo, nil)
	readAt := time.Date(2026, 12, 8, 19, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return readAt }
	router := testRouter(NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil))))

	// Three notifications for ana (oldest first), one for ion.
	var anas []string
	for _, user := range []string{"ana", "ana", "ion", "ana"} {
		n := Notification{ID: uuid.NewV7().String(), UserID: user, Kind: KindOutbid, Role: RoleBidder,
			AuctionID: "a1", ListingID: "l1", Amount: money.Money{Amount: 600000, Currency: money.EUR},
			CreatedAt: readAt.Add(-time.Hour)}
		repo.Create(context.Background(), n)
		if user == "ana" {
			anas = append(anas, n.ID)
		}
	}

	do := func(method, path, user string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	list := func(query string) page {
		t.Helper()
		rec := do(http.MethodGet, "/api/notifications"+query, "ana")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", query, rec.Code, rec.Body)
		}
		var p page
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("pages, newest first, own only", func(t *testing.T) {
		p := list("?limit=2")
		if len(p.Notifications) != 2 || p.Notifications[0]["id"] != anas[2] || p.Notifications[1]["id"] != anas[1] {
			t.Fatalf("first page = %v", p.Notifications)
		}
		if p.UnreadCount != 3 || p.NextBefore == nil || *p.NextBefore != anas[1] {
			t.Errorf("unreadCount = %d, nextBefore = %v; want 3 and %s", p.UnreadCount, p.NextBefore, anas[1])
		}
		first := p.Notifications[0]
		if first["kind"] != "outbid" || first["role"] != "bidder" || first["listingTitle"] != "2016 VW Passat" ||
			first["amount"] != 600000.0 || first["currency"] != "EUR" {
			t.Errorf("notification = %v", first)
		}
		if _, ok := first["readAt"]; ok {
			t.Errorf("readAt present on an unread notification: %v", first)
		}
		p = list("?limit=2&before=" + *p.NextBefore)
		if len(p.Notifications) != 1 || p.Notifications[0]["id"] != anas[0] || p.NextBefore != nil {
			t.Errorf("second page = %v, nextBefore %v; want [first], null", p.Notifications, p.NextBefore)
		}
	})

	t.Run("bad query", func(t *testing.T) {
		for _, q := range []string{"?limit=0", "?limit=51", "?limit=ten", "?before=nope"} {
			if rec := do(http.MethodGet, "/api/notifications"+q, "ana"); rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("GET %s = %d, want 422", q, rec.Code)
			}
		}
	})

	t.Run("mark read", func(t *testing.T) {
		if rec := do(http.MethodPost, "/api/notifications/"+anas[0]+"/read", "ion"); rec.Code != http.StatusNotFound {
			t.Errorf("someone else's = %d, want 404", rec.Code)
		}
		for range 2 { // the second time changes nothing and still answers 204
			if rec := do(http.MethodPost, "/api/notifications/"+anas[0]+"/read", "ana"); rec.Code != http.StatusNoContent {
				t.Fatalf("mark read = %d %s, want 204", rec.Code, rec.Body)
			}
		}
		p := list("")
		if p.UnreadCount != 2 || p.Notifications[2]["readAt"] != readAt.Format(time.RFC3339) {
			t.Errorf("unreadCount = %d, readAt = %v; want 2, %s", p.UnreadCount, p.Notifications[2]["readAt"], readAt.Format(time.RFC3339))
		}
	})

	t.Run("mark all read", func(t *testing.T) {
		if rec := do(http.MethodPost, "/api/notifications/read-all", "ana"); rec.Code != http.StatusNoContent {
			t.Fatalf("read-all = %d, want 204", rec.Code)
		}
		if p := list(""); p.UnreadCount != 0 {
			t.Errorf("unreadCount = %d, want 0", p.UnreadCount)
		}
		if n, _ := repo.CountUnread(context.Background(), "ion"); n != 1 {
			t.Errorf("ion's unread = %d, want 1 (untouched)", n)
		}
	})

	t.Run("no session", func(t *testing.T) {
		if rec := do(http.MethodGet, "/api/notifications", ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET without identity = %d, want 401", rec.Code)
		}
	})
}

// TestNotifySkipsSwitchedOff: a user who switched outbid off gets none; others still do.
func TestNotifySkipsSwitchedOff(t *testing.T) {
	repo := &fakeRepo{prefs: map[string]Prefs{"u1": {Results: true}}}
	s := NewService(repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := s.notify(context.Background(), []Notification{
		{ID: "a", UserID: "u1", Kind: KindOutbid, Role: RoleBidder},
		{ID: "b", UserID: "u2", Kind: KindOutbid, Role: RoleBidder},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.ns) != 1 || repo.ns[0].UserID != "u2" {
		t.Errorf("stored %+v, want only u2's", repo.ns)
	}
}
