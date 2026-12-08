package notification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"
)

// Service creates notifications from events and serves them to their users.
type Service struct {
	repo   Repository
	logger *slog.Logger
	now    func() time.Time
}

// NewService returns a service on repo. A nil logger means slog.Default().
func NewService(repo Repository, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{repo: repo, logger: logger, now: time.Now}
}

// notify stores each notification. One failing (a listing that vanished, a database error)
// doesn't stop the others; the errors are returned together for the bus to log.
func (s *Service) notify(ctx context.Context, ns []Notification) error {
	var errs []error
	for _, n := range ns {
		if n.UserID == "" {
			continue // an event without that participant (defensive: events always carry them)
		}
		n.ID = uuid.NewV7().String() // time-ordered: the list's cursor
		if _, err := s.repo.Create(ctx, n); err != nil {
			errs = append(errs, fmt.Errorf("notification: %s for user %s on auction %s: %w",
				n.Kind, n.UserID, n.AuctionID, err))
		}
	}
	return errors.Join(errs...)
}
