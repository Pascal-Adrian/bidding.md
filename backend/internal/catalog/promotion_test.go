package catalog

import (
	"errors"
	"slices"
	"testing"
)

func plainCard(t *testing.T) ListingCard {
	t.Helper()
	l, err := NewListing(TypeEnglishAuction, Core{SellerID: "s", CategoryID: 3, Title: "2018 Skoda Octavia"}, Prices{Start: 500000})
	if err != nil {
		t.Fatal(err)
	}
	return NewListingCard(l)
}

func TestPromote(t *testing.T) {
	tests := []struct {
		name            string
		promos          []Promotion
		wantBadges      []Badge
		wantHighlighted bool
		wantBoost       int
		wantFee         int64
	}{
		{name: "none", promos: nil, wantBadges: nil, wantFee: 0},
		{name: "featured", promos: []Promotion{PromoFeatured},
			wantBadges: []Badge{BadgeFeatured}, wantBoost: 100, wantFee: 2000},
		{name: "highlighted", promos: []Promotion{PromoHighlighted},
			wantHighlighted: true, wantBoost: 10, wantFee: 500},
		{name: "urgent", promos: []Promotion{PromoUrgent},
			wantBadges: []Badge{BadgeUrgent}, wantBoost: 20, wantFee: 300},
		{name: "all three stack", promos: []Promotion{PromoUrgent, PromoFeatured, PromoHighlighted},
			wantBadges: []Badge{BadgeFeatured, BadgeUrgent}, wantHighlighted: true, wantBoost: 130, wantFee: 2800},
		{name: "same set in another order", promos: []Promotion{PromoHighlighted, PromoFeatured, PromoUrgent},
			wantBadges: []Badge{BadgeFeatured, BadgeUrgent}, wantHighlighted: true, wantBoost: 130, wantFee: 2800},
		{name: "duplicates charged once", promos: []Promotion{PromoFeatured, PromoFeatured},
			wantBadges: []Badge{BadgeFeatured}, wantBoost: 100, wantFee: 2000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card, err := Promote(plainCard(t), tt.promos)
			if err != nil {
				t.Fatal(err)
			}
			if card.Title() != "2018 Skoda Octavia" {
				t.Errorf("Title() = %q; decorators must pass it through", card.Title())
			}
			if !slices.Equal(card.Badges(), tt.wantBadges) {
				t.Errorf("Badges() = %v, want %v", card.Badges(), tt.wantBadges)
			}
			if card.Highlighted() != tt.wantHighlighted || card.Boost() != tt.wantBoost {
				t.Errorf("Highlighted() = %v, Boost() = %d; want %v, %d", card.Highlighted(), card.Boost(), tt.wantHighlighted, tt.wantBoost)
			}
			if fee := card.PromotionFee(); fee.Amount != tt.wantFee || fee.Currency != "EUR" {
				t.Errorf("PromotionFee() = %v, want %d EUR minor units", fee, tt.wantFee)
			}
		})
	}
}

// TestDecoratorsWrapAnyCard composes decorators by hand, in an order Promote doesn't use:
// each one only relies on the ListingCard it wraps.
func TestDecoratorsWrapAnyCard(t *testing.T) {
	card := Urgent{Featured{Urgent{plainCard(t)}}}
	if got := card.Badges(); !slices.Equal(got, []Badge{BadgeFeatured, BadgeUrgent, BadgeUrgent}) {
		t.Errorf("Badges() = %v", got)
	}
	if card.PromotionFee().Amount != 2600 || card.Boost() != 140 || card.Highlighted() {
		t.Errorf("fee %v, boost %d, highlighted %v", card.PromotionFee(), card.Boost(), card.Highlighted())
	}
}

func TestPromoteUnknown(t *testing.T) {
	var verr ValidationError
	_, err := Promote(plainCard(t), []Promotion{PromoUrgent, "bump", "gold"})
	if !errors.As(err, &verr) || verr["promotions"] != `unknown promotion "bump"` {
		t.Errorf("error = %v, want a ValidationError naming \"bump\"", err)
	}
}
