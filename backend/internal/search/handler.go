package search

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// Handler serves GET /api/search.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler returns the search HTTP handler.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// cardResponse is one result in the JSON response. Nullable fields are pointers so they are
// sent as null, not left out.
type cardResponse struct {
	ID         string     `json:"id"`
	Type       string     `json:"type"`
	Title      string     `json:"title"`
	Highlights string     `json:"highlights"`
	Region     string     `json:"region"`
	Sector     string     `json:"sector"`
	PhotoURL   *string    `json:"photoUrl"`
	Status     Status     `json:"status"`
	StartsAt   *time.Time `json:"startsAt"`
	EndsAt     *time.Time `json:"endsAt"`
	Price      int64      `json:"price"`
	Currency   string     `json:"currency"`
	PriceEUR   int64      `json:"priceEur"`
	PriceIsBid bool       `json:"priceIsBid"`
	NoReserve  bool       `json:"noReserve"`
}

type searchResponse struct {
	Items    []cardResponse `json:"items"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
	Total    int            `json:"total"`
}

// Search handles GET /api/search: public, filters in the query string (see ParseFilters).
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	f, err := ParseFilters(r.URL.Query())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	res, err := h.svc.Search(r.Context(), f)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	items := make([]cardResponse, len(res.Cards))
	for i, c := range res.Cards {
		items[i] = cardResponse{
			ID: c.ID, Type: c.Type, Title: c.Title, Highlights: c.Highlights,
			Region: c.Region, Sector: c.Sector, Status: c.Status,
			StartsAt: c.StartsAt, EndsAt: c.EndsAt,
			Price: c.Price, Currency: c.Currency, PriceEUR: c.PriceEUR,
			PriceIsBid: c.PriceIsBid, NoReserve: c.NoReserve,
		}
		if c.PhotoURL != "" {
			items[i].PhotoURL = &c.PhotoURL
		}
	}
	httpx.WriteJSON(w, http.StatusOK, searchResponse{Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total})
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	if errors.As(err, &verr) {
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.Error{
			Code: "validation_failed", Message: "some filters are invalid", Fields: verr,
		})
		return
	}
	h.logger.ErrorContext(r.Context(), "search failed", "err", err)
	httpx.WriteError(w, http.StatusInternalServerError, httpx.Error{Code: "internal", Message: "something went wrong"})
}
