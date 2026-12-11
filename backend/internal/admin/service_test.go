package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
)

var now = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

const (
	modID   = "11111111-1111-1111-1111-111111111111"
	userID  = "22222222-2222-2222-2222-222222222222"
	otherAd = "33333333-3333-3333-3333-333333333333"
)

// fakeRepo is an in-memory Repository.
type fakeRepo struct {
	mu      sync.Mutex
	queue   []QueueItem
	deals   []Deal
	reports map[string][]Report
	users   []User
	roles   map[string]string // user ID → role; missing = not found
	events  []LoggedEvent
	logErrs int // LogEvent fails this many times first
	gotF    UserFilter
}

func (r *fakeRepo) ReviewQueue(context.Context) ([]QueueItem, error) {
	out := make([]QueueItem, len(r.queue))
	for i, q := range r.queue {
		q.Photos = append([]string(nil), q.Photos...)
		out[i] = q
	}
	return out, nil
}

func (r *fakeRepo) Deals(context.Context) ([]Deal, error) {
	return append([]Deal(nil), r.deals...), nil
}

func (r *fakeRepo) DealReports(_ context.Context, threadID string) ([]Report, error) {
	return r.reports[threadID], nil
}

func (r *fakeRepo) Users(_ context.Context, f UserFilter) ([]User, int, error) {
	r.gotF = f
	return r.users, len(r.users), nil
}

func (r *fakeRepo) UserRole(_ context.Context, id string) (string, error) {
	role, ok := r.roles[id]
	if !ok {
		return "", ErrNotFound
	}
	return role, nil
}

func (r *fakeRepo) LogEvent(_ context.Context, name string, payload []byte, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.logErrs > 0 {
		r.logErrs--
		return errors.New("database down")
	}
	r.events = append(r.events, LoggedEvent{ID: int64(len(r.events) + 1), Name: name, Payload: payload, LoggedAt: at})
	return nil
}

func (r *fakeRepo) Events(_ context.Context, before int64, limit int) ([]LoggedEvent, error) {
	var out []LoggedEvent
	for i := len(r.events) - 1; i >= 0 && len(out) < limit; i-- {
		if before == 0 || r.events[i].ID < before {
			out = append(out, r.events[i])
		}
	}
	return out, nil
}

// fakeAccounts records suspensions.
type fakeAccounts struct {
	suspended map[string]time.Time
	err       error
}

func (a *fakeAccounts) Suspend(_ context.Context, id string, until time.Time) error {
	if a.err != nil {
		return a.err
	}
	a.suspended[id] = until
	return nil
}

func (a *fakeAccounts) Reactivate(_ context.Context, id string) error {
	if a.err != nil {
		return a.err
	}
	delete(a.suspended, id)
	return nil
}

// recordingBus remembers what was published.
type recordingBus struct{ events []eventbus.Event }

func (b *recordingBus) Publish(_ context.Context, e eventbus.Event) error {
	b.events = append(b.events, e)
	return nil
}

// urlStore turns keys into /media/ URLs; the rest of storage.Storage is never called.
type urlStore struct{ storage.Storage }

func (urlStore) URL(key string) string { return "/media/" + key }

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type harness struct {
	svc      *Service
	repo     *fakeRepo
	accounts *fakeAccounts
	bus      *recordingBus
}

func newHarness() *harness {
	h := &harness{
		repo:     &fakeRepo{roles: map[string]string{modID: "admin", userID: "user", otherAd: "admin"}, reports: map[string][]Report{}},
		accounts: &fakeAccounts{suspended: map[string]time.Time{}},
		bus:      &recordingBus{},
	}
	h.svc = NewService(h.repo, h.accounts, urlStore{}, h.bus, discardLogger())
	h.svc.now = func() time.Time { return now }
	h.svc.retryPauses = []time.Duration{time.Millisecond, time.Millisecond}
	return h
}

