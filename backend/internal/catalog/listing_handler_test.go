package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
)

// newListingRouter mounts the catalog's listing and admin handlers like routes.go does, with
// a stand-in for RequireAuth: the caller is the identity passed to do (none = anonymous).
func newListingRouter(f fixture) http.Handler {
	h := NewHandler(f.svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r := chi.NewRouter()
	r.Delete("/listings/{listingID}", h.DeleteListing)
	r.Post("/listings/{listingID}/submit", h.SubmitListing)
	r.Post("/listings/{listingID}/photos", h.UploadPhoto)
	r.Put("/listings/{listingID}/photos/order", h.ReorderPhotos)
	r.Delete("/listings/{listingID}/photos/{photoID}", h.DeletePhoto)
	r.Get("/admin/listings", h.ReviewQueue)
	r.Post("/admin/listings/{listingID}/approve", h.Approve)
	r.Post("/admin/listings/{listingID}/reject", h.Reject)
	return r
}

func doAs(t *testing.T, h http.Handler, id *auth.Identity, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	if id != nil {
		req = req.WithContext(auth.NewContext(req.Context(), *id))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// multipartPhoto builds an upload request with data in the given field.
func multipartPhoto(t *testing.T, path, field string, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(field, "car.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return body.Error.Code
}

func TestUploadPhotoHandler(t *testing.T) {
	f := newFixture(t)
	h := newListingRouter(f)
	id := f.newListing(t, f.seller).Core().ID
	path := "/listings/" + id + "/photos"

	rec := doAs(t, h, &f.seller, multipartPhoto(t, path, "photo", testJPEG(t, 640, 480)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s, want 201", rec.Code, rec.Body)
	}
	var p PhotoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.ID == "" || !strings.HasPrefix(p.URL, "/media/listings/"+id+"/") || p.Width != 640 {
		t.Errorf("upload body = %s", rec.Body)
	}

	tests := []struct {
		name       string
		caller     *auth.Identity
		req        *http.Request
		wantStatus int
		wantCode   string
	}{
		{name: "anonymous", caller: nil, req: multipartPhoto(t, path, "photo", testJPEG(t, 640, 480)),
			wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
		{name: "someone else's listing", caller: &f.unverified, req: multipartPhoto(t, path, "photo", testJPEG(t, 640, 480)),
			wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "wrong field name", caller: &f.seller, req: multipartPhoto(t, path, "image", testJPEG(t, 640, 480)),
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "not multipart", caller: &f.seller, req: httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")),
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "not an image", caller: &f.seller, req: multipartPhoto(t, path, "photo", []byte("plain text")),
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "body over the limit", caller: &f.seller, req: multipartPhoto(t, path, "photo", make([]byte, MaxPhotoBytes+(2<<20))),
			wantStatus: http.StatusRequestEntityTooLarge, wantCode: "too_large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doAs(t, h, tt.caller, tt.req)
			if rec.Code != tt.wantStatus || errorCode(t, rec) != tt.wantCode {
				t.Errorf("got %d %s, want %d %s", rec.Code, rec.Body, tt.wantStatus, tt.wantCode)
			}
		})
	}
}

func TestReviewHandlers(t *testing.T) {
	f := newFixture(t)
	h := newListingRouter(f)
	id := f.newListing(t, f.seller).Core().ID
	f.addPhotos(t, id, f.seller, MinPhotos)

	post := func(path, body string) *http.Request {
		return httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	}

	if rec := doAs(t, h, &f.unverified, post("/listings/"+id+"/submit", "")); rec.Code != http.StatusNotFound {
		t.Errorf("submit by another user: %d, want 404", rec.Code)
	}
	rec := doAs(t, h, &f.seller, post("/listings/"+id+"/submit", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"pending_review"`) {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body)
	}
	if rec := doAs(t, h, &f.seller, httptest.NewRequest(http.MethodDelete, "/listings/"+id, nil)); rec.Code != http.StatusConflict || errorCode(t, rec) != "not_editable" {
		t.Errorf("delete in review: %d %s, want 409 not_editable", rec.Code, rec.Body)
	}

	rec = doAs(t, h, &f.admin, httptest.NewRequest(http.MethodGet, "/admin/listings", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id) {
		t.Errorf("queue: %d %s", rec.Code, rec.Body)
	}
	if rec := doAs(t, h, &f.admin, post("/admin/listings/"+id+"/reject", `{"reason": ""}`)); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("reject without reason: %d %s, want 422", rec.Code, rec.Body)
	}
	if rec := doAs(t, h, &f.admin, post("/admin/listings/"+id+"/reject", `{"why": "x"}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("reject with unknown field: %d, want 400", rec.Code)
	}
	rec = doAs(t, h, &f.admin, post("/admin/listings/"+id+"/approve", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"approved"`) {
		t.Errorf("approve: %d %s", rec.Code, rec.Body)
	}
	if rec := doAs(t, h, &f.admin, post("/admin/listings/"+id+"/approve", "")); rec.Code != http.StatusConflict || errorCode(t, rec) != "not_pending_review" {
		t.Errorf("approve twice: %d %s, want 409 not_pending_review", rec.Code, rec.Body)
	}
}

func TestSubmitNeedsVerification(t *testing.T) {
	f := newFixture(t)
	h := newListingRouter(f)
	id := f.newListing(t, f.unverified).Core().ID
	rec := doAs(t, h, &f.unverified, httptest.NewRequest(http.MethodPost, "/listings/"+id+"/submit", nil))
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "verification_required" {
		t.Errorf("submit unverified: %d %s, want 403 verification_required", rec.Code, rec.Body)
	}
}

func TestRequestValidate(t *testing.T) {
	start := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	tooMany := make([]string, MaxPhotos+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprint(i)
	}
	tests := []struct {
		name    string
		req     interface{ Validate() error }
		wantErr string // the invalid field, "" for a valid request
	}{
		{"reorder: ok", reorderRequest{PhotoIDs: []string{"a", "b"}}, ""},
		{"reorder: empty", reorderRequest{}, "photoIds"},
		{"reorder: too many", reorderRequest{PhotoIDs: tooMany}, "photoIds"},
		{"reorder: duplicate", reorderRequest{PhotoIDs: []string{"a", "b", "a"}}, "photoIds"},
		{"reject: ok", rejectRequest{Reason: " Photos are blurry "}, ""},
		{"reject: blank", rejectRequest{Reason: "   "}, "reason"},
		{"reject: too long", rejectRequest{Reason: strings.Repeat("é", maxReasonLen+1)}, "reason"},
		{"approve: no window (the default is used)", approveRequest{}, ""},
		{"approve: 7 days", approveRequest{StartsAt: start, EndsAt: start.Add(7 * 24 * time.Hour)}, ""},
		{"approve: start only", approveRequest{StartsAt: start}, "endsAt"},
		{"approve: end only", approveRequest{EndsAt: start}, "startsAt"},
		{"approve: too short", approveRequest{StartsAt: start, EndsAt: start.Add(time.Hour)}, "endsAt"},
		{"approve: too long", approveRequest{StartsAt: start, EndsAt: start.Add(MaxAuctionDuration + time.Hour)}, "endsAt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			var verr ValidationError
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && (!errors.As(err, &verr) || verr[tt.wantErr] == ""):
				t.Errorf("Validate() = %v, want a ValidationError for %q", err, tt.wantErr)
			}
		})
	}
}
