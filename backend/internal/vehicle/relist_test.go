package vehicle

import (
	"context"
	"errors"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
)

// relistRepo holds one stored car listing and records the drafts created from it.
type relistRepo struct {
	Repository // other methods unused here: calling one panics
	stored     CarListing
	created    []CarListing
}

func (r *relistRepo) CarListingByID(_ context.Context, id string) (CarListing, error) {
	if id != r.stored.Listing.Core().ID {
		return CarListing{}, ErrNotFound
	}
	return r.stored, nil
}

func (r *relistRepo) CreateCarListing(_ context.Context, cl CarListing) (CarListing, error) {
	core := cl.Listing.Core()
	core.ID = "22222222-2222-4222-8222-222222222222"
	l, err := catalog.NewListing(cl.Listing.Type(), core, cl.Listing.Prices())
	if err != nil {
		return CarListing{}, err
	}
	cl.Listing = l
	r.created = append(r.created, cl)
	return cl, nil
}

// relistCatalog records copied photos and deleted drafts.
type relistCatalog struct {
	Catalog
	copied, deleted []string
	onCopy          func() // runs during CopyPhotos (nil: nothing)
}

func (c *relistCatalog) CopyPhotos(ctx context.Context, from, to, _ string) error {
	c.copied = append(c.copied, from+"→"+to)
	if c.onCopy != nil {
		c.onCopy()
	}
	return ctx.Err()
}

func (c *relistCatalog) DeleteListing(ctx context.Context, id, _ string) error {
	if err := ctx.Err(); err != nil { // like a query on a cancelled context
		return err
	}
	c.deleted = append(c.deleted, id)
	return nil
}

func (c *relistCatalog) Photos(context.Context, string) ([]catalog.Photo, error) { return nil, nil }

type relistAuctions struct{ err error }

func (a relistAuctions) Relist(context.Context, string, string) error { return a.err }

const relistSeller = "0b9f8a4e-7c1d-4e8a-9a51-3c2f1d0e6b7a"

func soldOutListing(t *testing.T, status catalog.Status) CarListing {
	t.Helper()
	l, err := catalog.NewListing(catalog.TypeReserveAuction, catalog.Core{
		ID: "11111111-1111-4111-8111-111111111111", SellerID: relistSeller, CategoryID: 3,
		Title: "2016 VW Passat", Status: status,
	}, catalog.Prices{Start: 500000, Reserve: 900000})
	if err != nil {
		t.Fatal(err)
	}
	return CarListing{Listing: l, Car: Car{Make: "Volkswagen", Model: "Passat", Year: 2016, VIN: "WVWZZZ3CZGE123456"}}
}

func TestRelist(t *testing.T) {
	tests := []struct {
		name        string
		status      catalog.Status
		seller      string
		auctionErr  error
		wantErr     error
		wantDeleted bool // the draft was created, then removed again
	}{
		{name: "unsold car becomes a new draft", status: catalog.StatusApproved, seller: relistSeller},
		{name: "auction not unsold: draft removed", status: catalog.StatusApproved, seller: relistSeller,
			auctionErr: ErrNotRelistable, wantErr: ErrNotRelistable, wantDeleted: true},
		{name: "not the seller", status: catalog.StatusApproved, seller: "someone-else", wantErr: ErrNotFound},
		{name: "never approved", status: catalog.StatusDraft, seller: relistSeller, wantErr: ErrNotRelistable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &relistRepo{stored: soldOutListing(t, tt.status)}
			cat := &relistCatalog{}
			svc := NewService(nil, repo, cat).WithAuctions(relistAuctions{err: tt.auctionErr})

			v, err := svc.Relist(context.Background(), repo.stored.Listing.Core().ID, tt.seller)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Relist error = %v, want %v", err, tt.wantErr)
			}
			if got := len(cat.deleted) == 1; got != tt.wantDeleted {
				t.Errorf("deleted drafts = %v, want deleted: %v", cat.deleted, tt.wantDeleted)
			}
			if tt.wantErr != nil {
				return
			}
			c := v.Listing.Core()
			if c.Status != catalog.StatusDraft || c.ID == repo.stored.Listing.Core().ID {
				t.Errorf("relisted = %+v, want a new draft", c)
			}
			if v.Listing.Prices() != repo.stored.Listing.Prices() || v.Car != repo.stored.Car {
				t.Errorf("relisted prices/car changed: %+v %+v", v.Listing.Prices(), v.Car)
			}
			if len(cat.copied) != 1 {
				t.Errorf("photos copied %v, want once", cat.copied)
			}
		})
	}
}

// TestRelistInterrupted: the seller closes the tab while the photos are copied, so the request's
// context is cancelled. The half-copied draft must still be deleted.
func TestRelistInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repo := &relistRepo{stored: soldOutListing(t, catalog.StatusApproved)}
	cat := &relistCatalog{onCopy: cancel}
	svc := NewService(nil, repo, cat).WithAuctions(relistAuctions{})

	_, err := svc.Relist(ctx, repo.stored.Listing.Core().ID, relistSeller)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Relist error = %v, want context.Canceled", err)
	}
	if len(cat.deleted) != 1 {
		t.Errorf("deleted drafts = %v, want the half-copied one", cat.deleted)
	}
}
