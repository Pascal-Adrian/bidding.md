package catalog

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

func validCore() Core {
	return Core{SellerID: "0b9f8a4e-7c1d-4e8a-9a51-3c2f1d0e6b7a", CategoryID: 3, Title: "  BMW 320d 2015  "}
}

func eur(minor int64) money.Money { return money.Money{Amount: minor, Currency: money.EUR} }

// TestNewListingPicksTheFactory shows the pattern from the client's side: NewListing only names
// a ListingType, and each type's factory returns its own concrete product with its own rules.
func TestNewListingPicksTheFactory(t *testing.T) {
	tests := []struct {
		typ         ListingType
		prices      Prices
		wantProduct string
		wantBuyNow  int64 // 0 = no buy-now price
	}{
		{typ: TypeEnglishAuction, prices: Prices{Start: 500000}, wantProduct: "*catalog.EnglishAuction"},
		{typ: TypeReserveAuction, prices: Prices{Start: 500000, Reserve: 900000}, wantProduct: "*catalog.ReserveAuction"},
		{typ: TypeBuyItNow, prices: Prices{Start: 500000, BuyNow: 1200000}, wantProduct: "*catalog.BuyItNow", wantBuyNow: 1200000},
	}
	for _, tt := range tests {
		t.Run(string(tt.typ), func(t *testing.T) {
			l, err := NewListing(tt.typ, validCore(), tt.prices)
			if err != nil {
				t.Fatalf("NewListing: %v", err)
			}
			if got := typeName(l); got != tt.wantProduct {
				t.Errorf("product = %s, want %s", got, tt.wantProduct)
			}
			price, ok := l.BuyNowPrice()
			if l.Type() != tt.typ || ok != (tt.wantBuyNow != 0) || price.Amount != tt.wantBuyNow {
				t.Errorf("Type() = %s, BuyNowPrice() = %v, %t; want %s, %d", l.Type(), price, ok, tt.typ, tt.wantBuyNow)
			}
			if got := ListPrice(l); got != eur(tt.prices.Start) {
				t.Errorf("ListPrice = %v, want the start price", got)
			}
			if l.Core().Title != "BMW 320d 2015" {
				t.Errorf("title = %q, want it trimmed", l.Core().Title)
			}
			// Empty currency defaults to EUR; the rest of Prices round-trips unchanged.
			want := tt.prices
			want.Currency = money.EUR
			if l.Prices() != want {
				t.Errorf("Prices() = %+v, want %+v", l.Prices(), want)
			}
		})
	}
}

