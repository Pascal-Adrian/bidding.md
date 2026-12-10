package catalog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/imageproc"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
)

// maxReasonLen is the longest rejection reason, in characters (the database checks it too).
const maxReasonLen = 1000

// Service is the catalog's business logic: categories, the seller side of a listing that every
// listing type shares (delete, photos, submit for review) and the admin review.
type Service struct {
	repo   Repository
	store  storage.Storage
	bus    eventbus.Publisher
	logger *slog.Logger
	now    func() time.Time
	fees   *FeeSchedule

	// cleaning has one slot per photo being decoded and re-encoded (see cleanImage).
	cleaning chan struct{}
}

// NewService returns the catalog service. store keeps photo files; bus receives
// ListingApproved and ListingRejected.
func NewService(repo Repository, store storage.Storage, bus eventbus.Publisher, logger *slog.Logger) *Service {
	return &Service{
		repo: repo, store: store, bus: bus, logger: logger, now: time.Now, fees: DefaultFeeSchedule(),
		cleaning: make(chan struct{}, maxCleaning),
	}
}

// Categories returns the whole category tree as its root Group (see BuildTree).
// The table is a few rows read with one indexed query, so it is loaded per call, not cached.
func (s *Service) Categories(ctx context.Context) (*Group, error) {
	records, err := s.repo.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	root, err := BuildTree(records)
	if err != nil {
		return nil, fmt.Errorf("catalog: categories: %w", err)
	}
	return root, nil
}

// --- seller side ---

// ownListing returns the listing if sellerID owns it. Someone else's listing is ErrNotFound,
// so the API doesn't reveal which IDs exist.
func (s *Service) ownListing(ctx context.Context, id, sellerID string) (Listing, error) {
	l, err := s.repo.ListingByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if l.Core().SellerID != sellerID {
		return nil, ErrNotFound
	}
	return l, nil
}

// editableListing is ownListing plus the status check for changes.
func (s *Service) editableListing(ctx context.Context, id, sellerID string) (Listing, error) {
	l, err := s.ownListing(ctx, id, sellerID)
	if err != nil {
		return nil, err
	}
	if !l.Core().Status.Editable() {
		return nil, ErrNotEditable
	}
	return l, nil
}

// DeleteListing deletes a draft or rejected listing of the seller and its photo files.
func (s *Service) DeleteListing(ctx context.Context, id, sellerID string) error {
	if _, err := s.editableListing(ctx, id, sellerID); err != nil {
		return err
	}
	photos, err := s.repo.DeleteListing(ctx, id, sellerID)
	if err != nil {
		return err
	}
	// The rows are gone; a file that fails to delete is only wasted disk, so it is logged.
	for _, p := range photos {
		s.deleteFile(ctx, p.Key)
	}
	return nil
}

