package messaging

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/checkout"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// TestSubscribe follows one auction through the bus: a negotiation opens the thread, the
// accepted deal keeps it, a back-out closes it, the second-chance buyer gets a new one, which
// is flagged overdue and closed when the deal is closed unsold.
func TestSubscribe(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, &fakeDeals{}, &fakeAccounts{}, &recordingBus{}, discardLogger())
	bus := eventbus.New(discardLogger(), 0)
	if err := svc.Subscribe(bus); err != nil {
		t.Fatal(err)
	}
	ref := auction.Ref{AuctionID: auctionID, ListingID: "listing-1", SellerID: seller}
	eur := money.Money{Amount: 1_150_000, Currency: money.EUR}
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	ctx := context.Background()
	for _, e := range []eventbus.Event{
		auction.ReserveNotMet{Ref: ref, HighBidderID: buyer, HighBid: eur, DeadlineAt: at(72), At: at(0)},
		auction.AuctionWon{Ref: ref, BuyerID: buyer, Amount: eur, At: at(1)},
		auction.BuyerBackedOut{Ref: ref, BuyerID: buyer, ByModerator: true, At: at(2)},
		auction.AuctionWon{Ref: ref, BuyerID: stranger, Amount: eur, At: at(3)},
		checkout.DealOverdue{AuctionID: auctionID, BuyerID: stranger, At: at(4)},
		checkout.DealOverdue{AuctionID: auctionID, BuyerID: stranger, At: at(5)}, // once is enough
		auction.AuctionUnsold{Ref: ref, Reason: auction.UnsoldClosed, At: at(6)},
	} {
		if err := bus.Publish(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := bus.Shutdown(ctx); err != nil { // waits for the deliveries
		t.Fatal(err)
	}

	if len(repo.threads) != 2 {
		t.Fatalf("%d threads, want 2", len(repo.threads))
	}
	first, second := repo.threads[0], repo.threads[1]
	if first.BuyerID != buyer || !first.OpenedAt.Equal(at(0)) || !first.ClosedAt.Equal(at(2)) || !first.OverdueAt.IsZero() {
		t.Errorf("first thread %+v: opened at the negotiation, closed at the back-out", first)
	}
	if second.BuyerID != stranger || !second.OpenedAt.Equal(at(3)) || !second.OverdueAt.Equal(at(4)) || !second.ClosedAt.Equal(at(6)) {
		t.Errorf("second thread %+v: opened at the second win, overdue once, closed unsold", second)
	}
}

// fakeHub records broadcasts.
type fakeHub struct {
	mu   sync.Mutex
	sent map[string][]any
}

func (h *fakeHub) Broadcast(topic string, msg any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sent[topic] = append(h.sent[topic], msg)
	return nil
}

// TestPush: every MessageSent goes to its thread's topic.
func TestPush(t *testing.T) {
	hub := &fakeHub{sent: map[string][]any{}}
	bus := eventbus.New(discardLogger(), 0)
	if err := Push(bus, hub); err != nil {
		t.Fatal(err)
	}
	e := MessageSent{MessageID: "m-1", ThreadID: "t-1", AuthorID: buyer, AuthorRole: RoleBuyer, Body: "hello", At: now}
	ctx := context.Background()
	bus.Publish(ctx, e)
	if err := bus.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	want := MessagePush{Type: TypeMessage, ThreadID: "t-1", ID: "m-1", AuthorRole: RoleBuyer, AuthorID: buyer, Body: "hello", CreatedAt: now}
	if got := hub.sent["thread:t-1"]; len(got) != 1 || got[0] != want {
		t.Errorf("sent %+v, want %+v", hub.sent, want)
	}
}

// TestAllowTopic: a thread topic is allowed to its parties and moderators only, and only in
// canonical form; other topics are not messaging's.
func TestAllowTopic(t *testing.T) {
	h := newHarness(t)
	const id = "0b9a6b7e-7f43-4a53-9f43-2b1d3a6f1c10"
	h.repo.threads[0].ID = id
	as := func(userID, role string) context.Context {
		if userID == "" {
			return context.Background()
		}
		return auth.NewContext(context.Background(), auth.Identity{UserID: userID, Role: role})
	}
	tests := []struct {
		name  string
		ctx   context.Context
		topic string
		want  bool
	}{
		{"buyer", as(buyer, auth.RoleUser), "thread:" + id, true},
		{"seller", as(seller, auth.RoleUser), "thread:" + id, true},
		{"moderator", as(moderator, auth.RoleAdmin), "thread:" + id, true},
		{"stranger", as(stranger, auth.RoleUser), "thread:" + id, false},
		{"anonymous", as("", ""), "thread:" + id, false},
		{"upper-case ID", as(buyer, auth.RoleUser), "thread:0B9A6B7E-7F43-4A53-9F43-2B1D3A6F1C10", false},
		{"unknown thread", as(moderator, auth.RoleAdmin), "thread:1b9a6b7e-7f43-4a53-9f43-2b1d3a6f1c10", false},
		{"auction topic", as(buyer, auth.RoleUser), "auction:" + id, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := h.svc.AllowTopic(tt.ctx, tt.topic); got != tt.want {
				t.Errorf("AllowTopic(%s) = %v, want %v", tt.topic, got, tt.want)
			}
		})
	}
}