func TestNewListingValidation(t *testing.T) {
	tests := []struct {
		name       string
		typ        ListingType
		core       Core
		prices     Prices
		wantFields []string
	}{
		{name: "unknown type", typ: "dutch_auction", core: validCore(), prices: Prices{Start: 1}, wantFields: []string{"type"}},
		{name: "unknown type still checks the core", typ: "", core: Core{Title: "x"}, prices: Prices{Currency: "GBP"},
			wantFields: []string{"categoryId", "currency", "sellerId", "type"}},
		{name: "english: missing start", typ: TypeEnglishAuction, core: validCore(), wantFields: []string{"startPrice"}},
		{name: "english: reserve and buy-now not allowed", typ: TypeEnglishAuction, core: validCore(),
			prices: Prices{Start: 100, Reserve: 200, BuyNow: 300}, wantFields: []string{"buyNowPrice", "reservePrice"}},
		{name: "reserve: missing reserve", typ: TypeReserveAuction, core: validCore(), prices: Prices{Start: 100}, wantFields: []string{"reservePrice"}},
		{name: "reserve: reserve not above start", typ: TypeReserveAuction, core: validCore(),
			prices: Prices{Start: 100, Reserve: 100}, wantFields: []string{"reservePrice"}},
		{name: "reserve: negative start", typ: TypeReserveAuction, core: validCore(),
			prices: Prices{Start: -5, Reserve: 100}, wantFields: []string{"startPrice"}},
		{name: "buy-now: missing both prices", typ: TypeBuyItNow, core: validCore(),
			wantFields: []string{"buyNowPrice", "startPrice"}},
		{name: "buy-now: missing buy-now price", typ: TypeBuyItNow, core: validCore(),
			prices: Prices{Start: 100}, wantFields: []string{"buyNowPrice"}},
		{name: "buy-now: not above the start", typ: TypeBuyItNow, core: validCore(),
			prices: Prices{Start: 100, BuyNow: 100}, wantFields: []string{"buyNowPrice"}},
		{name: "buy-now: no reserve with a buy-now price", typ: TypeBuyItNow, core: validCore(),
			prices: Prices{Start: 100, Reserve: 150, BuyNow: 200}, wantFields: []string{"reservePrice"}},
		{name: "buy-now: price above the maximum", typ: TypeBuyItNow, core: validCore(),
			prices: Prices{Currency: "USD", Start: 100, BuyNow: MaxPriceMinor + 1}, wantFields: []string{"buyNowPrice"}},
		{name: "reserve: start and reserve above the maximum", typ: TypeReserveAuction, core: validCore(),
			prices: Prices{Start: MaxPriceMinor + 1, Reserve: math.MaxInt64}, wantFields: []string{"reservePrice", "startPrice"}},
		{name: "bad currency", typ: TypeEnglishAuction, core: validCore(),
			prices: Prices{Currency: "RON", Start: 100}, wantFields: []string{"currency"}},
		{name: "core fields", typ: TypeEnglishAuction, core: Core{Title: "   "},
			prices: Prices{Start: 100}, wantFields: []string{"categoryId", "sellerId", "title"}},
		{name: "title too long", typ: TypeBuyItNow, core: Core{SellerID: "x", CategoryID: 1, Title: strings.Repeat("é", 121)},
			prices: Prices{Start: 50, BuyNow: 100}, wantFields: []string{"title"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewListing(tt.typ, tt.core, tt.prices)
			var verr ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("error = %v, want ValidationError", err)
			}
			if got := slices.Sorted(maps.Keys(verr)); !slices.Equal(got, tt.wantFields) {
				t.Errorf("invalid fields = %v (%v), want %v", got, verr, tt.wantFields)
			}
		})
	}
}

func TestReserveMet(t *testing.T) {
	english, _ := NewListing(TypeEnglishAuction, validCore(), Prices{Start: 500000})
	reserve, _ := NewListing(TypeReserveAuction, validCore(), Prices{Start: 500000, Reserve: 900000})
	buyNow, _ := NewListing(TypeBuyItNow, validCore(), Prices{Start: 500000, BuyNow: 1200000})

	tests := []struct {
		name    string
		listing Listing
		highBid money.Money
		want    bool
		wantErr error
	}{
		{name: "english: any bid sells", listing: english, highBid: eur(500000), want: true},
		{name: "reserve: below", listing: reserve, highBid: eur(899999), want: false},
		{name: "reserve: exactly met", listing: reserve, highBid: eur(900000), want: true},
		{name: "reserve: above", listing: reserve, highBid: eur(1000000), want: true},
		{name: "reserve: other currency", listing: reserve, highBid: money.Money{Amount: 900000, Currency: money.MDL}, wantErr: money.ErrCurrencyMismatch},
		{name: "english: other currency", listing: english, highBid: money.Money{Amount: 1, Currency: money.USD}, wantErr: money.ErrCurrencyMismatch},
		{name: "buy-now: no reserve, any bid sells", listing: buyNow, highBid: eur(500000), want: true},
		{name: "buy-now: other currency", listing: buyNow, highBid: money.Money{Amount: 1, Currency: money.USD}, wantErr: money.ErrCurrencyMismatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.listing.ReserveMet(tt.highBid)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("ReserveMet(%v) = %v, %v; want %v", tt.highBid, got, err, tt.want)
			}
		})
	}
}

// TestFactoriesRegistered keeps the registry and the factories' own Type() in step.
func TestFactoriesRegistered(t *testing.T) {
	for typ, f := range factories {
		if f.Type() != typ {
			t.Errorf("factories[%s] is the %s factory", typ, f.Type())
		}
	}
	want := []ListingType{TypeBuyItNow, TypeEnglishAuction, TypeReserveAuction}
	if got := ListingTypes(); !slices.Equal(got, want) {
		t.Errorf("ListingTypes() = %v, want %v", got, want)
	}
}

// typeName returns the concrete type behind an interface, e.g. "*catalog.BuyItNow".
func typeName(v any) string { return fmt.Sprintf("%T", v) }
