package messaging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// Service is the messaging module's business logic.
type Service struct {
	repo     Repository
	deals    Deals
	accounts Accounts
	bus      eventbus.Publisher
	logger   *slog.Logger
	now      func() time.Time // time.Now; tests replace it
}

func NewService(repo Repository, deals Deals, accounts Accounts, bus eventbus.Publisher, logger *slog.Logger) *Service {
	return &Service{repo: repo, deals: deals, accounts: accounts, bus: bus, logger: logger, now: time.Now}
}

// Viewer is the caller: a user, who may be a moderator (an admin).
type Viewer struct {
	UserID    string
	Moderator bool
}

// roleIn is v's role in t. A party keeps their party role even if they are also an admin, so
// an admin's own deal reads like anyone else's. ErrForbidden for everybody else.
func roleIn(t Thread, v Viewer) (Role, error) {
	switch {
	case v.UserID == "":
		return "", ErrForbidden
	case v.UserID == t.SellerID:
		return RoleSeller, nil
	case v.UserID == t.BuyerID:
		return RoleBuyer, nil
	case v.Moderator:
		return RoleModerator, nil
	}
	return "", ErrForbidden
}

// ThreadView is a thread as one viewer sees it. Report counts and the moderator actions are
// shown to moderators only.
type ThreadView struct {
	Thread   Thread
	Role     Role
	Messages []Message
	Actions  []ModeratorAction // nil unless Role is moderator
}

// Thread returns the thread with its messages: ErrNotFound for an unknown thread,
// ErrForbidden for someone who is neither a party nor a moderator.
func (s *Service) Thread(ctx context.Context, threadID string, v Viewer) (ThreadView, error) {
	t, role, err := s.threadFor(ctx, threadID, v)
	if err != nil {
		return ThreadView{}, err
	}
	msgs, err := s.repo.Messages(ctx, t.ID)
	if err != nil {
		return ThreadView{}, err
	}
	view := ThreadView{Thread: t, Role: role, Messages: msgs}
	if role != RoleModerator {
		for i := range view.Messages {
			view.Messages[i].Reports = 0 // who reported what is between the reporter and moderators
		}
		return view, nil
	}
	if view.Actions, err = s.repo.Actions(ctx, t.ID); err != nil {
		return ThreadView{}, err
	}
	return view, nil
}

// Threads is the user's own threads, newest first.
func (s *Service) Threads(ctx context.Context, userID string) ([]Thread, error) {
	return s.repo.ThreadsFor(ctx, userID)
}

// AllThreads is the moderators' list, newest first, with report counts.
func (s *Service) AllThreads(ctx context.Context, f AdminFilter) ([]Thread, error) {
	return s.repo.AllThreads(ctx, f)
}

// CanWatch reports whether v may receive the thread's messages live (WebSocket topic): the
// same rule as reading it.
func (s *Service) CanWatch(ctx context.Context, threadID string, v Viewer) (bool, error) {
	_, _, err := s.threadFor(ctx, threadID, v)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// Post adds a message. Parties can post while the thread is open; moderators always, as
// "Moderator". Publishes MessageSent (pushed to the thread's WebSocket topic).
func (s *Service) Post(ctx context.Context, threadID string, v Viewer, body string) (Message, error) {
	body = strings.TrimSpace(body)
	if n := utf8.RuneCountInString(body); n == 0 || n > MaxBodyRunes {
		return Message{}, ValidationError{"body": fmt.Sprintf("must be 1 to %d characters", MaxBodyRunes)}
	}
	t, role, err := s.threadFor(ctx, threadID, v)
	if err != nil {
		return Message{}, err
	}
	if role != RoleModerator && t.Closed() {
		return Message{}, ErrClosed
	}
	return s.post(ctx, t, v.UserID, role, body)
}

// Report records that a party finds a message in their thread abusive. Reporting the same
// message again changes nothing. Publishes MessageReported the first time.
func (s *Service) Report(ctx context.Context, threadID, messageID string, v Viewer, reason string) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n == 0 || n > MaxReasonRunes {
		return ValidationError{"reason": fmt.Sprintf("must be 1 to %d characters", MaxReasonRunes)}
	}
	t, role, err := s.threadFor(ctx, threadID, v)
	if err != nil {
		return err
	}
	if role == RoleModerator {
		return fmt.Errorf("%w: moderators act on a message instead of reporting it", ErrInvalid)
	}
	m, err := s.repo.Message(ctx, messageID)
	if err != nil {
		return err
	}
	if m.ThreadID != t.ID {
		return ErrNotFound // a message of another thread: don't confirm it exists
	}
	if m.AuthorID == v.UserID {
		return fmt.Errorf("%w: you can't report your own message", ErrInvalid)
	}
	now := s.now().UTC()
	added, err := s.repo.Report(ctx, m.ID, v.UserID, reason, now)
	if err != nil || !added {
		return err
	}
	s.publish(ctx, MessageReported{MessageID: m.ID, ThreadID: t.ID, AuctionID: t.AuctionID,
		AuthorID: m.AuthorID, ReporterID: v.UserID, Reason: reason, At: now})
	return nil
}

