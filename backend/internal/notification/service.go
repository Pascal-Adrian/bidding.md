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

// Page sizes for List.
const (
	DefaultPageSize = 20
	MaxPageSize     = 50
)

// ListQuery asks for one page of the caller's notifications: up to Limit (0 = DefaultPageSize),
// older than the notification Before (empty = from the newest).
type ListQuery struct {
	Before string
	Limit  int
}

// ValidationError maps a field to what is wrong with it.
type ValidationError map[string]string

func (e ValidationError) Error() string { return "notification: invalid request" }

func (q ListQuery) Validate() error {
	errs := ValidationError{}
	if q.Limit < 0 || q.Limit > MaxPageSize {
		errs["limit"] = fmt.Sprintf("must be between 1 and %d", MaxPageSize)
	}
	if q.Before != "" {
		if _, err := uuid.Parse(q.Before); err != nil {
			errs["before"] = "must be a notification id"
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// Page is one page of notifications, newest first. NextBefore is the cursor for the next
// (older) page, empty on the last one. UnreadCount counts all the user's unread notifications.
type Page struct {
	Notifications []Notification
	UnreadCount   int
	NextBefore    string
}

// List returns a page of userID's notifications. Errors: ValidationError.
func (s *Service) List(ctx context.Context, userID string, q ListQuery) (Page, error) {
	if err := q.Validate(); err != nil {
		return Page{}, err
	}
	limit := q.Limit
	if limit == 0 {
		limit = DefaultPageSize
	}
	// One extra row tells whether an older page exists, without counting.
	ns, err := s.repo.List(ctx, userID, q.Before, limit+1)
	if err != nil {
		return Page{}, err
	}
	var p Page
	if len(ns) > limit {
		ns = ns[:limit]
		p.NextBefore = ns[limit-1].ID
	}
	p.Notifications = ns
	if p.UnreadCount, err = s.repo.CountUnread(ctx, userID); err != nil {
		return Page{}, err
	}
	return p, nil
}

// MarkRead marks one of userID's notifications read; reading it again changes nothing.
// Errors: ErrNotFound (no such notification, or someone else's).
func (s *Service) MarkRead(ctx context.Context, userID, id string) error {
	return s.repo.MarkRead(ctx, userID, id, s.now())
}

// MarkAllRead marks every unread notification of userID read.
func (s *Service) MarkAllRead(ctx context.Context, userID string) error {
	_, err := s.repo.MarkAllRead(ctx, userID, s.now())
	return err
}
