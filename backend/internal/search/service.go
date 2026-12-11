package search

import (
	"context"
	"strings"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
)

// Service answers searches.
type Service struct {
	repo  Repository
	store storage.Storage // turns photo keys into URLs
}

// NewService returns the search service.
func NewService(repo Repository, store storage.Storage) *Service {
	return &Service{repo: repo, store: store}
}

// PublicAuctions lists the auction pages for sitemap.xml (at most limit).
func (s *Service) PublicAuctions(ctx context.Context, limit int) ([]PublicAuction, error) {
	return s.repo.PublicAuctions(ctx, limit)
}

// Search returns one page of approved listings matching f. The tab of each listing comes from
// its auction (db/queries/search.sql); a listing approved a moment ago, whose auction isn't
// created yet, is upcoming without times.
func (s *Service) Search(ctx context.Context, f Filters) (Results, error) {
	res := Results{Cards: []Card{}, Page: f.Page, PageSize: f.PageSize}
	cards, total, err := s.repo.Search(ctx, f)
	if err != nil {
		return Results{}, err
	}
	for i := range cards {
		if cards[i].PhotoKey != "" {
			cards[i].PhotoURL = s.store.URL(cards[i].PhotoKey)
		}
	}
	res.Cards, res.Total = cards, total
	return res, nil
}

// Auction returns the public view of one auction: photo URLs filled and the VIN masked.
func (s *Service) Auction(ctx context.Context, auctionID string) (AuctionView, error) {
	v, err := s.repo.Auction(ctx, auctionID)
	if err != nil {
		return AuctionView{}, err
	}
	for i := range v.Photos {
		v.Photos[i].URL = s.store.URL(v.Photos[i].Key)
	}
	v.Car.VIN = MaskVIN(v.Car.VIN)
	return v, nil
}

// MyBids is My activity → My bids, with photo URLs.
func (s *Service) MyBids(ctx context.Context, userID string) ([]MyBid, error) {
	bids, err := s.repo.MyBids(ctx, userID)
	for i := range bids {
		bids[i].PhotoURL = s.url(bids[i].PhotoKey)
	}
	return bids, err
}

// MyCars is My activity → My cars, with photo URLs.
func (s *Service) MyCars(ctx context.Context, sellerID string) ([]MyCar, error) {
	cars, err := s.repo.MyCars(ctx, sellerID)
	for i := range cars {
		cars[i].PhotoURL = s.url(cars[i].PhotoKey)
	}
	return cars, err
}

func (s *Service) url(key string) string {
	if key == "" {
		return ""
	}
	return s.store.URL(key)
}

// MaskVIN keeps the first 11 characters of a VIN (manufacturer, model, year, plant) and hides
// the 6-digit serial number: enough to check the car, not enough to copy its identity.
func MaskVIN(vin string) string {
	if len(vin) <= 11 {
		return vin
	}
	return vin[:11] + strings.Repeat("•", len(vin)-11)
}
