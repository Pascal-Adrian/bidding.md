package catalog

import (
	"context"
	"fmt"
)

// Service is the catalog's business logic.
type Service struct {
	repo Repository
}

// NewService returns a catalog service backed by repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Categories returns the whole category tree as its root Group (see BuildTree).
// The table is a few rows read with one indexed query, so it is loaded per call, not cached.
func (s *Service) Categories(ctx context.Context) (*Group, error) {
	records, err := s.repo.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	root, err := BuildTree(records)
	if err != nil {
		return nil, fmt.Errorf("catalog: categories: %w", err)
	}
	return root, nil
}
