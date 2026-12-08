package catalog

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// UploadTimeout is how long a photo upload may take: a 10 MB photo over a slow mobile
// connection needs far more than the API's usual 10 s. routes.go uses it for the route's
// Timeout, and UploadPhoto extends the connection's read and write deadlines to match.
const UploadTimeout = 2 * time.Minute

// listingSummary is the generic view of a listing (no type-specific fields). Prices are in
// minor units of currency; reservePrice is only ever sent to the seller and admins.
type listingSummary struct {
	ID              string    `json:"id"`
	Status          Status    `json:"status"`
	Type            string    `json:"type"`
	Title           string    `json:"title"`
	SellerID        string    `json:"sellerId"`
	CategoryID      int32     `json:"categoryId"`
	Currency        string    `json:"currency"`
	StartPrice      int64     `json:"startPrice,omitempty"`
	ReservePrice    int64     `json:"reservePrice,omitempty"`
	BuyNowPrice     int64     `json:"buyNowPrice,omitempty"`
	RejectionReason string    `json:"rejectionReason,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
	// The auction window: the seller's proposal, the confirmed one after approval.
	StartsAt time.Time `json:"startsAt,omitzero"`
	EndsAt   time.Time `json:"endsAt,omitzero"`
}

func toListingSummary(l Listing) listingSummary {
	c, p := l.Core(), l.Prices()
	return listingSummary{
		ID: c.ID, Status: c.Status, Type: string(l.Type()), Title: c.Title, SellerID: c.SellerID,
		CategoryID: c.CategoryID, Currency: string(p.Currency), StartPrice: p.Start,
		ReservePrice: p.Reserve, BuyNowPrice: p.BuyNow, RejectionReason: c.RejectionReason,
		CreatedAt: c.CreatedAt.UTC(), StartsAt: c.Schedule.StartsAt, EndsAt: c.Schedule.EndsAt,
	}
}

// PhotoResponse is one photo in API responses. Exported so the vehicle module can include
// photos in its car listing response in the same shape.
type PhotoResponse struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Position int    `json:"position"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// ToPhotoResponses converts photos for a response; never nil, so JSON gets [] not null.
func ToPhotoResponses(photos []Photo) []PhotoResponse {
	out := make([]PhotoResponse, len(photos))
	for i, p := range photos {
		out[i] = PhotoResponse{ID: p.ID, URL: p.URL, Position: p.Position, Width: p.Width, Height: p.Height}
	}
	return out
}

// identity returns the caller set by RequireAuth, or answers 401.
func identity(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	}
	return id, ok
}

// DeleteListing handles DELETE /api/listings/{listingID}: 204.
func (h *Handler) DeleteListing(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteListing(r.Context(), chi.URLParam(r, "listingID"), id.UserID); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitListing handles POST /api/listings/{listingID}/submit: 200 + the listing, now
// pending_review.
func (h *Handler) SubmitListing(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	l, err := h.svc.Submit(r.Context(), chi.URLParam(r, "listingID"), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toListingSummary(l))
}

// UploadPhoto handles POST /api/listings/{listingID}/photos, a multipart/form-data body with
// the image in the "photo" field: 201 + the photo.
func (h *Handler) UploadPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	// The server's 15 s read/write timeouts are too short for a big photo on a slow
	// connection; extend them for this request only. (Not supported by test recorders.)
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(UploadTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(UploadTimeout))

	r.Body = http.MaxBytesReader(w, r.Body, MaxPhotoBytes+(1<<20)) // + room for the multipart framing
	data, err := readPhotoPart(r)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) || len(data) > MaxPhotoBytes {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, httpx.Error{Code: "too_large", Message: "the photo must be at most 10 MB"})
		return
	}
	if err != nil {
		h.writeError(w, r, ValidationError{"photo": "send the image as multipart/form-data in a field named photo"})
		return
	}
	p, err := h.svc.AddPhoto(r.Context(), chi.URLParam(r, "listingID"), id.UserID, data)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, ToPhotoResponses([]Photo{p})[0])
}

// readPhotoPart streams the multipart body and returns the "photo" field, reading at most one
// byte over MaxPhotoBytes so the caller can tell a too-big photo without buffering all of it.
func readPhotoPart(r *http.Request) ([]byte, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			return nil, err // io.EOF: no photo field
		}
		if part.FormName() == "photo" {
			return io.ReadAll(io.LimitReader(part, MaxPhotoBytes+1))
		}
	}
}

