package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeRepo returns fixed records or a fixed error. The embedded (nil) Repository makes it
// satisfy the interface; calling a listing method would panic, and handler tests don't.
type fakeRepo struct {
	Repository
	records []CategoryRecord
	err     error
}

func (f fakeRepo) ListCategories(context.Context) ([]CategoryRecord, error) { return f.records, f.err }

func getCategories(t *testing.T, repo Repository) *httptest.ResponseRecorder {
	t.Helper()
	h := NewHandler(NewService(repo, nil, nil, nil), slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := httptest.NewRecorder()
	h.Categories(rec, httptest.NewRequest(http.MethodGet, "/api/categories", nil))
	return rec
}

func TestCategoriesHandler(t *testing.T) {
	rec := getCategories(t, fakeRepo{records: []CategoryRecord{
		{ID: 1, Slug: "vehicles", Name: "Vehicles"},
		{ID: 2, ParentID: 1, Slug: "cars", Name: "Cars"},
		{ID: 3, ParentID: 2, Slug: "sedan", Name: "Sedan"},
	}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body)
	}
	// Leaves have "children": [] (not null or missing), so the frontend type is simple.
	want := `{"categories":[{"id":1,"slug":"vehicles","name":"Vehicles","children":[` +
		`{"id":2,"slug":"cars","name":"Cars","children":[` +
		`{"id":3,"slug":"sedan","name":"Sedan","children":[]}]}]}]}`
	if got := compactJSON(t, rec.Body.Bytes()); got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
}

func TestCategoriesHandlerEmpty(t *testing.T) {
	rec := getCategories(t, fakeRepo{})
	if got := compactJSON(t, rec.Body.Bytes()); rec.Code != http.StatusOK || got != `{"categories":[]}` {
		t.Errorf("got %d %s, want 200 {\"categories\":[]}", rec.Code, got)
	}
}

func TestCategoriesHandlerErrors(t *testing.T) {
	tests := []struct {
		name string
		repo fakeRepo
	}{
		{name: "database error", repo: fakeRepo{err: errors.New("connection refused")}},
		{name: "broken tree", repo: fakeRepo{records: []CategoryRecord{{ID: 2, ParentID: 9, Slug: "orphan"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getCategories(t, tt.repo)
			var body struct {
				Error struct{ Code string } `json:"error"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if rec.Code != http.StatusInternalServerError || body.Error.Code != "internal" {
				t.Errorf("got %d %s, want 500 with code internal", rec.Code, rec.Body)
			}
		})
	}
}

func compactJSON(t *testing.T, b []byte) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil { // drops whitespace, keeps field order
		t.Fatalf("invalid JSON %q: %v", b, err)
	}
	return buf.String()
}
