package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// The module publishes:
//
//	UserSuspended     a moderator suspended an account from the users list
//	UserReactivated   a moderator ended a suspension early
//
// and consumes every event on the bus (SubscribeEvery) for the event log, except those in
// notLogged.

// UserSuspended: a moderator suspended the account until Until; every session was deleted.
// Subscribers: the event log; planned: notification (email the user).
type UserSuspended struct {
	UserID      string
	ModeratorID string
	Until       time.Time // UTC
	Note        string
	At          time.Time // UTC
}

func (UserSuspended) EventName() string { return "admin.user_suspended" }

// UserReactivated: a moderator ended the account's suspension; the user can log in again.
// Subscribers: the event log.
type UserReactivated struct {
	UserID      string
	ModeratorID string
	At          time.Time // UTC
}

func (UserReactivated) EventName() string { return "admin.user_reactivated" }

// notLogged are the events the log leaves out: a message's text stays in its thread (where
// moderators read it), and one row per chat message would bury everything else.
var notLogged = map[string]bool{
	"messaging.message_sent": true,
}

// SubscribeEventLog writes every published event (but notLogged) to the event log, as JSON.
// A failed write is retried briefly (eventbus.Retry) and then given up: the log is a record
// for moderators, not something other work depends on. While it retries, events that find its
// queue full are dropped from the log (SubscribeEvery never makes Publish wait), so a slow
// database can't hold up bids, the scheduler or checkout through it.
func (s *Service) SubscribeEventLog(bus eventbus.Subscriber) error {
	return bus.SubscribeEvery("admin.event_log", s.logEvent)
}

func (s *Service) logEvent(ctx context.Context, e eventbus.Event) error {
	name := e.EventName()
	if notLogged[name] {
		return nil
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("admin: encode %s: %w", name, err)
	}
	at := s.now().UTC()
	return eventbus.Retry(ctx, s.logger, s.retryPauses, "admin: log "+name, func() error {
		return s.repo.LogEvent(ctx, name, payload, at)
	})
}