// DeletePhoto handles DELETE /api/listings/{listingID}/photos/{photoID}: 204.
func (h *Handler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	err := h.svc.DeletePhoto(r.Context(), chi.URLParam(r, "listingID"), chi.URLParam(r, "photoID"), id.UserID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reorderRequest is the body of PUT /api/listings/{listingID}/photos/order.
type reorderRequest struct {
	PhotoIDs []string `json:"photoIds"`
}

// Validate checks the list on its own: 1 to MaxPhotos IDs, none twice. Whether they are the
// listing's photos is the service's check.
func (r reorderRequest) Validate() error {
	if n := len(r.PhotoIDs); n == 0 || n > MaxPhotos {
		return ValidationError{"photoIds": fmt.Sprintf("must list 1 to %d photos", MaxPhotos)}
	}
	seen := make(map[string]bool, len(r.PhotoIDs))
	for _, id := range r.PhotoIDs {
		if seen[id] {
			return ValidationError{"photoIds": "must not list a photo twice"}
		}
		seen[id] = true
	}
	return nil
}

// ReorderPhotos handles PUT /api/listings/{listingID}/photos/order: 200 + the photos in their
// new order.
func (h *Handler) ReorderPhotos(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	var req reorderRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := req.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	listingID := chi.URLParam(r, "listingID")
	if err := h.svc.ReorderPhotos(r.Context(), listingID, id.UserID, req.PhotoIDs); err != nil {
		h.writeError(w, r, err)
		return
	}
	photos, err := h.svc.Photos(r.Context(), listingID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Photos []PhotoResponse `json:"photos"`
	}{ToPhotoResponses(photos)})
}

// ReviewQueue handles GET /api/admin/listings?status=pending_review (the default): 200 +
// listings, oldest submission first.
func (h *Handler) ReviewQueue(w http.ResponseWriter, r *http.Request) {
	listings, err := h.svc.ReviewQueue(r.Context(), Status(r.URL.Query().Get("status")))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := make([]listingSummary, len(listings))
	for i, l := range listings {
		out[i] = toListingSummary(l)
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Listings []listingSummary `json:"listings"`
	}{out})
}

// approveRequest is the optional body of POST /api/admin/listings/{listingID}/approve: the
// auction window the admin confirms. Without a body (or with both times empty) the seller's
// proposal is kept, or the default window is used.
type approveRequest struct {
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
}

// Validate checks the window's shape: both times or neither, and 1 to 14 days long. Whether
// the start is in the future is checked by the service (Approve), against its clock.
func (r approveRequest) Validate() error {
	errs := ValidationError{}
	checkScheduleShape(Schedule{StartsAt: r.StartsAt, EndsAt: r.EndsAt}, errs)
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// Approve handles POST /api/admin/listings/{listingID}/approve: 200 + the approved listing.
func (h *Handler) Approve(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	var req approveRequest
	// An empty body is allowed: the first Decode then returns io.EOF.
	if err := httpx.DecodeJSON(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := req.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	sched := Schedule{StartsAt: req.StartsAt, EndsAt: req.EndsAt}
	l, err := h.svc.Approve(r.Context(), chi.URLParam(r, "listingID"), id.UserID, sched)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toListingSummary(l))
}

// rejectRequest is the body of POST /api/admin/listings/{listingID}/reject.
type rejectRequest struct {
	Reason string `json:"reason"`
}

// Validate checks the reason's length after trimming; the service trims it the same way.
func (r rejectRequest) Validate() error {
	if msg := checkReason(strings.TrimSpace(r.Reason)); msg != "" {
		return ValidationError{"reason": msg}
	}
	return nil
}

// Reject handles POST /api/admin/listings/{listingID}/reject: 200 + the rejected listing.
func (h *Handler) Reject(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	var req rejectRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	if err := req.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	l, err := h.svc.Reject(r.Context(), chi.URLParam(r, "listingID"), id.UserID, req.Reason)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toListingSummary(l))
}

// writeError is the one place where this module's errors become HTTP responses. Exported as
// WriteError so the vehicle handler maps catalog errors the same way.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if !WriteError(w, err) {
		h.logger.ErrorContext(r.Context(), "catalog handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	}
}

// WriteError writes the response for a known catalog error and reports whether it did;
// unknown errors are left to the caller (log + 500).
func WriteError(w http.ResponseWriter, err error) bool {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "not_found", Message: "listing not found"})
	case errors.Is(err, ErrNotEditable):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "not_editable", Message: "the listing is in review or approved and can't be changed"})
	case errors.Is(err, ErrNotPendingReview):
		httpx.WriteError(w, http.StatusConflict, httpx.Error{Code: "not_pending_review", Message: "the listing is not waiting for review"})
	case errors.Is(err, ErrVerificationRequired):
		httpx.WriteError(w, http.StatusForbidden, httpx.Error{Code: "verification_required", Message: "verify your email and phone before submitting a listing"})
	default:
		return false
	}
	return true
}
