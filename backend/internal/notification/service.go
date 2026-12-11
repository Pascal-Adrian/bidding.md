package notification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"uuid"
)

// Service creates notifications from events and serves them to their users.
type Service struct {
	repo   Repository
	logger *slog.Logger
	now    func() time.Time

	inFlight chan struct{}  // semaphore: one slot per event being stored (maxInFlight)
	storing  sync.WaitGroup // the goroutines storing events, for Wait
}

// NewService returns a service on repo. A nil logger means slog.Default().
func NewService(repo Repository, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{repo: repo, logger: logger, now: time.Now, inFlight: make(chan struct{}, maxInFlight)}
}

// maxInFlight bounds the events stored at the same time. When that many are stuck (the
// database is down), handle waits for a slot and the bus queues behind it: back-pressure
// only during an outage, when bids can't be placed anyway.
const maxInFlight = 32

// handle stores an event's notifications in the background, so the bus goroutine never waits
// on the database (a slow insert, or its retries, would fill the bus queue and make Publish
// wait). The IDs are set here, in event order: they are the list's cursor.
func (s *Service) handle(ctx context.Context, ns []Notification) {
	if len(ns) == 0 {
		return
	}
	for i := range ns {
		ns[i].ID = uuid.NewV7().String() // time-ordered: the list's cursor
	}
	s.inFlight <- struct{}{}
	s.storing.Add(1)
	go func() {
		defer s.storing.Done()
		defer func() { <-s.inFlight }()
		defer func() { // like the bus: a bug in one event mustn't kill the process
			if r := recover(); r != nil {
				s.logger.ErrorContext(ctx, "notification: storing panicked", "panic", r)
			}
		}()
		if err := s.notify(ctx, ns); err != nil {
			s.logger.ErrorContext(ctx, "notification: not stored", "err", err)
		}
	}()
}

// Wait blocks until every notification handed to the background is stored (or has failed),
// or until ctx ends. Call it on shutdown after the bus has drained, before the pool closes.
func (s *Service) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.storing.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("notification: waiting for stores in flight: %w", ctx.Err())
	}
}

// notify stores each notification (ID already set). One failing (a listing that vanished, a
// database error) doesn't stop the others; the errors are returned together.
func (s *Service) notify(ctx context.Context, ns []Notification) error {
	var errs []error
	for _, n := range ns {
		if n.UserID == "" {
			continue // an event without that participant (defensive: events always carry them)
		}
		if !s.wanted(ctx, n) {
			continue
		}
		if err := s.create(ctx, n); err != nil {
			errs = append(errs, fmt.Errorf("notification: %s for user %s on auction %s: %w",
				n.Kind, n.UserID, n.AuctionID, err))
		}
	}
	return errors.Join(errs...)
}

// wanted checks the recipient's switches. If they can't be read (database error), the
// notification is stored anyway: one unwanted message is better than a lost one.
func (s *Service) wanted(ctx context.Context, n Notification) bool {
	p, err := s.repo.Prefs(ctx, n.UserID)
	if errors.Is(err, ErrNotFound) {
		return false // no such user
	}
	if err != nil {
		s.logger.WarnContext(ctx, "notification: switches not read, storing anyway", "user", n.UserID, "err", err)
		return true
	}
	return p.Wants(n)
}

// createTimeout bounds storing one notification, retries included. Each recipient gets its
// own, so a first recipient's retries can't use up the second's time.
var createTimeout = 10 * time.Second // a var so tests can shorten it

// createBackoff is the wait before each retry of a failed Create. The bus delivers an event
// once, so a short database outage (failover, pool exhausted) would otherwise lose the
// notification for good. createTimeout bounds the whole loop.
var createBackoff = []time.Duration{200 * time.Millisecond, time.Second, 3 * time.Second}

// create stores n, retrying errors that may be temporary. ErrNotFound (the listing is gone)
// won't change on a retry. Every attempt uses the same ID, so an insert that succeeded but
// reported an error (connection lost after the commit) isn't stored twice: its retry gets
// ErrAlreadyStored, which means success.
func (s *Service) create(ctx context.Context, n Notification) error {
	ctx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()
	_, err := s.repo.Create(ctx, n)
	for _, wait := range createBackoff {
		if errors.Is(err, ErrAlreadyStored) {
			return nil
		}
		if err == nil || errors.Is(err, ErrNotFound) {
			return err
		}
		s.logger.WarnContext(ctx, "notification: create failed, retrying",
			"kind", n.Kind, "user", n.UserID, "auction", n.AuctionID, "retry_in", wait, "err", err)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return fmt.Errorf("%w (gave up retrying: %w)", err, ctx.Err())
		}
		_, err = s.repo.Create(ctx, n)
	}
	if errors.Is(err, ErrAlreadyStored) {
		return nil
	}
	return err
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