func TestReviewQueueAddsURLsAndChecks(t *testing.T) {
	h := newHarness()
	h.repo.queue = []QueueItem{{ListingID: "l1", StartPriceEUR: 300_00,
		Car:    Car{VIN: "WVWZZZ3CZJE123456", Year: 2020, MileageKm: 80_000},
		Photos: []string{"a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg"}}}

	items, err := h.svc.ReviewQueue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := items[0].Photos[0]; got != "/media/a.jpg" {
		t.Errorf("photo URL = %q", got)
	}
	failed := map[CheckName]bool{}
	for _, c := range items[0].Checks {
		failed[c.Name] = !c.OK
	}
	if !failed[CheckPrice] || failed[CheckVIN] || failed[CheckPhotos] || failed[CheckMileage] {
		t.Errorf("checks = %+v, want only the price to fail", items[0].Checks)
	}
}

func TestDealStatus(t *testing.T) {
	open := Deal{AuctionState: "awaiting_completion", CurrentBuyer: true}
	tests := []struct {
		name   string
		change func(d *Deal)
		want   DealStatus
	}{
		{"checklist running", func(*Deal) {}, DealInProgress},
		{"reported", func(d *Deal) { d.Reports = 1 }, DealReported},
		{"overdue", func(d *Deal) { d.OverdueAt = now }, DealOverdue},
		{"reported beats overdue", func(d *Deal) { d.Reports, d.OverdueAt = 2, now }, DealReported},
		{"negotiation", func(d *Deal) { d.AuctionState = "negotiation" }, DealNegotiation},
		{"second-chance offer", func(d *Deal) { d.AuctionState = "second_chance_offer" }, DealNegotiation},
		{"sold", func(d *Deal) { d.AuctionState, d.Reports = "sold", 1 }, DealResolved},
		{"unsold", func(d *Deal) { d.AuctionState = "unsold" }, DealResolved},
		{"thread closed", func(d *Deal) { d.ClosedAt = now }, DealResolved},
		{"buyer replaced", func(d *Deal) { d.CurrentBuyer = false }, DealResolved},
		{"buyer backed out, thread closed", func(d *Deal) { d.AuctionState, d.ClosedAt = "buyer_backed_out", now }, DealBackedOut},
		{"backed out beats reported", func(d *Deal) { d.AuctionState, d.Reports = "buyer_backed_out", 1 }, DealBackedOut},
		{"another buyer's thread while backed out", func(d *Deal) {
			d.AuctionState, d.CurrentBuyer, d.ClosedAt = "buyer_backed_out", false, now
		}, DealResolved},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := open
			tt.change(&d)
			if got := dealStatus(d); got != tt.want {
				t.Errorf("dealStatus = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestStepsDone(t *testing.T) {
	tests := []struct {
		mask      int16
		confirmed bool
		want      int
	}{{0, false, 0}, {0b0101, false, 2}, {15, false, 4}, {15, true, 5}}
	for _, tt := range tests {
		if got := StepsDone(tt.mask, tt.confirmed); got != tt.want {
			t.Errorf("StepsDone(%04b, %v) = %d, want %d", tt.mask, tt.confirmed, got, tt.want)
		}
	}
}

func TestSuspendAndReactivate(t *testing.T) {
	ctx := context.Background()
	h := newHarness()

	if err := h.svc.Suspend(ctx, modID, userID, SuspendRequest{Days: 7, Note: "  scam attempt  "}); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	want := now.Add(7 * 24 * time.Hour)
	if got := h.accounts.suspended[userID]; !got.Equal(want) {
		t.Errorf("suspended until %s, want %s", got, want)
	}
	if e, ok := h.bus.events[0].(UserSuspended); !ok || e.UserID != userID || e.ModeratorID != modID ||
		!e.Until.Equal(want) || e.Note != "scam attempt" {
		t.Errorf("published %+v", h.bus.events[0])
	}

	if err := h.svc.Reactivate(ctx, modID, userID); err != nil {
		t.Fatalf("Reactivate: %v", err)
	}
	if _, still := h.accounts.suspended[userID]; still {
		t.Error("still suspended after Reactivate")
	}
	if e, ok := h.bus.events[1].(UserReactivated); !ok || e.UserID != userID || e.ModeratorID != modID {
		t.Errorf("published %+v", h.bus.events[1])
	}
}

func TestSuspendRefused(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name   string
		target string
		req    SuspendRequest
		want   error
	}{
		{"zero days", userID, SuspendRequest{Days: 0}, ValidationError{}},
		{"31 days", userID, SuspendRequest{Days: 31}, ValidationError{}},
		{"yourself", modID, SuspendRequest{Days: 1}, ErrInvalid},
		{"another admin", otherAd, SuspendRequest{Days: 1}, ErrInvalid},
		{"unknown user", "44444444-4444-4444-4444-444444444444", SuspendRequest{Days: 1}, ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			err := h.svc.Suspend(ctx, modID, tt.target, tt.req)
			var verr ValidationError
			if _, isValidation := tt.want.(ValidationError); isValidation {
				if !errors.As(err, &verr) {
					t.Fatalf("err = %v, want a ValidationError", err)
				}
			} else if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if len(h.accounts.suspended) != 0 || len(h.bus.events) != 0 {
				t.Error("refused suspension still took effect or was published")
			}
		})
	}
	h := newHarness()
	if err := h.svc.Reactivate(ctx, modID, otherAd); !errors.Is(err, ErrInvalid) {
		t.Errorf("Reactivate(another admin) = %v, want ErrInvalid", err)
	}
}

func TestUsersFilter(t *testing.T) {
	h := newHarness()
	if _, _, err := h.svc.Users(context.Background(), UserFilter{Query: "  Ion@Mail "}); err != nil {
		t.Fatal(err)
	}
	if f := h.repo.gotF; f.Query != "ion@mail" || f.Page != 1 || f.PageSize != DefaultUserPageSize {
		t.Errorf("repo got %+v", f)
	}
	var verr ValidationError
	if _, _, err := h.svc.Users(context.Background(), UserFilter{PageSize: MaxUserPageSize + 1}); !errors.As(err, &verr) {
		t.Errorf("too big a page: %v", err)
	}
}

type sampleEvent struct {
	AuctionID string
	Amount    int64
}

func (sampleEvent) EventName() string { return "test.sample" }

type chatEvent struct{ Body string }

func (chatEvent) EventName() string { return "messaging.message_sent" }

// TestEventLog is the Observer side: the subscriber stores each event as JSON (retrying a
// failed write), leaves chat messages out, and Events pages newest first.
func TestEventLog(t *testing.T) {
	ctx := context.Background()
	h := newHarness()
	h.repo.logErrs = 1 // the first write fails once and is retried

	for _, e := range []eventbus.Event{sampleEvent{AuctionID: "a1", Amount: 1520000}, chatEvent{Body: "hi"}, sampleEvent{AuctionID: "a2"}} {
		if err := h.svc.logEvent(ctx, e); err != nil {
			t.Fatalf("logEvent(%T): %v", e, err)
		}
	}
	if len(h.repo.events) != 2 {
		t.Fatalf("logged %d events, want 2 (chat left out)", len(h.repo.events))
	}
	var got sampleEvent
	if err := json.Unmarshal(h.repo.events[0].Payload, &got); err != nil || got.Amount != 1520000 || got.AuctionID != "a1" {
		t.Errorf("payload %s → %+v, %v", h.repo.events[0].Payload, got, err)
	}
	if !h.repo.events[0].LoggedAt.Equal(now) {
		t.Errorf("logged at %s", h.repo.events[0].LoggedAt)
	}

	page, err := h.svc.Events(ctx, 0, 1)
	if err != nil || len(page) != 1 || page[0].ID != 2 {
		t.Fatalf("first page %+v, %v", page, err)
	}
	page, err = h.svc.Events(ctx, page[0].ID, 0)
	if err != nil || len(page) != 1 || page[0].ID != 1 {
		t.Fatalf("second page %+v, %v", page, err)
	}
	var verr ValidationError
	if _, err := h.svc.Events(ctx, -1, MaxEventPageSize+1); !errors.As(err, &verr) || len(verr) != 2 {
		t.Errorf("bad paging: %v", err)
	}
}

// TestSubscribeEventLog wires the subscriber to a real bus: it gets events of any name.
func TestSubscribeEventLog(t *testing.T) {
	h := newHarness()
	bus := eventbus.New(discardLogger(), 0)
	if err := h.svc.SubscribeEventLog(bus); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = bus.Publish(ctx, sampleEvent{AuctionID: "a1"})
	_ = bus.Publish(ctx, UserReactivated{UserID: userID, ModeratorID: modID, At: now})
	if err := bus.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.repo.events) != 2 || h.repo.events[1].Name != "admin.user_reactivated" {
		t.Errorf("logged %+v", h.repo.events)
	}
}