// Submit sends a draft or rejected listing to admin review. The seller must be verified
// (email and phone) and the listing needs at least MinPhotos photos.
func (s *Service) Submit(ctx context.Context, id string, seller auth.Identity) (Listing, error) {
	if _, err := s.editableListing(ctx, id, seller.UserID); err != nil {
		return nil, err
	}
	if !seller.Verified {
		return nil, ErrVerificationRequired
	}
	photos, err := s.repo.Photos(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(photos) < MinPhotos {
		return nil, ValidationError{"photos": fmt.Sprintf("add at least %d photos (now %d)", MinPhotos, len(photos))}
	}
	l, err := s.repo.SubmitListing(ctx, id, seller.UserID, MinPhotos)
	if errors.Is(err, ErrNotFound) { // changed in parallel since the checks
		return nil, ErrNotEditable
	}
	return l, err
}

// Photos returns the listing's photos with their URLs. Callers check access first.
func (s *Service) Photos(ctx context.Context, listingID string) ([]Photo, error) {
	photos, err := s.repo.Photos(ctx, listingID)
	if err != nil {
		return nil, err
	}
	for i := range photos {
		photos[i].URL = s.store.URL(photos[i].Key)
	}
	return photos, nil
}

// PhotosByListings returns the photos of several listings with their URLs, keyed by listing
// ID, in one query. Callers check access first.
func (s *Service) PhotosByListings(ctx context.Context, listingIDs []string) (map[string][]Photo, error) {
	photos, err := s.repo.PhotosByListings(ctx, listingIDs)
	if err != nil {
		return nil, err
	}
	for _, ps := range photos {
		for i := range ps {
			ps[i].URL = s.store.URL(ps[i].Key)
		}
	}
	return photos, nil
}

// AddPhoto checks the image, stores the file and appends the photo to the seller's editable
// listing.
func (s *Service) AddPhoto(ctx context.Context, listingID, sellerID string, data []byte) (Photo, error) {
	if _, err := s.editableListing(ctx, listingID, sellerID); err != nil {
		return Photo{}, err
	}
	info, err := checkImage(data)
	if err != nil {
		return Photo{}, err
	}
	existing, err := s.repo.Photos(ctx, listingID)
	if err != nil {
		return Photo{}, err
	}
	if len(existing) >= MaxPhotos { // fail before the slow cleaning; CreatePhoto checks again
		return Photo{}, errTooManyPhotos()
	}

	data, info, err = s.clean(ctx, data, info)
	if err != nil {
		return Photo{}, err
	}

	key := photoKey(listingID, info.Ext)
	if err := s.store.Put(ctx, key, bytes.NewReader(data)); err != nil {
		return Photo{}, fmt.Errorf("catalog: store photo: %w", err)
	}
	// The listing may have been submitted, or filled up, while the photo was being cleaned:
	// CreatePhoto checks both again under a lock on the listing.
	p, err := s.repo.CreatePhoto(ctx, sellerID, MaxPhotos, Photo{
		ListingID: listingID, Key: key, ContentType: info.ContentType,
		Width: info.Width, Height: info.Height, SizeBytes: len(data),
	})
	if err != nil {
		s.deleteFile(ctx, key) // no row points at the file
		if errors.Is(err, ErrTooManyPhotos) {
			return Photo{}, errTooManyPhotos()
		}
		return Photo{}, err
	}
	p.URL = s.store.URL(p.Key)
	return p, nil
}

// CopyPhotos gives a relisted car (Prototype clone, a new draft of the same seller) copies of
// the old listing's photos, in the same order. Each file is copied, so the two listings never
// share one: deleting a photo of the draft leaves the old listing's page as it was.
func (s *Service) CopyPhotos(ctx context.Context, fromListingID, toListingID, sellerID string) error {
	photos, err := s.repo.Photos(ctx, fromListingID)
	if err != nil {
		return err
	}
	for _, p := range photos {
		key := photoKey(toListingID, path.Ext(p.Key))
		if err := s.store.Copy(ctx, p.Key, key); err != nil {
			return fmt.Errorf("catalog: copy photo %s: %w", p.ID, err)
		}
		_, err := s.repo.CreatePhoto(ctx, sellerID, MaxPhotos, Photo{
			ListingID: toListingID, Key: key, ContentType: p.ContentType,
			Width: p.Width, Height: p.Height, SizeBytes: p.SizeBytes,
		})
		if err != nil {
			s.deleteFile(ctx, key)
			return err
		}
	}
	return nil
}

func errTooManyPhotos() ValidationError {
	return ValidationError{"photo": fmt.Sprintf("a listing can have at most %d photos", MaxPhotos)}
}

// clean strips the photo's metadata (cleanImage), waiting for a free slot so only
// maxCleaning photos are decoded at once. It gives up if the request is cancelled meanwhile.
func (s *Service) clean(ctx context.Context, data []byte, info imageproc.Info) ([]byte, imageproc.Info, error) {
	select {
	case s.cleaning <- struct{}{}:
		defer func() { <-s.cleaning }()
	case <-ctx.Done():
		return nil, info, ctx.Err()
	}
	return cleanImage(data, info)
}

// DeletePhoto removes a photo from the seller's editable listing, and its file.
func (s *Service) DeletePhoto(ctx context.Context, listingID, photoID, sellerID string) error {
	if _, err := s.editableListing(ctx, listingID, sellerID); err != nil {
		return err
	}
	p, err := s.repo.DeletePhoto(ctx, listingID, sellerID, photoID)
	if err != nil {
		return err
	}
	s.deleteFile(ctx, p.Key)
	return nil
}

// ReorderPhotos puts the listing's photos in the given order (first = main photo). photoIDs
// must name every photo of the listing exactly once.
func (s *Service) ReorderPhotos(ctx context.Context, listingID, sellerID string, photoIDs []string) error {
	if _, err := s.editableListing(ctx, listingID, sellerID); err != nil {
		return err
	}
	photos, err := s.repo.Photos(ctx, listingID)
	if err != nil {
		return err
	}
	current := make([]string, len(photos))
	for i, p := range photos {
		current[i] = p.ID
	}
	given := slices.Clone(photoIDs)
	slices.Sort(current)
	slices.Sort(given)
	errMismatch := ValidationError{"photoIds": "must list every photo of the listing exactly once"}
	if !slices.Equal(current, given) {
		return errMismatch
	}
	err = s.repo.ReorderPhotos(ctx, listingID, sellerID, photoIDs)
	if errors.Is(err, ErrPhotosChanged) { // a photo was added or deleted since the check above
		return errMismatch
	}
	return err
}

// --- admin review ---

// ReviewQueue returns listings in a status (default pending_review), oldest submission first.
func (s *Service) ReviewQueue(ctx context.Context, status Status) ([]Listing, error) {
	if status == "" {
		status = StatusPendingReview
	}
	if !status.Valid() {
		return nil, ValidationError{"status": "must be draft, pending_review, approved or rejected"}
	}
	return s.repo.ListingsByStatus(ctx, status)
}

// Approve publishes a pending listing and announces it with ListingApproved. sched is the
// admin's auction window; zero confirms the seller's proposal, or DefaultSchedule when the
// seller left it empty. The confirmed window must start in the future, so a proposal that has
// passed while the listing waited for review needs new times from the admin.
func (s *Service) Approve(ctx context.Context, id, reviewerID string, sched Schedule) (Listing, error) {
	l, err := s.repo.ListingByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if l.Core().Status != StatusPendingReview {
		return nil, ErrNotPendingReview
	}
	sched, err = confirmSchedule(l, sched, s.now())
	if err != nil {
		return nil, err
	}
	l, err = s.review(ctx, id, reviewerID, StatusApproved, "", sched)
	if err != nil {
		return nil, err
	}
	c := l.Core()
	s.publish(ctx, ListingApproved{
		ListingID: id, SellerID: c.SellerID, ReviewerID: reviewerID, ApprovedAt: s.now().UTC(),
		AuctionStartsAt: c.Schedule.StartsAt, AuctionEndsAt: c.Schedule.EndsAt,
	})
	return l, nil
}

// confirmSchedule picks the auction window an approval stores: the admin's, else the
// seller's, else the default.
func confirmSchedule(l Listing, admin Schedule, now time.Time) (Schedule, error) {
	sched := admin.UTC()
	if sched.IsZero() {
		sched = l.Core().Schedule
	}
	if sched.IsZero() {
		sched = DefaultSchedule(now)
	}
	errs := ValidationError{}
	checkScheduleShape(sched, errs)
	CheckScheduleStart(sched, now, errs)
	return sched, errs.orNil()
}

// Reject sends a pending listing back to the seller with a reason (ListingRejected).
func (s *Service) Reject(ctx context.Context, id, reviewerID, reason string) (Listing, error) {
	reason = strings.TrimSpace(reason)
	if msg := checkReason(reason); msg != "" {
		return nil, ValidationError{"reason": msg}
	}
	l, err := s.review(ctx, id, reviewerID, StatusRejected, reason, Schedule{})
	if err != nil {
		return nil, err
	}
	s.publish(ctx, ListingRejected{
		ListingID: id, SellerID: l.Core().SellerID, ReviewerID: reviewerID, Reason: reason, RejectedAt: s.now().UTC(),
	})
	return l, nil
}

// checkReason returns "" for a usable rejection reason (already trimmed), otherwise a message.
func checkReason(reason string) string {
	if n := utf8.RuneCountInString(reason); n == 0 || n > maxReasonLen {
		return fmt.Sprintf("must be 1 to %d characters", maxReasonLen)
	}
	return ""
}

func (s *Service) review(ctx context.Context, id, reviewerID string, to Status, reason string, sched Schedule) (Listing, error) {
	l, err := s.repo.ReviewListing(ctx, id, reviewerID, to, reason, sched)
	if errors.Is(err, ErrNotFound) {
		// Tell "no such listing" from "not waiting for review" (already reviewed, a draft…).
		if _, getErr := s.repo.ListingByID(ctx, id); getErr == nil {
			return nil, ErrNotPendingReview
		}
	}
	return l, err
}

// publish sends an event after the change is committed. Delivery is best effort (see the
// event catalog): a failure is logged and doesn't undo the review.
func (s *Service) publish(ctx context.Context, e eventbus.Event) {
	if err := s.bus.Publish(ctx, e); err != nil {
		s.logger.ErrorContext(ctx, "catalog: publish event", "event", e.EventName(), "err", err)
	}
}

func (s *Service) deleteFile(ctx context.Context, key string) {
	if err := s.store.Delete(ctx, key); err != nil {
		s.logger.WarnContext(ctx, "catalog: delete photo file", "key", key, "err", err)
	}
}
