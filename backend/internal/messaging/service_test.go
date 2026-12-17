package messaging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
)

// fakeRepo is an in-memory Repository that behaves like the SQL (one thread per auction and
// buyer, one report per message and reporter).
type fakeRepo struct {
	mu       sync.Mutex
	threads  []*Thread
	messages []*Message
	reports  map[string]bool // messageID + "/" + reporterID
	actions  []ModeratorAction
	seq      int
}

func newFakeRepo() *fakeRepo { return &fakeRepo{reports: map[string]bool{}} }

func (r *fakeRepo) id(prefix string) string {
	r.seq++
	return fmt.Sprintf("%s-%d", prefix, r.seq)
}

func (r *fakeRepo) OpenThread(_ context.Context, t Thread) (Thread, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.threads {
		if x.AuctionID == t.AuctionID && x.BuyerID == t.BuyerID {
			return *x, nil
		}
	}
	t.ID = r.id("thread")
	r.threads = append(r.threads, &t)
	return t, nil
}

func (r *fakeRepo) Thread(_ context.Context, id string) (Thread, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.threads {
		if x.ID == id {
			return *x, nil
		}
	}
	return Thread{}, ErrNotFound
}

func (r *fakeRepo) ThreadsFor(_ context.Context, userID string) ([]Thread, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Thread
	for _, x := range r.threads {
		if x.SellerID == userID || x.BuyerID == userID {
			out = append(out, *x)
		}
	}
	return out, nil
}

func (r *fakeRepo) AllThreads(_ context.Context, f AdminFilter) ([]Thread, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Thread
	for _, x := range r.threads {
		if (!f.OverdueOnly || !x.OverdueAt.IsZero()) && (!f.ReportedOnly || x.Reports > 0) {
			out = append(out, *x)
		}
	}
	return out, nil
}

func (r *fakeRepo) ThreadsOfAuctions(_ context.Context, auctionIDs []string) ([]Thread, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Thread
	for _, x := range r.threads {
		if slices.Contains(auctionIDs, x.AuctionID) {
			out = append(out, *x)
		}
	}
	return out, nil
}

func (r *fakeRepo) CloseThreads(_ context.Context, auctionID, buyerID string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.threads {
		if x.AuctionID == auctionID && x.ClosedAt.IsZero() && (buyerID == "" || x.BuyerID == buyerID) {
			x.ClosedAt = now
		}
	}
	return nil
}

func (r *fakeRepo) FlagOverdue(_ context.Context, auctionID, buyerID string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.threads {
		if x.AuctionID == auctionID && x.BuyerID == buyerID && x.OverdueAt.IsZero() {
			x.OverdueAt = now
		}
	}
	return nil
}

func (r *fakeRepo) AddMessage(_ context.Context, m Message) (Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m.ID = r.id("msg")
	r.messages = append(r.messages, &m)
	return m, nil
}

func (r *fakeRepo) Messages(_ context.Context, threadID string) ([]Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Message
	for _, m := range r.messages {
		if m.ThreadID == threadID {
			out = append(out, *m)
		}
	}
	return out, nil
}

func (r *fakeRepo) Message(_ context.Context, id string) (Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range r.messages {
		if m.ID == id {
			return *m, nil
		}
	}
	return Message{}, ErrNotFound
}

func (r *fakeRepo) Report(_ context.Context, messageID, reporterID, _ string, _ time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := messageID + "/" + reporterID
	if r.reports[key] {
		return false, nil
	}
	r.reports[key] = true
	for _, m := range r.messages {
		if m.ID == messageID {
			m.Reports++
		}
	}
	return true, nil
}

func (r *fakeRepo) AddAction(_ context.Context, a ModeratorAction) (ModeratorAction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a.ID = r.id("action")
	r.actions = append(r.actions, a)
	return a, nil
}

func (r *fakeRepo) Actions(_ context.Context, threadID string) ([]ModeratorAction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []ModeratorAction
	for _, a := range r.actions {
		if a.ThreadID == threadID {
			out = append(out, a)
		}
	}
	return out, nil
}

// fakeDeals records the calls messaging makes into the auction State machine; err is
// returned by every call.
type fakeDeals struct {
	calls []string
	err   error
}

func (d *fakeDeals) BackOut(_ context.Context, auctionID, buyerID string) error {
	d.calls = append(d.calls, "back_out "+auctionID+" "+buyerID)
	return d.err
}

func (d *fakeDeals) OfferSecondChance(_ context.Context, auctionID string) error {
	d.calls = append(d.calls, "second_chance "+auctionID)
	return d.err
}

