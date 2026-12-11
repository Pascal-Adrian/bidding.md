package search

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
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
	AuctionID  *string    `json:"auctionId"` // null until the auction exists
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
	Watched    bool       `json:"watched"` // on the caller's watchlist; false when logged out
}

type searchResponse struct {
	Items    []cardResponse `json:"items"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
	Total    int            `json:"total"`
}

// Search handles GET /api/search: public (OptionalAuth), filters in the query string (see
// ParseFilters). A logged-in caller also learns which cards are on their watchlist.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	h.search(w, r, false)
}

// Watchlist handles GET /api/me/watchlist (RequireAuth): the caller's watched auctions as
// search cards, with the same paging and filters as GET /api/search.
func (h *Handler) Watchlist(w http.ResponseWriter, r *http.Request) {
	h.search(w, r, true)
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request, watchedOnly bool) {
	f, err := ParseFilters(r.URL.Query())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if id, ok := auth.FromContext(r.Context()); ok {
		f.ViewerID = id.UserID
	}
	if watchedOnly {
		if f.ViewerID == "" {
			httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
			return
		}
		f.WatchedOnly = true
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
			PriceIsBid: c.PriceIsBid, NoReserve: c.NoReserve, Watched: c.Watched,
		}
		if c.PhotoURL != "" {
			items[i].PhotoURL = &c.PhotoURL
		}
		if c.AuctionID != "" {
			items[i].AuctionID = &c.AuctionID
		}
	}
	httpx.WriteJSON(w, http.StatusOK, searchResponse{Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total})
}

// auctionResponse is the public auction page (GET /api/auctions/{auctionID}).
type auctionResponse struct {
	ID          string          `json:"id"`
	ListingID   string          `json:"listingId"`
	Phase       Phase           `json:"phase"`
	StartsAt    time.Time       `json:"startsAt"`
	EndsAt      time.Time       `json:"endsAt"`
	Type        string          `json:"type"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Currency    string          `json:"currency"`
	StartPrice  int64           `json:"startPrice"`
	BuyNowPrice *int64          `json:"buyNowPrice"` // null without a buy-now price
	Car         carResponse     `json:"car"`
	Photos      []photoResponse `json:"photos"`
	Seller      sellerResponse  `json:"seller"`
	HighBid     *int64          `json:"highBid"` // null without a standing bid
	NoReserve   bool            `json:"noReserve"`
	ReserveMet  bool            `json:"reserveMet"` // false when there is no reserve
	BidCount    int             `json:"bidCount"`
	BidderCount int             `json:"bidderCount"`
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
	Steering   string `json:"steering"`
	VIN        string `json:"vin"` // masked
	Region     string `json:"region"`
	Sector     string `json:"sector"`
	Highlights string `json:"highlights"`
}

type photoResponse struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type sellerResponse struct {
	EmailVerified bool      `json:"emailVerified"`
	PhoneVerified bool      `json:"phoneVerified"`
	MemberSince   time.Time `json:"memberSince"`
}

// Auction handles GET /api/auctions/{auctionID}: public, 404 auction_not_found for an unknown
// or cancelled auction.
func (h *Handler) Auction(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Auction(r.Context(), chi.URLParam(r, "auctionID"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	resp := auctionResponse{
		ID: v.ID, ListingID: v.ListingID, Phase: v.Phase, StartsAt: v.StartsAt, EndsAt: v.EndsAt,
		Type: v.Type, Title: v.Title, Description: v.Description, Currency: v.Currency,
		StartPrice: v.StartPrice, NoReserve: !v.HasReserve, ReserveMet: v.ReserveMet,
		BidCount: v.BidCount, BidderCount: v.BidderCount,
		Car: carResponse{
			Make: v.Car.Make, Model: v.Car.Model, Year: v.Car.Year, MileageKm: v.Car.MileageKm,
			Fuel: v.Car.Fuel, Gearbox: v.Car.Gearbox, Drivetrain: v.Car.Drivetrain, Body: v.Car.Body,
			EngineCC: v.Car.EngineCC, PowerHP: v.Car.PowerHP, Color: v.Car.Color, Steering: v.Car.Steering,
			VIN: v.Car.VIN, Region: v.Car.Region, Sector: v.Car.Sector, Highlights: v.Car.Highlights,
		},
		Photos: make([]photoResponse, len(v.Photos)),
		Seller: sellerResponse{EmailVerified: v.Seller.EmailVerified, PhoneVerified: v.Seller.PhoneVerified,
			MemberSince: v.Seller.Since},
	}
	for i, p := range v.Photos {
		resp.Photos[i] = photoResponse{URL: p.URL, Width: p.Width, Height: p.Height}
	}
	if v.BuyNowPrice > 0 {
		resp.BuyNowPrice = &v.BuyNowPrice
	}
	if v.HighBid > 0 {
		resp.HighBid = &v.HighBid
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, httpx.Error{Code: "auction_not_found", Message: "auction not found"})
		return
	}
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
