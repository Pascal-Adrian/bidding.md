package search

import (
	"context"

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

// Search returns one page of approved listings matching f.
//
// Until the auction module exists, no listing has started: every approved listing is
// upcoming, the live, ending_today and results tabs are empty, and ending_soonest orders by
// approval time (approved first, auctioned first). The filters, the API and the response are
// already final; only these rules change when auctions arrive.
func (s *Service) Search(ctx context.Context, f Filters) (Results, error) {
	res := Results{Cards: []Card{}, Page: f.Page, PageSize: f.PageSize}
	switch f.Status {
	case StatusLive, StatusEndingToday, StatusResults:
		return res, nil // no auctions yet
	}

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
