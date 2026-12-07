package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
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
