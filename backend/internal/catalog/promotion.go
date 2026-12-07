package catalog

import (
	"fmt"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Decorator pattern: paid promotions stacked on a listing's card.
//
//   - Component: ListingCard, what search results and the home page show for a listing.
//   - ConcreteComponent: baseCard, the plain card of a listing (NewListingCard).
//   - Decorator: each promotion struct embeds a ListingCard, so it is a ListingCard and wraps one.
//   - ConcreteDecorators: Featured, Highlighted, Urgent. Each changes only what it promotes
//     and adds its fee to the fee of the card it wraps.
//
// Promotions stack in any combination (Featured(Urgent(base))…) without a type per
// combination, and the card code knows nothing about them.

// ListingCard is the Component: what a listing card shows and costs.
type ListingCard interface {
	Title() string
	// Badges are shown on the card in this order. They are keys; the frontend translates them.
	Badges() []Badge
	// Highlighted cards get a coloured background.
	Highlighted() bool
	// Boost is added to the search ranking: higher comes first.
	Boost() int
	// PromotionFee is what the seller pays for the card's promotions, in EUR.
	PromotionFee() money.Money
}

// Badge is a label key on a card.
type Badge string

const (
	BadgeFeatured Badge = "featured"
	BadgeUrgent   Badge = "urgent"
)

// Promotion fees (EUR minor units, per listing) and ranking boosts. Placeholder prices until
// the business sets them.
const (
	featuredFee    = 2000 // €20: top of search and the home page
	highlightedFee = 500  // €5: coloured card
	urgentFee      = 300  // €3: "urgent" badge

	featuredBoost    = 100
	highlightedBoost = 10
	urgentBoost      = 20
)

// baseCard is the ConcreteComponent: a listing with no promotion.
type baseCard struct {
	title string
}

// NewListingCard returns the plain card of l. Wrap it with Promote.
func NewListingCard(l Listing) ListingCard {
	return baseCard{title: l.Core().Title}
}

func (c baseCard) Title() string             { return c.title }
func (c baseCard) Badges() []Badge           { return nil }
func (c baseCard) Highlighted() bool         { return false }
func (c baseCard) Boost() int                { return 0 }
func (c baseCard) PromotionFee() money.Money { return money.Money{Currency: money.EUR} }

// Featured puts the listing at the top of search results and on the home page.
// Title and Highlighted come unchanged from the embedded card.
type Featured struct {
	ListingCard
}

func (f Featured) Badges() []Badge {
	return append([]Badge{BadgeFeatured}, f.ListingCard.Badges()...) // first badge on the card
}
func (f Featured) Boost() int { return f.ListingCard.Boost() + featuredBoost }
func (f Featured) PromotionFee() money.Money {
	return addFee(f.ListingCard.PromotionFee(), featuredFee)
}

// Highlighted gives the card a coloured background.
type Highlighted struct {
	ListingCard
}

func (h Highlighted) Highlighted() bool { return true }
func (h Highlighted) Boost() int        { return h.ListingCard.Boost() + highlightedBoost }
func (h Highlighted) PromotionFee() money.Money {
	return addFee(h.ListingCard.PromotionFee(), highlightedFee)
}

// Urgent adds an "urgent" badge, for sellers who need a quick sale.
type Urgent struct {
	ListingCard
}

func (u Urgent) Badges() []Badge {
	return append(u.ListingCard.Badges(), BadgeUrgent)
}
func (u Urgent) Boost() int                { return u.ListingCard.Boost() + urgentBoost }
func (u Urgent) PromotionFee() money.Money { return addFee(u.ListingCard.PromotionFee(), urgentFee) }

// addFee adds a promotion's fee (EUR minor units) to the fee of the card it wraps.
func addFee(m money.Money, fee int64) money.Money {
	return money.Money{Amount: m.Amount + fee, Currency: money.EUR}
}

// Promotion names a promotion a seller can buy. Stored and sent as these strings.
type Promotion string

const (
	PromoFeatured    Promotion = "featured"
	PromoHighlighted Promotion = "highlighted"
	PromoUrgent      Promotion = "urgent"
)

// promotions lists every promotion with its decorator, in the order Promote applies them.
var promotions = []struct {
	name Promotion
	wrap func(ListingCard) ListingCard
}{
	{PromoUrgent, func(c ListingCard) ListingCard { return Urgent{c} }},
	{PromoHighlighted, func(c ListingCard) ListingCard { return Highlighted{c} }},
	{PromoFeatured, func(c ListingCard) ListingCard { return Featured{c} }},
}

// Promote wraps card with the given promotions. Each promotion is applied once, however
// often it is listed, so a seller is never charged twice for it, and always in the same
// order, so the result doesn't depend on the order of the list. An unknown promotion is a
// ValidationError.
func Promote(card ListingCard, promos []Promotion) (ListingCard, error) {
	wanted := make(map[Promotion]bool, len(promos))
	for _, p := range promos {
		wanted[p] = true
	}
	for _, p := range promotions {
		if wanted[p.name] {
			card = p.wrap(card)
			delete(wanted, p.name)
		}
	}
	for _, p := range promos { // whatever is left is unknown; report the first, in input order
		if wanted[p] {
			return nil, ValidationError{"promotions": fmt.Sprintf("unknown promotion %q", p)}
		}
	}
	return card, nil
}
