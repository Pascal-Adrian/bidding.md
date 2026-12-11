package admin

import (
	"context"
	"fmt"
	"log/slog"
	"math/bits"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
)

// Service is the admin module's logic: it shapes the read side for the screens and runs the
// two account actions.
type Service struct {
	repo        Repository
	accounts    Accounts
	store       storage.Storage // photo URLs
	bus         eventbus.Publisher
	logger      *slog.Logger
	now         func() time.Time // time.Now; tests replace it
	retryPauses []time.Duration  // event log writes; tests shorten them
}

func NewService(repo Repository, accounts Accounts, store storage.Storage, bus eventbus.Publisher, logger *slog.Logger) *Service {
	return &Service{repo: repo, accounts: accounts, store: store, bus: bus, logger: logger,
		now: time.Now, retryPauses: eventbus.DefaultRetryPauses}
}

// ReviewQueue returns the listings waiting for review with their photo URLs and the
// automated checks.
func (s *Service) ReviewQueue(ctx context.Context) ([]QueueItem, error) {
	items, err := s.repo.ReviewQueue(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for i := range items {
		for j, key := range items[i].Photos {
			items[i].Photos[j] = s.store.URL(key)
		}
		items[i].Checks = ReviewChecks(items[i], now)
	}
	return items, nil
}

// Deals returns the finished-auction deals with their status chip.
func (s *Service) Deals(ctx context.Context) ([]Deal, error) {
	deals, err := s.repo.Deals(ctx)
	if err != nil {
		return nil, err
	}
	for i := range deals {
		deals[i].Status = dealStatus(deals[i])
	}
	return deals, nil
}

// dealStatus picks the deal's chip. A buyer who backed out waits for a moderator (second chance
// or close) even though their thread is already closed: the auction keeps them as its buyer
// until then. Otherwise a finished deal is resolved whatever happened before; an open one shows
// what needs a moderator first (a report, then a missed deadline).
func dealStatus(d Deal) DealStatus {
	switch {
	case d.AuctionState == "buyer_backed_out" && d.CurrentBuyer:
		return DealBackedOut
	case !d.ClosedAt.IsZero() || !d.CurrentBuyer:
		return DealResolved
	case d.AuctionState == "sold" || d.AuctionState == "unsold" || d.AuctionState == "relisted":
		return DealResolved
	case d.Reports > 0:
		return DealReported
	case !d.OverdueAt.IsZero():
		return DealOverdue
	case d.AuctionState == "negotiation" || d.AuctionState == "second_chance_offer":
		return DealNegotiation
	default:
		return DealInProgress
	}
}

// StepsDone counts a party's checklist progress: the steps set in the order's bit mask (step n
// = bit n-1) plus one for the confirmation.
func StepsDone(mask int16, confirmed bool) int {
	n := bits.OnesCount16(uint16(mask))
	if confirmed {
		n++
	}
	return n
}

// DealReports returns the reports on a thread's messages.
func (s *Service) DealReports(ctx context.Context, threadID string) ([]Report, error) {
	return s.repo.DealReports(ctx, threadID)
}

// Users returns one page of the users list. The query is trimmed and lower-cased.
func (s *Service) Users(ctx context.Context, f UserFilter) ([]User, int, error) {
	f.Query = strings.ToLower(strings.TrimSpace(f.Query))
	errs := ValidationError{}
	if utf8.RuneCountInString(f.Query) > MaxUserQueryRunes {
		errs["q"] = fmt.Sprintf("must be at most %d characters", MaxUserQueryRunes)
	}
	if f.Page == 0 {
		f.Page = 1
	}
	if f.PageSize == 0 {
		f.PageSize = DefaultUserPageSize
	}
	if f.Page < 1 || f.Page > 1000 {
		errs["page"] = "must be 1 to 1000"
	}
	if f.PageSize < 1 || f.PageSize > MaxUserPageSize {
		errs["pageSize"] = fmt.Sprintf("must be 1 to %d", MaxUserPageSize)
	}
	if len(errs) > 0 {
		return nil, 0, errs
	}
	return s.repo.Users(ctx, f)
}

// SuspendRequest is a moderator's suspension from the users list.
type SuspendRequest struct {
	Days int    // MinSuspendDays–MaxSuspendDays
	Note string // optional: why, for the event log
}

// Validate checks the length and the note.
func (r SuspendRequest) Validate() error {
	errs := ValidationError{}
	if r.Days < MinSuspendDays || r.Days > MaxSuspendDays {
		errs["days"] = fmt.Sprintf("must be %d to %d", MinSuspendDays, MaxSuspendDays)
	}
	if utf8.RuneCountInString(strings.TrimSpace(r.Note)) > MaxNoteRunes {
		errs["note"] = fmt.Sprintf("must be at most %d characters", MaxNoteRunes)
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// Suspend suspends userID for req.Days and ends all of their sessions (Accounts), then
// publishes UserSuspended. Moderators can't suspend themselves or another admin. A running
// suspension that ends later is kept (the user module never shortens one).
func (s *Service) Suspend(ctx context.Context, moderatorID, userID string, req SuspendRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	if err := s.checkTarget(ctx, moderatorID, userID); err != nil {
		return err
	}
	now := s.now().UTC()
	until := now.Add(time.Duration(req.Days) * 24 * time.Hour)
	if err := s.accounts.Suspend(ctx, userID, until); err != nil {
		return err
	}
	s.publish(ctx, UserSuspended{UserID: userID, ModeratorID: moderatorID, Until: until,
		Note: strings.TrimSpace(req.Note), At: now})
	return nil
}

// Reactivate ends userID's suspension and publishes UserReactivated.
func (s *Service) Reactivate(ctx context.Context, moderatorID, userID string) error {
	if err := s.checkTarget(ctx, moderatorID, userID); err != nil {
		return err
	}
	if err := s.accounts.Reactivate(ctx, userID); err != nil {
		return err
	}
	s.publish(ctx, UserReactivated{UserID: userID, ModeratorID: moderatorID, At: s.now().UTC()})
	return nil
}

// checkTarget refuses an account action on the moderator themselves or on another admin, and
// returns ErrNotFound for an unknown or deleted account.
func (s *Service) checkTarget(ctx context.Context, moderatorID, userID string) error {
	if userID == moderatorID {
		return fmt.Errorf("%w: you can't suspend or reactivate your own account", ErrInvalid)
	}
	role, err := s.repo.UserRole(ctx, userID)
	if err != nil {
		return err
	}
	if role == "admin" {
		return fmt.Errorf("%w: admins can't be suspended or reactivated here", ErrInvalid)
	}
	return nil
}

// Events returns a page of the event log, newest first, before the event with ID before (0 =
// from the newest). limit 0 = DefaultEventPageSize.
func (s *Service) Events(ctx context.Context, before int64, limit int) ([]LoggedEvent, error) {
	if limit == 0 {
		limit = DefaultEventPageSize
	}
	errs := ValidationError{}
	if before < 0 {
		errs["before"] = "must be an event ID"
	}
	if limit < 1 || limit > MaxEventPageSize {
		errs["limit"] = fmt.Sprintf("must be 1 to %d", MaxEventPageSize)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return s.repo.Events(ctx, before, limit)
}

// publish sends an event after the change took effect. A failure is logged, not returned:
// the suspension stands either way.
func (s *Service) publish(ctx context.Context, e eventbus.Event) {
	if err := s.bus.Publish(ctx, e); err != nil {
		s.logger.ErrorContext(ctx, "admin: publish", "event", e.EventName(), "err", err)
	}
}
