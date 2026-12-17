package auction

import (
	"context"
	"slices"
	"testing"
	"time"
)

// TestCreateMissing: an approved listing whose ListingApproved was lost gets its auction, once.
// Right after the approval it is left to the event. A start that has passed moves to now and
// the auction keeps its length.
func TestCreateMissing(t *testing.T) {
	const week = 7 * 24 * time.Hour
	approved := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	starts := approved.Add(8 * time.Hour)
	tests := []struct {
		name      string
		status    string
		after     time.Duration // since the approval
		wantStart time.Time     // zero: no auction
	}{
		{"event may still arrive", "approved", RecoveryGrace - time.Second, time.Time{}},
		{"lost", "approved", RecoveryGrace, starts},
		{"lost, start passed", "approved", 10 * time.Hour, approved.Add(10 * time.Hour)},
		{"lost, end passed", "approved", 2 * week, approved.Add(2 * week)},
		{"not approved", "pending_review", time.Hour, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := newTestTx(t)
			ctx := context.Background()
			s := seed(t, tx)
			if _, err := tx.Exec(ctx, `UPDATE listings SET status = $2, reviewed_at = $3, auction_starts_at = $4,
				auction_ends_at = $5 WHERE id = $1`, s.listingID, tt.status, approved, starts, starts.Add(week)); err != nil {
				t.Fatal(err)
			}
			repo := NewPostgresRepository(tx)
			svc := NewService(repo, NoBids{}, &recordingBus{}, discardLogger())
			svc.now = func() time.Time { return approved.Add(tt.after) }
			for range 2 {
				if err := svc.CreateMissing(ctx); err != nil {
					t.Fatalf("CreateMissing: %v", err)
				}
			}
			a, err := repo.ByListing(ctx, s.listingID)
			if tt.wantStart.IsZero() {
				if err != ErrNotFound {
					t.Errorf("auction = %v, %v; want none", a, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("no auction: %v", err)
			}
			if d := a.Details(); a.State() != StateScheduled || !d.StartsAt.Equal(tt.wantStart) || !d.EndsAt.Equal(tt.wantStart.Add(week)) {
				t.Errorf("auction %s %s to %s, want scheduled from %s for a week", a.State(), d.StartsAt, d.EndsAt, tt.wantStart)
			}
		})
	}
}

// TestWonAndAnnounceWon: a deal is reported only after the grace, and announced again only for
// its current buyer while it is open.
func TestWonAndAnnounceWon(t *testing.T) {
	tx := newTestTx(t)
	ctx := context.Background()
	s := seed(t, tx)
	wonAt := time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO auctions (listing_id, state, starts_at, ends_at, buyer_id, price_minor,
			reserve_met, has_bids, updated_at)
		VALUES ($1, 'awaiting_completion', $2, $3, $4, 1200000, true, true, $3) RETURNING id::text`,
		s.listingID, wonAt.Add(-time.Hour), wonAt, s.bidderID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	bus := &recordingBus{}
	svc := NewService(NewPostgresRepository(tx), NoBids{}, bus, discardLogger())
	now := wonAt.Add(RecoveryGrace - time.Second)
	svc.now = func() time.Time { return now }
	find := func() (AuctionWon, bool) {
		t.Helper()
		won, err := svc.Won(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(won, func(e AuctionWon) bool { return e.AuctionID == id })
		if i < 0 {
			return AuctionWon{}, false
		}
		return won[i], true
	}
	if e, ok := find(); ok {
		t.Errorf("reported within the grace: %+v", e)
	}
	now = wonAt.Add(RecoveryGrace)
	want := AuctionWon{Ref: Ref{AuctionID: id, ListingID: s.listingID, SellerID: s.sellerID},
		BuyerID: s.bidderID, Amount: eur(1_200_000), At: now}
	if e, ok := find(); !ok || e != want {
		t.Errorf("Won = %+v, %t; want %+v", e, ok, want)
	}

	announce := func(buyer string, want bool, events ...string) {
		t.Helper()
		if ok, err := svc.AnnounceWon(ctx, id, buyer); err != nil || ok != want {
			t.Errorf("AnnounceWon = %t, %v; want %t", ok, err, want)
		}
		if got := bus.take(); !slices.Equal(got, events) {
			t.Errorf("events %v, want %v", got, events)
		}
	}
	announce(s.bidderID, true, "auction.won")
	announce(s.sellerID, false) // not this deal's buyer
	if err := svc.MarkUnsold(ctx, id, s.bidderID); err != nil {
		t.Fatal(err)
	}
	bus.take()
	announce(s.bidderID, false) // closed
}

// TestOpenAndEndedDeals: a negotiation and a sale to complete are open deals; after a back-out,
// and once unsold, the deal has ended, with the buyer who backed out. Both only after the grace.
func TestOpenAndEndedDeals(t *testing.T) {
	changed := time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		state               StateName
		backedOut           bool
		after               time.Duration
		wantOpen, wantEnded bool
	}{
		{StateNegotiation, false, RecoveryGrace, true, false},
		{StateAwaitingCompletion, false, RecoveryGrace, true, false},
		{StateAwaitingCompletion, false, RecoveryGrace - time.Second, false, false},
		{StateSold, false, RecoveryGrace, false, false},
		{StateBuyerBackedOut, true, RecoveryGrace, false, true},
		{StateUnsold, false, RecoveryGrace, false, true},
		{StateUnsold, true, RecoveryGrace, false, true},
		{StateUnsold, false, RecoveryGrace - time.Second, false, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.state), func(t *testing.T) {
			tx := newTestTx(t)
			ctx := context.Background()
			s := seed(t, tx)
			var deadline *time.Time
			if tt.state == StateNegotiation {
				d := changed.Add(NegotiationWindow)
				deadline = &d
			}
			var id string
			if err := tx.QueryRow(ctx, `INSERT INTO auctions (listing_id, state, starts_at, ends_at, buyer_id, price_minor,
					reserve_met, has_bids, deadline_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, 900000, $6, true, $7, $4) RETURNING id::text`, s.listingID, string(tt.state),
				changed.Add(-time.Hour), changed, s.bidderID, tt.state != StateNegotiation, deadline).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if tt.backedOut {
				if _, err := tx.Exec(ctx, `INSERT INTO auction_backouts (auction_id, buyer_id, by_moderator, backed_out_at)
					VALUES ($1, $2, true, $3)`, id, s.bidderID, changed); err != nil {
					t.Fatal(err)
				}
			}
			svc := NewService(NewPostgresRepository(tx), NoBids{}, &recordingBus{}, discardLogger())
			svc.now = func() time.Time { return changed.Add(tt.after) }

			open, err := svc.OpenDeals(ctx)
			if err != nil {
				t.Fatal(err)
			}
			want := OpenDeal{Ref: Ref{AuctionID: id, ListingID: s.listingID, SellerID: s.sellerID}, BuyerID: s.bidderID}
			if got := slices.Contains(open, want); got != tt.wantOpen {
				t.Errorf("open = %t, want %t", got, tt.wantOpen)
			}
			ended, err := svc.EndedDeals(ctx, []string{id})
			if err != nil {
				t.Fatal(err)
			}
			if got := len(ended) == 1; got != tt.wantEnded {
				t.Fatalf("ended = %+v, want ended: %t", ended, tt.wantEnded)
			}
			if tt.wantEnded && slices.Contains(ended[0].BackedOut, s.bidderID) != tt.backedOut {
				t.Errorf("backed out = %v, want the buyer: %t", ended[0].BackedOut, tt.backedOut)
			}
		})
	}
}
