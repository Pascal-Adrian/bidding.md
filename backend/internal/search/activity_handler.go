package search

import (
	"net/http"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// My activity (RequireAuth): GET /api/me/bids and GET /api/me/cars. The Watching tab is
// Handler.Watchlist.

type myBidResponse struct {
	AuctionID  string    `json:"auctionId"`
	ListingID  string    `json:"listingId"`
	Title      string    `json:"title"`
	Highlights string    `json:"highlights"`
	PhotoURL   *string   `json:"photoUrl"`
	State      string    `json:"state"`
	Status     BidStatus `json:"status"`
	StartsAt   time.Time `json:"startsAt"`
	EndsAt     time.Time `json:"endsAt"`
	Currency   string    `json:"currency"`
	MyBid      int64     `json:"myBid"`
	HighBid    int64     `json:"highBid"`
	Price      *int64    `json:"price"` // the agreed price once won; null before
	LastBidAt  time.Time `json:"lastBidAt"`
}

// MyBids handles GET /api/me/bids: 200 + {"bids": […]}.
func (h *Handler) MyBids(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return
	}
	bids, err := h.svc.MyBids(r.Context(), id.UserID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := make([]myBidResponse, len(bids))
	for i, b := range bids {
		out[i] = myBidResponse{
			AuctionID: b.AuctionID, ListingID: b.ListingID, Title: b.Title, Highlights: b.Highlights,
			PhotoURL: nullable(b.PhotoURL), State: b.State, Status: b.Status,
			StartsAt: b.StartsAt.UTC(), EndsAt: b.EndsAt.UTC(), Currency: b.Currency,
			MyBid: b.MyBid, HighBid: b.HighBid, LastBidAt: b.LastBidAt.UTC(),
		}
		if b.Price > 0 {
			out[i].Price = &b.Price
		}
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Bids []myBidResponse `json:"bids"`
	}{out})
}

type myCarResponse struct {
	ListingID       string     `json:"listingId"`
	AuctionID       *string    `json:"auctionId"`
	Title           string     `json:"title"`
	Highlights      string     `json:"highlights"`
	PhotoURL        *string    `json:"photoUrl"`
	Status          CarStatus  `json:"status"`
	AuctionState    *string    `json:"auctionState"`
	RejectionReason string     `json:"rejectionReason,omitempty"`
	StartsAt        *time.Time `json:"startsAt"`
	EndsAt          *time.Time `json:"endsAt"`
	Currency        string     `json:"currency"`
	StartPrice      int64      `json:"startPrice"`
	HighBid         *int64     `json:"highBid"` // null without a standing bid
	BidCount        int        `json:"bidCount"`
	Price           *int64     `json:"price"` // the agreed price in a deal or once sold
	CreatedAt       time.Time  `json:"createdAt"`
}

// MyCars handles GET /api/me/cars: 200 + {"cars": […]}.
func (h *Handler) MyCars(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, auth.ErrUnauthorized)
		return
	}
	cars, err := h.svc.MyCars(r.Context(), id.UserID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := make([]myCarResponse, len(cars))
	for i, c := range cars {
		out[i] = myCarResponse{
			ListingID: c.ListingID, AuctionID: nullable(c.AuctionID), Title: c.Title, Highlights: c.Highlights,
			PhotoURL: nullable(c.PhotoURL), Status: c.Status, AuctionState: nullable(c.AuctionState),
			RejectionReason: c.RejectionReason, StartsAt: c.StartsAt, EndsAt: c.EndsAt,
			Currency: c.Currency, StartPrice: c.StartPrice, BidCount: c.BidCount, CreatedAt: c.CreatedAt.UTC(),
		}
		if c.HighBid > 0 {
			out[i].HighBid = &c.HighBid
		}
		if c.Price > 0 {
			out[i].Price = &c.Price
		}
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Cars []myCarResponse `json:"cars"`
	}{out})
}

// nullable is nil for "", so JSON gets null instead of an empty string.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