func (d *fakeDeals) ExtendNegotiation(_ context.Context, auctionID string, by time.Duration) error {
	d.calls = append(d.calls, fmt.Sprintf("extend %s %s", auctionID, by))
	return d.err
}

func (d *fakeDeals) MarkUnsold(_ context.Context, auctionID, buyerID string) error {
	d.calls = append(d.calls, "close "+auctionID+" "+buyerID)
	return d.err
}

type fakeAccounts struct {
	suspended map[string]time.Time
	err       error
}

func (a *fakeAccounts) Suspend(_ context.Context, userID string, until time.Time) error {
	if a.err != nil {
		return a.err
	}
	a.suspended[userID] = until
	return nil
}

// recordingBus records published events.
type recordingBus struct {
	mu     sync.Mutex
	events []eventbus.Event
}

func (b *recordingBus) Publish(_ context.Context, e eventbus.Event) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, e)
	return nil
}

func (b *recordingBus) take() []eventbus.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.events
	b.events = nil
	return e
}

const (
	seller    = "seller-1"
	buyer     = "buyer-1"
	stranger  = "stranger-1"
	moderator = "admin-1"
	auctionID = "auction-1"
)

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

type harness struct {
	svc      *Service
	repo     *fakeRepo
	deals    *fakeDeals
	accounts *fakeAccounts
	bus      *recordingBus
	thread   Thread
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// newHarness has one open thread between seller and buyer.
func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{repo: newFakeRepo(), deals: &fakeDeals{}, accounts: &fakeAccounts{suspended: map[string]time.Time{}}, bus: &recordingBus{}}
	h.svc = NewService(h.repo, h.deals, h.accounts, h.bus, discardLogger())
	h.svc.now = func() time.Time { return now }
	th, err := h.repo.OpenThread(context.Background(), Thread{AuctionID: auctionID, ListingID: "listing-1",
		SellerID: seller, BuyerID: buyer, OpenedAt: now.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	h.thread = th
	return h
}

var (
	asSeller    = Viewer{UserID: seller}
	asBuyer     = Viewer{UserID: buyer}
	asStranger  = Viewer{UserID: stranger}
	asModerator = Viewer{UserID: moderator, Moderator: true}
)

// TestAccess: the thread's parties and moderators read it; anyone else is refused, and an
// admin who is the seller reads it as the seller. Report counts are for moderators only.
func TestAccess(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	m, err := h.svc.Post(ctx, h.thread.ID, asBuyer, "Is the car still at the Botanica address?")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Report(ctx, h.thread.ID, m.ID, asSeller, "spam"); err != nil {
		t.Fatal(err)
	}
	h.repo.actions = append(h.repo.actions, ModeratorAction{ID: "action-0", ThreadID: h.thread.ID, Action: ActionWarn})

	tests := []struct {
		name        string
		v           Viewer
		wantRole    Role
		wantErr     error
		wantReports int
	}{
		{"seller", asSeller, RoleSeller, nil, 0},
		{"buyer", asBuyer, RoleBuyer, nil, 0},
		{"moderator", asModerator, RoleModerator, nil, 1},
		{"admin who is the seller", Viewer{UserID: seller, Moderator: true}, RoleSeller, nil, 0},
		{"stranger", asStranger, "", ErrForbidden, 0},
		{"nobody", Viewer{}, "", ErrForbidden, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			view, err := h.svc.Thread(ctx, h.thread.ID, tt.v)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Thread: %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if view.Role != tt.wantRole || len(view.Messages) != 1 || view.Messages[0].Reports != tt.wantReports {
				t.Errorf("view: role %s, %d messages, reports %d", view.Role, len(view.Messages), view.Messages[0].Reports)
			}
			if wantActions := tt.wantRole == RoleModerator; (len(view.Actions) == 1) != wantActions {
				t.Errorf("%s sees %d actions", view.Role, len(view.Actions))
			}
			ok, err := h.svc.CanWatch(ctx, h.thread.ID, tt.v)
			if err != nil || !ok {
				t.Errorf("CanWatch = %v, %v", ok, err)
			}
		})
	}
	if ok, err := h.svc.CanWatch(ctx, h.thread.ID, asStranger); ok || err != nil {
		t.Errorf("stranger CanWatch = %v, %v", ok, err)
	}
	if _, err := h.svc.Thread(ctx, "nope", asModerator); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown thread: %v", err)
	}
	if _, err := h.svc.Post(ctx, h.thread.ID, asStranger, "hello"); !errors.Is(err, ErrForbidden) {
		t.Errorf("stranger posts: %v, want ErrForbidden", err)
	}
}

