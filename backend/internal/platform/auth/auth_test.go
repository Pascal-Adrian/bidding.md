package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRequireRole(t *testing.T) {
	tests := []struct {
		name       string
		identity   *Identity // nil = not logged in
		wantStatus int
	}{
		{name: "admin allowed", identity: &Identity{UserID: "u1", Role: RoleAdmin}, wantStatus: http.StatusOK},
		{name: "user forbidden", identity: &Identity{UserID: "u2", Role: RoleUser}, wantStatus: http.StatusForbidden},
		{name: "not logged in", identity: nil, wantStatus: http.StatusUnauthorized},
	}
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/admin", nil)
			if tt.identity != nil {
				req = req.WithContext(NewContext(req.Context(), *tt.identity))
			}
			rec := httptest.NewRecorder()
			RequireRole(RoleAdmin)(ok).ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

// TestLimitByUser checks our key function: each user has their own budget, and a route wired
// without RequireAuth fails closed (500) instead of sharing one budget between everyone.
func TestLimitByUser(t *testing.T) {
	limited := LimitByUser(2, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	send := func(userID string) int {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		if userID != "" {
			req = req.WithContext(NewContext(req.Context(), Identity{UserID: userID, Role: RoleUser}))
		}
		rec := httptest.NewRecorder()
		limited.ServeHTTP(rec, req)
		return rec.Code
	}

	for i := range 2 {
		if got := send("ana"); got != http.StatusNoContent {
			t.Fatalf("ana request %d: status = %d, want 204", i+1, got)
		}
	}
	if got := send("ana"); got != http.StatusTooManyRequests {
		t.Errorf("ana request 3: status = %d, want 429", got)
	}
	if got := send("ion"); got != http.StatusNoContent {
		t.Errorf("ion: status = %d, want 204 (own budget)", got)
	}
	if got := send(""); got != http.StatusInternalServerError {
		t.Errorf("no identity: status = %d, want 500", got)
	}
}

func TestRecheck(t *testing.T) {
	ana := Identity{UserID: "ana", Role: RoleUser}
	base := NewContext(context.Background(), ana)
	tests := []struct {
		name   string
		ctx    context.Context
		want   Identity
		wantOK bool
	}{
		{"anonymous", context.Background(), Identity{}, false},
		{"no recheck: the stored identity", base, ana, true},
		{"session ended", WithRecheck(base, func(context.Context) (Identity, bool) { return Identity{}, false }), Identity{}, false},
		{"role changed", WithRecheck(base, func(context.Context) (Identity, bool) {
			return Identity{UserID: "ana", Role: RoleAdmin}, true
		}), Identity{UserID: "ana", Role: RoleAdmin}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Recheck(tt.ctx)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("Recheck = %+v, %v; want %+v, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
