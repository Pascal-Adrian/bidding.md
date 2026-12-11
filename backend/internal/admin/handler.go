package admin

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// Handler serves /api/admin/* for the admin module (RequireRole admin in routes.go).
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// JSON shapes. Optional times are pointers, sent as null.

type queueItemResponse struct {
	ListingID     string          `json:"listingId"`
	Title         string          `json:"title"`
	Description   string          `json:"description"`
	Currency      string          `json:"currency"`
	StartPrice    int64           `json:"startPrice"`
	Reserve       int64           `json:"reserve"` // 0 = no reserve
	BuyNow        int64           `json:"buyNow"`  // 0 = none
	StartPriceEUR int64           `json:"startPriceEur"`
	SubmittedAt   time.Time       `json:"submittedAt"`
	Resubmitted   bool            `json:"resubmitted"`
	StartsAt      *time.Time      `json:"startsAt"` // the seller's proposal; null = the default window
	EndsAt        *time.Time      `json:"endsAt"`
	Car           carResponse     `json:"car"`
	Seller        sellerResponse  `json:"seller"`
	Photos        []string        `json:"photos"`
	Checks        []checkResponse `json:"checks"`
}

type carResponse struct {
	Make       string `json:"make"`
	Model      string `json:"model"`
	Year       int    `json:"year"`
	MileageKm  int    `json:"mileageKm"`
	Fuel       string `json:"fuel"`
	Gearbox    string `json:"gearbox"`
	Drivetrain string `json:"drivetrain"`
	Body       string `json:"body"`
	EngineCC   int    `json:"engineCc"`
	PowerHP    int    `json:"powerHp"`
	Color      string `json:"color"`
	VIN        string `json:"vin"`
	Region     string `json:"region"`
	Sector     string `json:"sector"`
	Highlights string `json:"highlights"`
}

type sellerResponse struct {
	ID    string    `json:"id"`
	Email string    `json:"email"`
	Name  string    `json:"name"`
	Since time.Time `json:"since"`
	Sales int       `json:"sales"`
}

type checkResponse struct {
	Name CheckName `json:"name"`
	OK   bool      `json:"ok"`
}

type dealResponse struct {
	ThreadID     string        `json:"threadId"`
	AuctionID    string        `json:"auctionId"`
	ListingID    string        `json:"listingId"`
	Title        string        `json:"title"`
	Currency     string        `json:"currency"`
	AuctionState string        `json:"auctionState"`
	EndedAt      time.Time     `json:"endedAt"`
	Price        int64         `json:"price"`
	HasReserve   bool          `json:"hasReserve"`
	ReserveMet   bool          `json:"reserveMet"`
	Buyer        partyResponse `json:"buyer"`
	Seller       partyResponse `json:"seller"`
	OrderStatus  string        `json:"orderStatus"` // "" = no order yet
	DeadlineAt   *time.Time    `json:"deadlineAt"`
	OpenedAt     time.Time     `json:"openedAt"`
	OverdueAt    *time.Time    `json:"overdueAt"`
	Reports      int           `json:"reports"`
	Status       DealStatus    `json:"status"`
}

type partyResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
	Steps int    `json:"steps"`
}

type reportResponse struct {
	MessageID    string    `json:"messageId"`
	ReporterID   string    `json:"reporterId"`
	ReporterRole string    `json:"reporterRole"`
	Reason       string    `json:"reason"`
	ReportedAt   time.Time `json:"reportedAt"`
}

type userResponse struct {
	ID             string     `json:"id"`
	Email          string     `json:"email"`
	Name           string     `json:"name"`
	Role           string     `json:"role"`
	CreatedAt      time.Time  `json:"createdAt"`
	EmailVerified  bool       `json:"emailVerified"`
	PhoneVerified  bool       `json:"phoneVerified"`
	Suspended      bool       `json:"suspended"`
	SuspendedUntil *time.Time `json:"suspendedUntil"` // null unless suspended now
	Purchases      int        `json:"purchases"`
	Sales          int        `json:"sales"`
	BackedOut      int        `json:"backedOut"`
}

