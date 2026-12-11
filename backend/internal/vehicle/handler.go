package vehicle

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// Handler serves the seller's car listing endpoints (/api/listings). Routes are registered in
// cmd/api/routes.go; photos, delete and submit are catalog's handler (they are the same for
// every listing type).
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler returns the car listing handler.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

type carResponse struct {
	Make       string     `json:"make"`
	Model      string     `json:"model"`
	Year       int        `json:"year"`
	MileageKm  int        `json:"mileageKm"`
	Fuel       Fuel       `json:"fuel"`
	Gearbox    Gearbox    `json:"gearbox"`
	Drivetrain Drivetrain `json:"drivetrain"`
	Body       string     `json:"body"`
	EngineCC   int        `json:"engineCc"`
	PowerHP    int        `json:"powerHp"`
	Color      Color      `json:"color"`
	VIN        string     `json:"vin"`
	Steering   Steering   `json:"steering"`
	Region     string     `json:"region"`
	Sector     string     `json:"sector"`
	Highlights string     `json:"highlights"`
}

// carListingResponse is a car listing as its seller (or an admin) sees it, reserve included.
type carListingResponse struct {
	ID              string                  `json:"id"`
	Status          catalog.Status          `json:"status"`
	RejectionReason string                  `json:"rejectionReason,omitempty"`
	Type            catalog.ListingType     `json:"type"`
	Title           string                  `json:"title"`
	Description     string                  `json:"description"`
	Currency        string                  `json:"currency"`
	StartPrice      int64                   `json:"startPrice,omitempty"`
	ReservePrice    int64                   `json:"reservePrice,omitempty"`
	BuyNowPrice     int64                   `json:"buyNowPrice,omitempty"`
	CreatedAt       time.Time               `json:"createdAt"`
	StartsAt        time.Time               `json:"startsAt,omitzero"` // the auction window
	EndsAt          time.Time               `json:"endsAt,omitzero"`
	Car             carResponse             `json:"car"`
	Photos          []catalog.PhotoResponse `json:"photos"`
}

func toResponse(v CarListingView) carListingResponse {
	core, p, c := v.Listing.Core(), v.Listing.Prices(), v.Car
	return carListingResponse{
		ID: core.ID, Status: core.Status, RejectionReason: core.RejectionReason,
		Type: v.Listing.Type(), Title: core.Title, Description: core.Description,
		Currency: string(p.Currency), StartPrice: p.Start, ReservePrice: p.Reserve, BuyNowPrice: p.BuyNow,
		CreatedAt: core.CreatedAt.UTC(), StartsAt: core.Schedule.StartsAt, EndsAt: core.Schedule.EndsAt,
		Car: carResponse{
			Make: c.Make, Model: c.Model, Year: c.Year, MileageKm: c.MileageKm, Fuel: c.Fuel,
			Gearbox: c.Gearbox, Drivetrain: c.Drivetrain, Body: c.Body, EngineCC: c.EngineCC,
			PowerHP: c.PowerHP, Color: c.Color, VIN: c.VIN, Steering: c.Steering,
			Region: c.Location.Region, Sector: c.Location.Sector, Highlights: c.Highlights,
		},
		Photos: catalog.ToPhotoResponses(v.Photos),
	}
}

// Create handles POST /api/listings: 201 + the new draft.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return
	}
	var req CarListingRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := req.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	v, err := h.svc.Create(r.Context(), id.UserID, req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toResponse(v))
}

// ListMine handles GET /api/listings/mine: 200 + the seller's car listings, newest first.
func (h *Handler) ListMine(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return
	}
	views, err := h.svc.ListMine(r.Context(), id.UserID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := make([]carListingResponse, len(views))
	for i, v := range views {
		out[i] = toResponse(v)
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Listings []carListingResponse `json:"listings"`
	}{out})
}

// Get handles GET /api/listings/{listingID}: 200 for the seller or an admin, 404 for anyone
// else (public listing pages come with search).
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return
	}
	v, err := h.svc.Get(r.Context(), chi.URLParam(r, "listingID"), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toResponse(v))
}

// Update handles PUT /api/listings/{listingID}: replaces the whole car listing while it is a
// draft or rejected. 200 + the listing.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return
	}
	var req CarListingRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := req.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	v, err := h.svc.Update(r.Context(), chi.URLParam(r, "listingID"), id.UserID, req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toResponse(v))
}

// Relist handles POST /api/listings/{listingID}/relist: 201 + the new draft, a clone of the
// seller's unsold car listing; 409 not_relistable unless the auction is unsold.
func (h *Handler) Relist(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return
	}
	v, err := h.svc.Relist(r.Context(), chi.URLParam(r, "listingID"), id.UserID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toResponse(v))
}

// vinRequest is the body of POST /api/listings/vin.
type vinRequest struct {
	VIN string `json:"vin"`
}

// vinResponse is what the decoder knew: the car fields it filled (JSON names in filled; the
// others are zero) and the normalized VIN.
type vinResponse struct {
	VIN        string     `json:"vin"`
	Filled     []string   `json:"filled"`
	Make       string     `json:"make,omitempty"`
	Model      string     `json:"model,omitempty"`
	Year       int        `json:"year,omitempty"`
	Fuel       Fuel       `json:"fuel,omitempty"`
	Gearbox    Gearbox    `json:"gearbox,omitempty"`
	Drivetrain Drivetrain `json:"drivetrain,omitempty"`
	Body       string     `json:"body,omitempty"`
	EngineCC   int        `json:"engineCc,omitempty"`
	PowerHP    int        `json:"powerHp,omitempty"`
}

// DecodeVIN handles POST /api/listings/vin: 200 + the fields the VIN decoder filled, 404
// vin_not_found when it doesn't know the VIN, 502 vin_decoder_failed when the provider is down.
func (h *Handler) DecodeVIN(w http.ResponseWriter, r *http.Request) {
	var req vinRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	car, filled, err := h.svc.DecodeVIN(r.Context(), req.VIN)
	switch {
	case errors.Is(err, ErrVINNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "vin_not_found", Message: "the decoder doesn't know this VIN"})
		return
	case errors.Is(err, ErrDecoder):
		h.logger.WarnContext(r.Context(), "vin decoder", "err", err)
		httpx.WriteError(w, http.StatusBadGateway, httpx.Error{Code: "vin_decoder_failed", Message: "the VIN decoder is not available"})
		return
	case err != nil:
		h.writeError(w, r, err)
		return
	}
	if filled == nil {
		filled = []string{}
	}
	httpx.WriteJSON(w, http.StatusOK, vinResponse{
		VIN: car.VIN, Filled: filled, Make: car.Make, Model: car.Model, Year: car.Year,
		Fuel: car.Fuel, Gearbox: car.Gearbox, Drivetrain: car.Drivetrain, Body: car.Body,
		EngineCC: car.EngineCC, PowerHP: car.PowerHP,
	})
}

// writeError maps this module's errors, then catalog's, then answers 500.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "not_found", Message: "listing not found"})
	case errors.Is(err, ErrNotRelistable):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "not_relistable", Message: "only an unsold car can be relisted"})
	case catalog.WriteError(w, err):
	default:
		h.logger.ErrorContext(r.Context(), "vehicle handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	}
}
