package vehicle

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
)

// Catalog is what the vehicle service uses from the catalog module: the category tree (body
// types) and listing photos. *catalog.Service implements it.
type Catalog interface {
	Categories(ctx context.Context) (*catalog.Group, error)
	Photos(ctx context.Context, listingID string) ([]catalog.Photo, error)
	PhotosByListings(ctx context.Context, listingIDs []string) (map[string][]catalog.Photo, error)
	// CopyPhotos and DeleteListing are used by Relist.
	CopyPhotos(ctx context.Context, fromListingID, toListingID, sellerID string) error
	DeleteListing(ctx context.Context, id, sellerID string) error
}

// Auctions is what Relist needs from the auction module: record that the seller's unsold car
// was listed again (Unsold → Relisted). ErrNotRelistable when the auction isn't unsold or isn't
// the seller's. cmd/api adapts auction.Service to it.
type Auctions interface {
	Relist(ctx context.Context, listingID, sellerID string) error
}

// ErrNotRelistable: only the seller's unsold car can be listed again.
var ErrNotRelistable = errors.New("vehicle: only an unsold car can be relisted")

// CarListingView is a car listing with its photos, as the API shows it.
type CarListingView struct {
	CarListing
	Photos []catalog.Photo
}

// Service is the vehicle module's business logic.
type Service struct {
	vins     VINDecoder
	repo     Repository
	catalog  Catalog
	auctions Auctions // nil until WithAuctions: Relist then refuses
}

// WithAuctions connects the auction module for Relist and returns s.
func (s *Service) WithAuctions(a Auctions) *Service {
	s.auctions = a
	return s
}

// NewService returns the vehicle service. vins is the VIN decoder adapter (vinmock.Adapter
// until a real provider is chosen).
func NewService(vins VINDecoder, repo Repository, cat Catalog) *Service {
	return &Service{vins: vins, repo: repo, catalog: cat}
}

// PrefillFromVIN decodes the VIN and fills the builder with what the decoder knows (the sell
// form's "Autofill" button). It returns the JSON names of the fields it filled, for the form's
// "We filled in N fields from the VIN". A malformed VIN is a ValidationError and never reaches
// the provider; an unknown one is ErrVINNotFound (the seller fills the fields by hand).
func (s *Service) PrefillFromVIN(ctx context.Context, b *CarListingBuilder, vin string) ([]string, error) {
	vin, ok := NormalizeVIN(vin)
	if !ok {
		return nil, ValidationError{"vin": fmt.Sprintf("must be %d letters and digits (no I, O or Q)", vinLength)}
	}
	decoded, err := s.vins.Decode(ctx, vin)
	if err != nil {
		return nil, err
	}
	decoded.VIN = vin // the seller's VIN, whatever the provider echoed back
	return b.Prefill(decoded), nil
}

// DecodeVIN is the sell form's "Autofill" before a listing exists: it runs PrefillFromVIN on an
// empty builder and returns the car fields the decoder knew, with their JSON names. Nothing is
// stored; the form copies the values into its fields.
func (s *Service) DecodeVIN(ctx context.Context, vin string) (Car, []string, error) {
	b := NewCarListingBuilder(nil)
	filled, err := s.PrefillFromVIN(ctx, b, vin)
	if err != nil {
		return Car{}, nil, err
	}
	return b.car, filled, nil
}

// newBuilder returns a builder on the current Cars category.
func (s *Service) newBuilder(ctx context.Context) (*CarListingBuilder, error) {
	root, err := s.catalog.Categories(ctx)
	if err != nil {
		return nil, err
	}
	cars, ok := root.Find("cars")
	if !ok {
		return nil, errors.New("vehicle: category tree has no cars category")
	}
	return NewCarListingBuilder(cars), nil
}

// build runs the request through the builder for the seller.
func (s *Service) build(ctx context.Context, sellerID string, req CarListingRequest) (CarListing, error) {
	b, err := s.newBuilder(ctx)
	if err != nil {
		return CarListing{}, err
	}
	return req.apply(b).Seller(sellerID).Build()
}

// Create stores a new car listing as a draft.
func (s *Service) Create(ctx context.Context, sellerID string, req CarListingRequest) (CarListingView, error) {
	cl, err := s.build(ctx, sellerID, req)
	if err != nil {
		return CarListingView{}, err
	}
	created, err := s.repo.CreateCarListing(ctx, cl)
	if err != nil {
		return CarListingView{}, err
	}
	return CarListingView{CarListing: created}, nil
}

