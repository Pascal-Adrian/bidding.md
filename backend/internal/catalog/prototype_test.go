package catalog

import (
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// TestCloneForRelist shows the Prototype from the client's side: the caller doesn't know the
// concrete type, yet the clone is the same type with the same prices, and it starts over as a
// draft without the old listing's identity, review or auction window.
func TestCloneForRelist(t *testing.T) {
	starts := time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)
	tests := []struct {
		typ    ListingType
		prices Prices
	}{
		{TypeEnglishAuction, Prices{Currency: money.EUR, Start: 500000}},
		{TypeReserveAuction, Prices{Currency: money.USD, Start: 500000, Reserve: 900000}},
		{TypeBuyItNow, Prices{Currency: money.MDL, Start: 500000, BuyNow: 1200000}},
	}
	for _, tt := range tests {
		t.Run(string(tt.typ), func(t *testing.T) {
			original, err := NewListing(tt.typ, validCore(), tt.prices)
			if err != nil {
				t.Fatal(err)
			}
			// As stored and sold: an ID, approved, with an auction window.
			core := original.Core()
			core.ID, core.Status, core.CreatedAt = "11111111-1111-4111-8111-111111111111", StatusApproved, starts
			core.Description = "One owner."
			core.Schedule = Schedule{StartsAt: starts, EndsAt: starts.Add(7 * 24 * time.Hour)}
			original.setCore(core)

			clone := CloneForRelist(original)

			if typeName(clone) != typeName(original) || clone.Prices() != original.Prices() {
				t.Errorf("clone = %s %+v, want %s %+v", typeName(clone), clone.Prices(), typeName(original), original.Prices())
			}
			c := clone.Core()
			if c.ID != "" || !c.CreatedAt.IsZero() || c.Status != StatusDraft || !c.Schedule.StartsAt.IsZero() {
				t.Errorf("clone core = %+v, want a new draft without ID, date or window", c)
			}
			if c.SellerID != core.SellerID || c.Title != core.Title || c.Description != core.Description || c.CategoryID != core.CategoryID {
				t.Errorf("clone core = %+v, want the seller's choices kept", c)
			}
			// Independent: changing the clone leaves the original as it was.
			c.Title = "changed"
			clone.setCore(c)
			if original.Core().Title == "changed" || original.Core().Status != StatusApproved {
				t.Errorf("original changed with its clone: %+v", original.Core())
			}
		})
	}
}