// TestPost: bodies are trimmed and limited; a closed thread is read-only for the parties but
// not for moderators; every message publishes MessageSent.
func TestPost(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	var verr ValidationError
	for _, body := range []string{"", "   ", strings.Repeat("ă", MaxBodyRunes+1)} {
		if _, err := h.svc.Post(ctx, h.thread.ID, asBuyer, body); !errors.As(err, &verr) {
			t.Errorf("body of %d runes: %v, want ValidationError", len([]rune(body)), err)
		}
	}
	m, err := h.svc.Post(ctx, h.thread.ID, asSeller, "  "+strings.Repeat("ă", MaxBodyRunes)+"\n")
	if err != nil || m.AuthorRole != RoleSeller || len([]rune(m.Body)) != MaxBodyRunes {
		t.Fatalf("longest body: %+v, %v", m.AuthorRole, err)
	}
	want := MessageSent{MessageID: m.ID, ThreadID: h.thread.ID, AuctionID: auctionID, SellerID: seller, BuyerID: buyer,
		AuthorID: seller, AuthorRole: RoleSeller, Body: m.Body, At: now}
	if got := h.bus.take(); len(got) != 1 || got[0] != want {
		t.Errorf("events = %+v", got)
	}

	if err := h.repo.CloseThreads(ctx, auctionID, buyer, now); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Post(ctx, h.thread.ID, asBuyer, "wait"); !errors.Is(err, ErrClosed) {
		t.Errorf("party posts in a closed thread: %v, want ErrClosed", err)
	}
	if m, err := h.svc.Post(ctx, h.thread.ID, asModerator, "This deal is closed."); err != nil || m.AuthorRole != RoleModerator {
		t.Errorf("moderator posts in a closed thread: %+v, %v", m, err)
	}
}

// TestReport: a party reports the other side's message once; their own message, a message of
// another thread and a moderator's report are refused.
func TestReport(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	m, _ := h.svc.Post(ctx, h.thread.ID, asBuyer, "Pay me outside the platform.")
	other, _ := h.repo.OpenThread(ctx, Thread{AuctionID: "auction-2", SellerID: seller, BuyerID: stranger})
	foreign, _ := h.svc.Post(ctx, other.ID, asStranger, "hi")
	h.bus.take()

	tests := []struct {
		name      string
		v         Viewer
		messageID string
		reason    string
		wantErr   error
		wantEvent bool
	}{
		{"no reason", asSeller, m.ID, " ", nil, false},
		{"own message", asBuyer, m.ID, "oops", ErrInvalid, false},
		{"moderator", asModerator, m.ID, "bad", ErrInvalid, false},
		{"stranger", asStranger, m.ID, "bad", ErrForbidden, false},
		{"message of another thread", asSeller, foreign.ID, "bad", ErrNotFound, false},
		{"unknown message", asSeller, "msg-999", "bad", ErrNotFound, false},
		{"the seller reports", asSeller, m.ID, "asks for payment outside", nil, true},
		{"again: nothing new", asSeller, m.ID, "asks for payment outside", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := h.svc.Report(ctx, h.thread.ID, tt.messageID, tt.v, tt.reason)
			if tt.reason == " " {
				var verr ValidationError
				if !errors.As(err, &verr) {
					t.Fatalf("empty reason: %v, want ValidationError", err)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Report: %v, want %v", err, tt.wantErr)
			}
			events := h.bus.take()
			if tt.wantEvent {
				want := MessageReported{MessageID: m.ID, ThreadID: h.thread.ID, AuctionID: auctionID, AuthorID: buyer,
					ReporterID: seller, Reason: tt.reason, At: now}
				if len(events) != 1 || events[0] != want {
					t.Errorf("events = %+v, want %+v", events, want)
				}
			} else if len(events) != 0 {
				t.Errorf("unexpected events %+v", events)
			}
		})
	}
}