type eventResponse struct {
	ID       int64           `json:"id"`
	Name     string          `json:"name"`
	Payload  json.RawMessage `json:"payload"`
	LoggedAt time.Time       `json:"loggedAt"`
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// ReviewQueue handles GET /api/admin/review-queue.
func (h *Handler) ReviewQueue(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ReviewQueue(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := make([]queueItemResponse, len(items))
	for i, q := range items {
		c := q.Car
		checks := make([]checkResponse, len(q.Checks))
		for j, ch := range q.Checks {
			checks[j] = checkResponse(ch)
		}
		out[i] = queueItemResponse{
			ListingID: q.ListingID, Title: q.Title, Description: q.Description, Currency: q.Currency,
			StartPrice: q.StartPrice, Reserve: q.Reserve, BuyNow: q.BuyNow, StartPriceEUR: q.StartPriceEUR,
			SubmittedAt: q.SubmittedAt, Resubmitted: q.Resubmitted(),
			StartsAt: optionalTime(q.StartsAt), EndsAt: optionalTime(q.EndsAt),
			Car: carResponse{Make: c.Make, Model: c.Model, Year: c.Year, MileageKm: c.MileageKm,
				Fuel: c.Fuel, Gearbox: c.Gearbox, Drivetrain: c.Drivetrain, Body: c.Body,
				EngineCC: c.EngineCC, PowerHP: c.PowerHP, Color: c.Color, VIN: c.VIN,
				Region: c.Region, Sector: c.Sector, Highlights: c.Highlights},
			Seller: sellerResponse(q.Seller), Photos: q.Photos, Checks: checks,
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"listings": out})
}

// Deals handles GET /api/admin/deals.
func (h *Handler) Deals(w http.ResponseWriter, r *http.Request) {
	deals, err := h.svc.Deals(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := make([]dealResponse, len(deals))
	for i, d := range deals {
		out[i] = dealResponse{
			ThreadID: d.ThreadID, AuctionID: d.AuctionID, ListingID: d.ListingID, Title: d.Title,
			Currency: d.Currency, AuctionState: d.AuctionState, EndedAt: d.EndedAt, Price: d.Price,
			HasReserve: d.HasReserve, ReserveMet: d.ReserveMet,
			Buyer: partyResponse(d.Buyer), Seller: partyResponse(d.Seller),
			OrderStatus: d.OrderStatus, DeadlineAt: optionalTime(d.DeadlineAt), OpenedAt: d.OpenedAt,
			OverdueAt: optionalTime(d.OverdueAt), Reports: d.Reports, Status: d.Status,
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deals": out})
}

// DealReports handles GET /api/admin/deals/{threadID}/reports.
func (h *Handler) DealReports(w http.ResponseWriter, r *http.Request) {
	reports, err := h.svc.DealReports(r.Context(), chi.URLParam(r, "threadID"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := make([]reportResponse, len(reports))
	for i, rep := range reports {
		out[i] = reportResponse(rep)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"reports": out})
}

// Users handles GET /api/admin/users?q=&page=&pageSize=.
func (h *Handler) Users(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, okPage := intParam(q.Get("page"))
	size, okSize := intParam(q.Get("pageSize"))
	if !okPage || !okSize {
		h.writeError(w, r, ValidationError{"page": "page and pageSize must be whole numbers"})
		return
	}
	f := UserFilter{Query: q.Get("q"), Page: page, PageSize: size}
	users, total, err := h.svc.Users(r.Context(), f)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	now := time.Now()
	out := make([]userResponse, len(users))
	for i, u := range users {
		out[i] = userResponse{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role, CreatedAt: u.CreatedAt,
			EmailVerified: u.EmailVerified, PhoneVerified: u.PhoneVerified, Suspended: u.Suspended(now),
			Purchases: u.Purchases, Sales: u.Sales, BackedOut: u.BackedOut}
		if u.Suspended(now) {
			out[i].SuspendedUntil = &u.SuspendedUntil
		}
	}
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = DefaultUserPageSize
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": out, "total": total, "page": page, "pageSize": size})
}

type suspendRequest struct {
	Days int    `json:"days"`
	Note string `json:"note"`
}

// Suspend handles POST /api/admin/users/{userID}/suspend: 204.
func (h *Handler) Suspend(w http.ResponseWriter, r *http.Request) {
	id, ok := moderator(w, r)
	if !ok {
		return
	}
	var req suspendRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.ErrBadJSON)
		return
	}
	err := h.svc.Suspend(r.Context(), id.UserID, chi.URLParam(r, "userID"), SuspendRequest(req))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Reactivate handles POST /api/admin/users/{userID}/reactivate: 204.
func (h *Handler) Reactivate(w http.ResponseWriter, r *http.Request) {
	id, ok := moderator(w, r)
	if !ok {
		return
	}
	if err := h.svc.Reactivate(r.Context(), id.UserID, chi.URLParam(r, "userID")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Events handles GET /api/admin/events?before=&limit=: newest first; nextBefore is the cursor
// for the next (older) page, null on the last one.
func (h *Handler) Events(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, okBefore := int64Param(q.Get("before"))
	limit, okLimit := intParam(q.Get("limit"))
	if !okBefore || !okLimit {
		h.writeError(w, r, ValidationError{"before": "before and limit must be whole numbers"})
		return
	}
	events, err := h.svc.Events(r.Context(), before, limit)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if limit == 0 {
		limit = DefaultEventPageSize
	}
	out := make([]eventResponse, len(events))
	for i, e := range events {
		out[i] = eventResponse(e)
	}
	var next *int64
	if len(events) == limit {
		next = &events[len(events)-1].ID
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"events": out, "nextBefore": next})
}

// intParam parses an optional whole number; "" is 0.
func intParam(s string) (int, bool) {
	n, ok := int64Param(s)
	return int(n), ok && n == int64(int32(n))
}

func int64Param(s string) (int64, bool) {
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// moderator returns the caller set by RequireAuth, or answers 401.
func moderator(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
	}
	return id, ok
}

// writeError is the one place where admin errors become HTTP responses.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "validation_failed", Message: "some fields are invalid", Fields: verr})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "not_found", Message: "not found"})
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{Code: "request_refused",
			Message: strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")})
	default:
		h.logger.ErrorContext(r.Context(), "admin handler", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
	}
}