// Act carries out a moderator's action on the thread's deal, records it, posts a note in the
// thread and publishes ModeratorActionTaken. Deal actions go through the auction State
// machine (Deals), so a refused transition (auction.ErrInvalidTransition, …) comes back
// unchanged and nothing is recorded. A moderator who is the thread's buyer or seller can't act
// on their own deal (ErrInvalid). If recording fails after the action took effect, the error is
// returned and logged; the action itself stands.
func (s *Service) Act(ctx context.Context, threadID, moderatorID string, req ActionRequest) (ModeratorAction, error) {
	if err := req.Validate(); err != nil {
		return ModeratorAction{}, err
	}
	t, err := s.repo.Thread(ctx, threadID)
	if err != nil {
		return ModeratorAction{}, err
	}
	if moderatorID == t.BuyerID || moderatorID == t.SellerID {
		return ModeratorAction{}, fmt.Errorf("%w: you can't moderate a deal you are a party to", ErrInvalid)
	}
	now := s.now().UTC()
	a := ModeratorAction{ThreadID: t.ID, ModeratorID: moderatorID, Action: req.Action,
		Note: strings.TrimSpace(req.Note), TakenAt: now}

	switch req.Action {
	case ActionWarn, ActionSuspend:
		if req.UserID != t.BuyerID && req.UserID != t.SellerID {
			return ModeratorAction{}, fmt.Errorf("%w: userId must be the buyer or the seller of this thread", ErrInvalid)
		}
		a.TargetUserID = req.UserID
		if req.Action == ActionSuspend {
			a.Until = now.Add(time.Duration(req.Days) * 24 * time.Hour)
			err = s.accounts.Suspend(ctx, req.UserID, a.Until)
		}
	case ActionBackOut:
		a.TargetUserID = t.BuyerID
		err = s.deals.BackOut(ctx, t.AuctionID, t.BuyerID)
	case ActionSecondChance:
		err = s.deals.OfferSecondChance(ctx, t.AuctionID)
	case ActionExtendNegotiation:
		err = s.deals.ExtendNegotiation(ctx, t.AuctionID, time.Duration(req.Hours)*time.Hour)
	case ActionClose:
		err = s.deals.MarkUnsold(ctx, t.AuctionID, t.BuyerID)
	}
	if err != nil {
		return ModeratorAction{}, err
	}

	recorded, err := s.repo.AddAction(ctx, a)
	if err != nil {
		s.logger.ErrorContext(ctx, "messaging: action taken but not recorded", "thread", t.ID, "action", a.Action, "err", err)
		return ModeratorAction{}, err
	}
	s.publish(ctx, ModeratorActionTaken{ActionID: recorded.ID, ThreadID: t.ID, AuctionID: t.AuctionID,
		ModeratorID: moderatorID, Action: a.Action, TargetUserID: a.TargetUserID, Note: a.Note, Until: a.Until, At: now})
	if _, err := s.post(ctx, t, moderatorID, RoleModerator, actionNote(t, recorded)); err != nil {
		s.logger.ErrorContext(ctx, "messaging: post the action's note", "thread", t.ID, "err", err)
	}
	return recorded, nil
}

// actionNote is the "Moderator" message that tells both parties what happened.
func actionNote(t Thread, a ModeratorAction) string {
	who := "the buyer"
	if a.TargetUserID == t.SellerID {
		who = "the seller"
	}
	var text string
	switch a.Action {
	case ActionWarn:
		text = "A moderator warned " + who + "."
	case ActionSuspend:
		text = fmt.Sprintf("A moderator suspended %s's account until %s.", who, a.Until.Format("2 Jan 2006 15:04 MST"))
	case ActionBackOut:
		text = "A moderator marked the buyer as backed out of this deal."
	case ActionSecondChance:
		text = "A moderator offered the car to the next bidder."
	case ActionExtendNegotiation:
		text = "A moderator gave the negotiation more time."
	case ActionClose:
		text = "A moderator closed this deal without a sale."
	}
	if a.Note != "" {
		text += "\n\n" + a.Note
	}
	return text
}

// threadFor loads the thread and the viewer's role in it.
func (s *Service) threadFor(ctx context.Context, threadID string, v Viewer) (Thread, Role, error) {
	t, err := s.repo.Thread(ctx, threadID)
	if err != nil {
		return Thread{}, "", err
	}
	role, err := roleIn(t, v)
	if err != nil {
		return Thread{}, "", err
	}
	return t, role, nil
}

func (s *Service) post(ctx context.Context, t Thread, authorID string, role Role, body string) (Message, error) {
	m, err := s.repo.AddMessage(ctx, Message{ThreadID: t.ID, AuthorID: authorID, AuthorRole: role,
		Body: body, CreatedAt: s.now().UTC()})
	if err != nil {
		return Message{}, err
	}
	s.publish(ctx, MessageSent{MessageID: m.ID, ThreadID: t.ID, AuctionID: t.AuctionID, SellerID: t.SellerID,
		BuyerID: t.BuyerID, AuthorID: m.AuthorID, AuthorRole: m.AuthorRole, Body: m.Body, At: m.CreatedAt})
	return m, nil
}

// publish sends e after the change is stored. A failed publish is logged, not returned: the
// change stands, and delivery is at most once anyway.
func (s *Service) publish(ctx context.Context, e eventbus.Event) {
	if err := s.bus.Publish(ctx, e); err != nil {
		s.logger.ErrorContext(ctx, "messaging: publish", "event", e.EventName(), "err", err)
	}
}
