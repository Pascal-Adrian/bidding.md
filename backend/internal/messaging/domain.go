// Package messaging is the private message thread between the buyer and the seller after an
// auction (deal messaging), the reports on its messages, and the moderators' actions on a
// deal.
//
// A thread is opened per auction and buyer when the auction ends with a buyer or in a
// negotiation (see events.go). Its parties read and post; a closed thread (the buyer backed
// out, the auction ended unsold) is read-only for them. Admins act as moderators: they read
// every thread, post as "Moderator", and take the actions in Action, which reuse the auction
// State machine (Deals) and the user module (Accounts).
package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Role is who wrote a message or who is looking at a thread.
type Role string

const (
	RoleBuyer     Role = "buyer"
	RoleSeller    Role = "seller"
	RoleModerator Role = "moderator"
)

// Thread is one deal conversation between an auction's seller and one buyer.
type Thread struct {
	ID        string
	AuctionID string
	ListingID string
	SellerID  string
	BuyerID   string
	OpenedAt  time.Time
	ClosedAt  time.Time // zero while open
	OverdueAt time.Time // zero unless checkout reported the deal overdue
	Reports   int       // moderators' list only: reports on its messages
}

// Closed reports whether the parties can no longer post.
func (t Thread) Closed() bool { return !t.ClosedAt.IsZero() }

// Message is one post in a thread.
type Message struct {
	ID         string
	ThreadID   string
	AuthorID   string
	AuthorRole Role
	Body       string
	CreatedAt  time.Time
	Reports    int // how many users reported it (shown to moderators only)
}

// Action is a moderator's action on a deal.
type Action string

const (
	ActionWarn              Action = "warn"               // a party: recorded and posted
	ActionSuspend           Action = "suspend"            // a party: can't log in for Days
	ActionBackOut           Action = "back_out"           // the thread's buyer backed out
	ActionSecondChance      Action = "second_chance"      // offer the car to the next bidder
	ActionExtendNegotiation Action = "extend_negotiation" // Hours more to negotiate
	ActionClose             Action = "close"              // close the deal without a sale
)

// ModeratorAction is a recorded action.
type ModeratorAction struct {
	ID           string
	ThreadID     string
	ModeratorID  string
	Action       Action
	TargetUserID string    // warn, suspend: the party; back_out: the buyer
	Note         string    // the moderator's explanation, posted in the thread
	Until        time.Time // suspend: when it ends
	TakenAt      time.Time
}

// Limits on what users send.
const (
	MaxBodyRunes   = 2000
	MaxReasonRunes = 500
	MaxNoteRunes   = 500
	MaxSuspendDays = 30
	// MaxExtendHours matches auction.MaxNegotiationExtension (7 days).
	MaxExtendHours = 7 * 24
)

// ActionRequest is a moderator's action as sent to Service.Act.
type ActionRequest struct {
	Action Action
	UserID string // warn, suspend: the buyer or the seller of the thread
	Days   int    // suspend: 1–30
	Hours  int    // extend_negotiation: 1–168
	Note   string // optional for every action except warn
}