// Update replaces the seller's car listing while it is a draft or rejected.
func (s *Service) Update(ctx context.Context, id, sellerID string, req CarListingRequest) (CarListingView, error) {
	existing, err := s.repo.CarListingByID(ctx, id)
	if err != nil {
		return CarListingView{}, err
	}
	if existing.Listing.Core().SellerID != sellerID {
		return CarListingView{}, ErrNotFound
	}
	if !existing.Listing.Core().Status.Editable() {
		return CarListingView{}, catalog.ErrNotEditable
	}
	cl, err := s.build(ctx, sellerID, req)
	if err != nil {
		return CarListingView{}, err
	}
	updated, err := s.repo.UpdateCarListing(ctx, id, cl)
	if errors.Is(err, ErrNotFound) { // submitted or deleted in parallel since the check
		return CarListingView{}, catalog.ErrNotEditable
	}
	if err != nil {
		return CarListingView{}, err
	}
	return s.withPhotos(ctx, updated)
}

// relistFinishTimeout limits the last steps of Relist, which run even if the request is gone.
const relistFinishTimeout = 5 * time.Second

// Relist lists the seller's unsold car again (Prototype): the listing and its car are cloned
// into a new draft (CloneForRelist: same type, prices, car and description; new ID, no review,
// no auction window), the photos are copied, and the old auction moves Unsold → Relisted.
// The draft is created first and deleted again if the auction refuses (not unsold, or a
// second click) or the request is interrupted, so a failure leaves nothing behind. The seller then reviews the draft in the
// sell form, proposes a new window and submits it.
func (s *Service) Relist(ctx context.Context, listingID, sellerID string) (CarListingView, error) {
	if s.auctions == nil {
		return CarListingView{}, ErrNotRelistable
	}
	old, err := s.repo.CarListingByID(ctx, listingID)
	if err != nil {
		return CarListingView{}, err
	}
	if old.Listing.Core().SellerID != sellerID {
		return CarListingView{}, ErrNotFound
	}
	if old.Listing.Core().Status != catalog.StatusApproved { // only approved listings get auctions
		return CarListingView{}, ErrNotRelistable
	}
	created, err := s.repo.CreateCarListing(ctx, old.CloneForRelist())
	if err != nil {
		return CarListingView{}, err
	}
	newID := created.Listing.Core().ID
	err = s.catalog.CopyPhotos(ctx, listingID, newID, sellerID)
	// From here the request's cancellation is ignored (a closed tab, the API timeout): the old
	// auction and the draft must end up matching, and the cleanup must run.
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), relistFinishTimeout)
	defer cancel()
	if err == nil {
		err = s.auctions.Relist(finishCtx, listingID, sellerID)
	}
	if err != nil {
		if derr := s.catalog.DeleteListing(finishCtx, newID, sellerID); derr != nil {
			return CarListingView{}, errors.Join(err, fmt.Errorf("vehicle: delete the relist draft %s: %w", newID, derr))
		}
		return CarListingView{}, err
	}
	return s.withPhotos(ctx, created)
}

// Get returns a car listing to its seller or an admin; anyone else gets ErrNotFound.
func (s *Service) Get(ctx context.Context, id string, caller auth.Identity) (CarListingView, error) {
	cl, err := s.repo.CarListingByID(ctx, id)
	if err != nil {
		return CarListingView{}, err
	}
	if cl.Listing.Core().SellerID != caller.UserID && caller.Role != auth.RoleAdmin {
		return CarListingView{}, ErrNotFound
	}
	return s.withPhotos(ctx, cl)
}

// ListMine returns the seller's car listings with their photos, newest first.
func (s *Service) ListMine(ctx context.Context, sellerID string) ([]CarListingView, error) {
	listings, err := s.repo.CarListingsBySeller(ctx, sellerID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(listings))
	for i, cl := range listings {
		ids[i] = cl.Listing.Core().ID
	}
	photos, err := s.catalog.PhotosByListings(ctx, ids) // one query for every listing
	if err != nil {
		return nil, err
	}
	views := make([]CarListingView, len(listings))
	for i, cl := range listings {
		views[i] = CarListingView{CarListing: cl, Photos: photos[cl.Listing.Core().ID]}
	}
	return views, nil
}

func (s *Service) withPhotos(ctx context.Context, cl CarListing) (CarListingView, error) {
	photos, err := s.catalog.Photos(ctx, cl.Listing.Core().ID)
	if err != nil {
		return CarListingView{}, err
	}
	return CarListingView{CarListing: cl, Photos: photos}, nil
}