// TestAct: each moderator action calls the right auction or user operation, is recorded,
// publishes ModeratorActionTaken and posts a note both parties see.
func TestAct(t *testing.T) {
	tests := []struct {
		name       string
		req        ActionRequest
		wantCall   string // fakeDeals call, "" if none
		wantTarget string
	}{
		{"warn the seller", ActionRequest{Action: ActionWarn, UserID: seller, Note: "Answer the buyer, please."}, "", seller},
		{"suspend the buyer", ActionRequest{Action: ActionSuspend, UserID: buyer, Days: 3}, "", buyer},
		{"back out", ActionRequest{Action: ActionBackOut, Note: "No answer for 7 days."}, "back_out auction-1 buyer-1", buyer},
		{"second chance", ActionRequest{Action: ActionSecondChance}, "second_chance auction-1", ""},
		{"extend", ActionRequest{Action: ActionExtendNegotiation, Hours: 24}, "extend auction-1 24h0m0s", ""},
		{"close", ActionRequest{Action: ActionClose}, "close auction-1 buyer-1", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			a, err := h.svc.Act(context.Background(), h.thread.ID, moderator, tt.req)
			if err != nil {
				t.Fatalf("Act: %v", err)
			}
			if a.Action != tt.req.Action || a.TargetUserID != tt.wantTarget || a.ModeratorID != moderator || len(h.repo.actions) != 1 {
				t.Errorf("recorded %+v", a)
			}
			if got := strings.Join(h.deals.calls, ";"); got != tt.wantCall {
				t.Errorf("deal calls %q, want %q", got, tt.wantCall)
			}
			if tt.req.Action == ActionSuspend {
				until := now.Add(3 * 24 * time.Hour)
				if !h.accounts.suspended[buyer].Equal(until) || !a.Until.Equal(until) {
					t.Errorf("suspended until %s, action until %s", h.accounts.suspended[buyer], a.Until)
				}
			}
			events := h.bus.take()
			taken, ok := events[0].(ModeratorActionTaken)
			if len(events) != 2 || !ok || taken.ActionID != a.ID || taken.Action != tt.req.Action || taken.TargetUserID != tt.wantTarget {
				t.Fatalf("events = %+v", events)
			}
			note, ok := events[1].(MessageSent)
			if !ok || note.AuthorRole != RoleModerator || note.AuthorID != moderator || !strings.HasPrefix(note.Body, "A moderator ") ||
				(tt.req.Note != "" && !strings.HasSuffix(note.Body, tt.req.Note)) {
				t.Errorf("note = %+v", events[1])
			}
		})
	}
}

// TestActRefused: invalid requests, a user who isn't a party and a transition the auction
// refuses leave nothing recorded and publish nothing.
func TestActRefused(t *testing.T) {
	tests := []struct {
		name     string
		req      ActionRequest
		dealsErr error
		wantErr  error
	}{
		{"unknown action", ActionRequest{Action: "ban"}, nil, nil},
		{"warn without a note", ActionRequest{Action: ActionWarn, UserID: seller}, nil, nil},
		{"suspend without a user", ActionRequest{Action: ActionSuspend, Days: 3}, nil, nil},
		{"suspend for too long", ActionRequest{Action: ActionSuspend, UserID: buyer, Days: 31}, nil, nil},
		{"extend by 0", ActionRequest{Action: ActionExtendNegotiation}, nil, nil},
		{"note too long", ActionRequest{Action: ActionClose, Note: strings.Repeat("x", MaxNoteRunes+1)}, nil, nil},
		{"warn a stranger", ActionRequest{Action: ActionWarn, UserID: stranger, Note: "x"}, nil, ErrInvalid},
		{"auction refuses", ActionRequest{Action: ActionSecondChance}, auction.ErrInvalidTransition, auction.ErrInvalidTransition},
		{"old thread's buyer", ActionRequest{Action: ActionBackOut}, auction.ErrNotParty, auction.ErrNotParty},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.deals.err = tt.dealsErr
			_, err := h.svc.Act(context.Background(), h.thread.ID, moderator, tt.req)
			var verr ValidationError
			if tt.wantErr == nil && !errors.As(err, &verr) {
				t.Fatalf("Act: %v, want ValidationError", err)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("Act: %v, want %v", err, tt.wantErr)
			}
			if len(h.repo.actions) != 0 || len(h.bus.take()) != 0 || len(h.accounts.suspended) != 0 {
				t.Error("a refused action left a trace")
			}
		})
	}
	h := newHarness(t)
	if _, err := h.svc.Act(context.Background(), "nope", moderator, ActionRequest{Action: ActionClose}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown thread: %v", err)
	}
	// An admin who is a party (the handler lets any admin through) can't moderate their own deal.
	for _, party := range []string{seller, buyer} {
		_, err := h.svc.Act(context.Background(), h.thread.ID, party, ActionRequest{Action: ActionWarn, UserID: buyer, Note: "x"})
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s acts on their own deal: %v, want ErrInvalid", party, err)
		}
	}
	if len(h.repo.actions) != 0 || len(h.bus.take()) != 0 {
		t.Error("a party's action left a trace")
	}
}