// Validate checks the fields each action needs; Service.Act checks UserID against the thread.
func (r ActionRequest) Validate() error {
	errs := ValidationError{}
	if utf8.RuneCountInString(r.Note) > MaxNoteRunes {
		errs["note"] = fmt.Sprintf("must be at most %d characters", MaxNoteRunes)
	}
	needsUser := r.Action == ActionWarn || r.Action == ActionSuspend
	switch r.Action {
	case ActionWarn:
		if strings.TrimSpace(r.Note) == "" {
			errs["note"] = "a warning needs a note"
		}
	case ActionSuspend:
		if r.Days < 1 || r.Days > MaxSuspendDays {
			errs["days"] = fmt.Sprintf("must be 1 to %d", MaxSuspendDays)
		}
	case ActionExtendNegotiation:
		if r.Hours < 1 || r.Hours > MaxExtendHours {
			errs["hours"] = fmt.Sprintf("must be 1 to %d", MaxExtendHours)
		}
	case ActionBackOut, ActionSecondChance, ActionClose:
	default:
		errs["action"] = "must be warn, suspend, back_out, second_chance, extend_negotiation or close"
	}
	if needsUser && r.UserID == "" {
		errs["userId"] = "required: the buyer or the seller"
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// ValidationError maps field names to problems.
type ValidationError map[string]string

func (ValidationError) Error() string { return "messaging: invalid request" }

// Domain errors. The handler maps them to HTTP status codes in one place.
var (
	ErrNotFound = errors.New("messaging: not found")
	// ErrForbidden: the caller is neither a party to the thread nor a moderator.
	ErrForbidden = errors.New("messaging: not your thread")
	// ErrClosed: the thread is read-only for its parties.
	ErrClosed = errors.New("messaging: thread closed")
	// ErrInvalid: the request doesn't fit the thread (reporting your own message, a user who
	// isn't a party, …). The text after the prefix is shown to the user.
	ErrInvalid = errors.New("messaging: invalid")
)

// Repository stores threads, messages, reports and moderator actions. PostgresRepository is
// the real one; service tests use a fake.
type Repository interface {
	// OpenThread opens the thread of t.AuctionID and t.BuyerID, or returns the existing one.
	OpenThread(ctx context.Context, t Thread) (Thread, error)
	// Thread returns ErrNotFound for an unknown (or malformed) ID.
	Thread(ctx context.Context, id string) (Thread, error)
	// ThreadsFor returns userID's threads, newest first (at most 100).
	ThreadsFor(ctx context.Context, userID string) ([]Thread, error)
	// AllThreads returns every thread for moderators, newest first (at most 100), with Reports.
	AllThreads(ctx context.Context, f AdminFilter) ([]Thread, error)
	// ThreadsOfAuctions returns every thread of these auctions, closed ones included.
	ThreadsOfAuctions(ctx context.Context, auctionIDs []string) ([]Thread, error)
	// CloseThreads makes the auction's open threads read-only: buyerID's, or all with "".
	CloseThreads(ctx context.Context, auctionID, buyerID string, now time.Time) error
	// FlagOverdue marks the thread of auctionID and buyerID overdue (once).
	FlagOverdue(ctx context.Context, auctionID, buyerID string, now time.Time) error

	AddMessage(ctx context.Context, m Message) (Message, error)
	// Messages returns the thread's newest 500 messages, oldest first, with Reports.
	Messages(ctx context.Context, threadID string) ([]Message, error)
	// Message returns ErrNotFound for an unknown (or malformed) ID.
	Message(ctx context.Context, id string) (Message, error)
	// Report stores a report; false if reporterID had already reported the message.
	Report(ctx context.Context, messageID, reporterID, reason string, at time.Time) (bool, error)

	AddAction(ctx context.Context, a ModeratorAction) (ModeratorAction, error)
	Actions(ctx context.Context, threadID string) ([]ModeratorAction, error)
}

// AdminFilter narrows the moderators' thread list.
type AdminFilter struct {
	OverdueOnly  bool
	ReportedOnly bool
}

// Deals is the auction module's moderator API (the State machine); *auction.Service
// implements it. Its errors (auction.ErrInvalidTransition, …) reach the handler unchanged.
type Deals interface {
	BackOut(ctx context.Context, auctionID, buyerID string) error
	OfferSecondChance(ctx context.Context, auctionID string) error
	ExtendNegotiation(ctx context.Context, auctionID string, by time.Duration) error
	MarkUnsold(ctx context.Context, auctionID, buyerID string) error
}

// Accounts is the user module's sanction API; *user.Service implements it. Its refusals
// (user.ErrAdminAccount, user.ErrNotFound) reach the handler unchanged.
type Accounts interface {
	Suspend(ctx context.Context, userID string, until time.Time) error
}
