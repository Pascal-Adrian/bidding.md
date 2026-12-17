package vehicle

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
)

// newCarRouter mounts the car listing handler on a rolled-back transaction, as routes.go does.
func newCarRouter(t *testing.T, d testDB) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	disk, err := storage.NewLocalDisk(t.TempDir(), "/media")
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.NewService(catalog.NewPostgresRepository(d.tx, money.PlaceholderRates()), disk, nil, logger) // no events here
	svc := NewService(&stubDecoder{}, newTestRepo(d.tx), cat)
	h := NewHandler(svc, logger)

	r := chi.NewRouter()
	r.Post("/listings", h.Create)
	r.Get("/listings/mine", h.ListMine)
	r.Get("/listings/{listingID}", h.Get)
	r.Put("/listings/{listingID}", h.Update)
	return r
}

const validRequest = `{
	"type": "reserve_auction", "currency": "EUR", "startPrice": 1000000, "reservePrice": 1500000,
	"make": "Volkswagen", "model": "Passat B8 Variant", "year": 2018, "mileageKm": 148000,
	"fuel": "diesel", "gearbox": "automatic", "drivetrain": "fwd", "body": "wagon",
	"engineCc": 1968, "powerHp": 150, "color": "grey", "vin": "WVWZZZ3CZJE123456",
	"steering": "left", "region": "chisinau", "sector": "botanica",
	"highlights": "2.0 TDI, DSG, one owner", "description": "Full service history."
}`

func call(t *testing.T, h http.Handler, caller *auth.Identity, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if caller != nil {
		req = req.WithContext(auth.NewContext(req.Context(), *caller))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCarListingHandlers(t *testing.T) {
	d := newTestDB(t)
	h := newCarRouter(t, d)
	seller := auth.Identity{UserID: d.sellerID, Role: auth.RoleUser}
	other := auth.Identity{UserID: "6f1c0e5a-0000-4000-8000-000000000001", Role: auth.RoleUser}
	admin := auth.Identity{UserID: "6f1c0e5a-0000-4000-8000-000000000002", Role: auth.RoleAdmin}

	rec := call(t, h, &seller, http.MethodPost, "/listings", validRequest)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var created carListingResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Status != catalog.StatusDraft || created.Title != "2018 Volkswagen Passat B8 Variant" ||
		created.ReservePrice != 1500000 || created.Car.Body != "wagon" || created.Car.VIN != "WVWZZZ3CZJE123456" {
		t.Errorf("created = %+v", created)
	}
	if !strings.Contains(rec.Body.String(), `"photos":[]`) {
		t.Errorf("photos should be [] not null: %s", rec.Body)
	}
	path := "/listings/" + created.ID

	// Read: seller and admin yes, anyone else 404.
	for _, tt := range []struct {
		name   string
		caller auth.Identity
		want   int
	}{{"seller", seller, 200}, {"admin", admin, 200}, {"other user", other, 404}} {
		if rec := call(t, h, &tt.caller, http.MethodGet, path, ""); rec.Code != tt.want {
			t.Errorf("GET as %s: %d, want %d", tt.name, rec.Code, tt.want)
		}
	}

	// Update a draft: the title follows the car.
	updated := strings.Replace(validRequest, `"year": 2018`, `"year": 2019`, 1)
	rec = call(t, h, &seller, http.MethodPut, path, updated)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title":"2019 Volkswagen Passat B8 Variant"`) {
		t.Errorf("update: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, &other, http.MethodPut, path, updated); rec.Code != http.StatusNotFound {
		t.Errorf("update by another user: %d, want 404", rec.Code)
	}

	// List: the seller sees it, someone else sees nothing.
	if rec := call(t, h, &seller, http.MethodGet, "/listings/mine", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), created.ID) {
		t.Errorf("mine (seller): %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, &other, http.MethodGet, "/listings/mine", ""); rec.Code != 200 || rec.Body.String() != "{\"listings\":[]}\n" {
		t.Errorf("mine (other): %d %q", rec.Code, rec.Body)
	}

	// In review it can't be edited.
	if _, err := d.tx.Exec(context.Background(), `UPDATE listings SET status = 'pending_review' WHERE id = $1`, created.ID); err != nil {
		t.Fatal(err)
	}
	rec = call(t, h, &seller, http.MethodPut, path, updated)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not_editable") {
		t.Errorf("update in review: %d %s, want 409 not_editable", rec.Code, rec.Body)
	}
}

func TestCreateCarListingErrors(t *testing.T) {
	d := newTestDB(t)
	h := newCarRouter(t, d)
	seller := auth.Identity{UserID: d.sellerID, Role: auth.RoleUser}

	bad := strings.NewReplacer(`"vin": "WVWZZZ3CZJE123456"`, `"vin": "short"`, `"year": 2018`, `"year": 1900`).Replace(validRequest)
	rec := call(t, h, &seller, http.MethodPost, "/listings", bad)
	var body struct {
		Error struct {
			Code   string
			Fields map[string]string
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusUnprocessableEntity || body.Error.Fields["vin"] == "" || body.Error.Fields["year"] == "" {
		t.Errorf("invalid car: %d %s, want 422 with vin and year", rec.Code, rec.Body)
	}

	if rec := call(t, h, &seller, http.MethodPost, "/listings", `{"customsCleared": true}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d, want 400 (there is no customs field)", rec.Code)
	}
	if rec := call(t, h, nil, http.MethodPost, "/listings", validRequest); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d, want 401", rec.Code)
	}
	if rec := call(t, h, &seller, http.MethodGet, "/listings/not-a-uuid", ""); rec.Code != http.StatusNotFound {
		t.Errorf("GET malformed id: %d, want 404", rec.Code)
	}
}

func TestDecodeVINHandler(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	passat := DecodedVIN{Make: "Volkswagen", Model: "Passat B8 Variant", Year: 2018, Fuel: FuelDiesel, Body: "wagon"}
	tests := []struct {
		name     string
		decoder  stubDecoder
		body     string
		wantCode int
		want     string // a substring of the body
	}{
		{"known VIN", stubDecoder{decoded: passat}, `{"vin":" wvwzzz3czje123456 "}`, http.StatusOK,
			`{"vin":"WVWZZZ3CZJE123456","filled":["make","model","year","fuel","body"],"make":"Volkswagen","model":"Passat B8 Variant","year":2018,"fuel":"diesel","body":"wagon"}`},
		{"nothing known", stubDecoder{}, `{"vin":"WVWZZZ3CZJE123456"}`, http.StatusOK, `"filled":[]`},
		{"malformed", stubDecoder{}, `{"vin":"WVWZZZ3CZJE12345O"}`, http.StatusUnprocessableEntity, `"vin"`},
		{"unknown", stubDecoder{err: ErrVINNotFound}, `{"vin":"WVWZZZ3CZJE123456"}`, http.StatusNotFound, `vin_not_found`},
		{"provider down", stubDecoder{err: fmt.Errorf("timeout: %w", ErrDecoder)}, `{"vin":"WVWZZZ3CZJE123456"}`, http.StatusBadGateway, `vin_decoder_failed`},
		{"bad JSON", stubDecoder{}, `{"vin":`, http.StatusBadRequest, ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(NewService(&tt.decoder, nil, nil), logger)
			rec := call(t, http.HandlerFunc(h.DecodeVIN), nil, http.MethodPost, "/listings/vin", tt.body)
			if rec.Code != tt.wantCode || !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("got %d %s, want %d containing %s", rec.Code, rec.Body, tt.wantCode, tt.want)
			}
		})
	}
}
