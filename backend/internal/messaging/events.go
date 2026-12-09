package messaging

import (
	"context"
	"fmt"
	"strings"
	"time"

	"uuid"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/checkout"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// The module publishes:
//
//	MessageSent            a message was posted (by a party or a moderator)
//	MessageReported        a party reported a message
//	ModeratorActionTaken   a moderator acted on a deal
//
// and consumes, on one subscription so they are handled in publish order:
//
//	auction.ReserveNotMet    opens the thread for the negotiation (seller + high bidder)
//	auction.AuctionWon       opens the thread for the buyer (the same one after a negotiation)
//	auction.BuyerBackedOut   closes that buyer's thread
//	auction.AuctionUnsold    closes the auction's threads
//	checkout.DealOverdue     flags the buyer's thread overdue for moderators
//
// MessageSent is also pushed to the thread's WebSocket topic (Push).

// MessageSent: a message was stored. Body is included so the WebSocket push needs no read.
// Subscribers: messaging's own Push; planned: notification (email the other party).
type MessageSent struct {
	MessageID  string
	ThreadID   string
	AuctionID  string
	SellerID   string
	BuyerID    string
	AuthorID   string
	AuthorRole Role
	Body       string
	At         time.Time
}

func (MessageSent) EventName() string { return "messaging.message_sent" }

// MessageReported: a party reported a message (first report by that party only). Planned
// subscribers: admin (moderation queue), audit.
type MessageReported struct {
	MessageID  string
	ThreadID   string
	AuctionID  string
	AuthorID   string
	ReporterID string
	Reason     string
	At         time.Time
}

func (MessageReported) EventName() string { return "messaging.message_reported" }

// ModeratorActionTaken: a moderator's action took effect and was recorded. The deal actions
// also cause the auction's own events (BuyerBackedOut, SecondChanceOffered,
// NegotiationExtended, AuctionUnsold). Planned subscribers: audit, notification.
type ModeratorActionTaken struct {
	ActionID     string
	ThreadID     string
	AuctionID    string
	ModeratorID  string
	Action       Action
	TargetUserID string
	Note         string
	Until        time.Time // suspend only
	At           time.Time
}

func (ModeratorActionTaken) EventName() string { return "messaging.moderator_action_taken" }

const subscriberName = "messaging"

// Subscribe opens, closes and flags threads from the auction and checkout events. Each step is
// idempotent and retried (eventbus.Retry), so a database hiccup doesn't lose a thread.
func (s *Service) Subscribe(sub eventbus.Subscriber) error {
	return eventbus.OnAny(sub, subscriberName, func(ctx context.Context, e eventbus.Event) error {
		var op func() error
		var auctionID string
		switch e := e.(type) {
		case auction.ReserveNotMet:
			auctionID = e.AuctionID
			op = func() error { return s.open(ctx, e.Ref, e.HighBidderID, e.At) }
		case auction.AuctionWon:
			auctionID = e.AuctionID
			op = func() error { return s.open(ctx, e.Ref, e.BuyerID, e.At) }
		case auction.BuyerBackedOut:
			auctionID = e.AuctionID
			op = func() error { return s.repo.CloseThreads(ctx, e.AuctionID, e.BuyerID, e.At) }
		case auction.AuctionUnsold:
			auctionID = e.AuctionID
			op = func() error { return s.repo.CloseThreads(ctx, e.AuctionID, "", e.At) }
		case checkout.DealOverdue:
			auctionID = e.AuctionID
			op = func() error { return s.repo.FlagOverdue(ctx, e.AuctionID, e.BuyerID, e.At) }
		default:
			return fmt.Errorf("messaging: unexpected event %T", e)
		}
		return eventbus.Retry(ctx, s.logger.With("auction", auctionID), eventbus.DefaultRetryPauses,
			"messaging: "+e.EventName(), op)
	}, auction.ReserveNotMet{}, auction.AuctionWon{}, auction.BuyerBackedOut{}, auction.AuctionUnsold{},
		checkout.DealOverdue{})
}

func (s *Service) open(ctx context.Context, ref auction.Ref, buyerID string, at time.Time) error {
	if buyerID == "" {
		return fmt.Errorf("messaging: open thread for %s: no buyer", ref.AuctionID)
	}
	_, err := s.repo.OpenThread(ctx, Thread{AuctionID: ref.AuctionID, ListingID: ref.ListingID,
		SellerID: ref.SellerID, BuyerID: buyerID, OpenedAt: at})
	return err
}

// threadTopicPrefix is the WebSocket topic of one thread: "thread:<id>".
const threadTopicPrefix = "thread:"

// ThreadTopic is the WebSocket topic for one thread's new messages.
func ThreadTopic(threadID string) string { return threadTopicPrefix + threadID }

// TypeMessage is the "type" of the WebSocket message for a new post.
const TypeMessage = "message"

// MessagePush is what a browser subscribed to "thread:<id>" receives for each new message.
type MessagePush struct {
	Type       string    `json:"type"` // "message"
	ThreadID   string    `json:"threadId"`
	ID         string    `json:"id"`
	AuthorRole Role      `json:"authorRole"`
	AuthorID   string    `json:"authorId"` // the browser compares it with the logged-in user
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Broadcaster sends a message to every browser subscribed to a topic; *ws.Hub implements it.
type Broadcaster interface {
	Broadcast(topic string, msg any) error
}

// Push sends every MessageSent to the thread's WebSocket topic.
func Push(sub eventbus.Subscriber, b Broadcaster) error {
	return eventbus.On(sub, subscriberName+"-push", func(_ context.Context, e MessageSent) error {
		return b.Broadcast(ThreadTopic(e.ThreadID), MessagePush{Type: TypeMessage, ThreadID: e.ThreadID,
			ID: e.MessageID, AuthorRole: e.AuthorRole, AuthorID: e.AuthorID, Body: e.Body, CreatedAt: e.At})
	})
}

// allowTopicTimeout bounds the database check behind one subscribe request.
const allowTopicTimeout = 3 * time.Second

// AllowTopic reports whether the caller of the WebSocket connection (its auth.Identity, put
// in ctx by user.Handler.OptionalAuth on GET /ws and checked again now with auth.Recheck, so
// a suspended or logged-out user is refused) may subscribe to topic "thread:<id>": only the
// thread's parties and moderators, the same rule as GET /api/threads/{id}. Other topics are
// not this module's: false.
func (s *Service) AllowTopic(ctx context.Context, topic string) bool {
	id, ok := strings.CutPrefix(topic, threadTopicPrefix)
	if !ok {
		return false
	}
	if parsed, err := uuid.Parse(id); err != nil || parsed.String() != id {
		return false // only the canonical form, the one broadcasts use
	}
	who, ok := auth.Recheck(ctx)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, allowTopicTimeout)
	defer cancel()
	allowed, err := s.CanWatch(ctx, id, Viewer{UserID: who.UserID, Moderator: who.Role == auth.RoleAdmin})
	if err != nil {
		s.logger.ErrorContext(ctx, "messaging: check WebSocket topic", "topic", topic, "err", err)
	}
	return allowed
}
