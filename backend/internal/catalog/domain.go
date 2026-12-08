// Package catalog owns what is sold and how it is organised: the category tree today; listings,
// promotions and fees later.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// CategoryRecord is one row of the categories table, before it is placed in the tree.
type CategoryRecord struct {
	ID       int32
	ParentID int32 // 0 = top-level category (NULL in the database)
	Slug     string
	Name     string
	Position int32 // order among siblings
}

// Status is where a listing is in review. Stored in listings.status (enum listing_status).
// It stays a plain field: the auction module's State pattern starts after approval (ADR 0002).
//
//	draft → pending_review → approved
//	                       → rejected → (seller edits) → pending_review
type Status string

const (
	StatusDraft         Status = "draft"
	StatusPendingReview Status = "pending_review"
	StatusApproved      Status = "approved"
	StatusRejected      Status = "rejected"
)

// Editable reports whether the seller may still change or delete the listing.
func (s Status) Editable() bool { return s == StatusDraft || s == StatusRejected }

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusPendingReview, StatusApproved, StatusRejected:
		return true
	}
	return false
}

// Repository is the storage the catalog service needs. PostgresRepository implements it.
// Methods that change a listing check the seller and the status in the same statement, so a
// parallel request can't slip in between a check and the change; they return ErrNotFound when
// no row matched.
type Repository interface {
	// ListCategories returns every category, flat, in any order.
	ListCategories(ctx context.Context) ([]CategoryRecord, error)

	// CreateListing stores l as a draft and returns it with its ID, CreatedAt and Status set.
	CreateListing(ctx context.Context, l Listing) (Listing, error)
	// ListingByID returns the listing, rebuilt through its type's factory, or ErrNotFound.
	ListingByID(ctx context.Context, id string) (Listing, error)
	// UpdateListing replaces the listing's core fields and prices, if l's seller owns it and it
	// is editable.
	UpdateListing(ctx context.Context, id string, l Listing) (Listing, error)
	// DeleteListing deletes an editable listing of the seller (its photo rows go with it) and
	// returns the deleted photos, so their files can be removed. ErrNotEditable if it isn't.
	DeleteListing(ctx context.Context, id, sellerID string) ([]Photo, error)
	// SubmitListing moves an editable listing of the seller with at least minPhotos photos to
	// pending_review: ErrNotEditable if it isn't editable, a ValidationError if it has too few
	// photos. It locks the listing like the photo writes, so it can't race with them.
	SubmitListing(ctx context.Context, id, sellerID string, minPhotos int) (Listing, error)
	// ReviewListing moves a pending_review listing to approved or rejected. A non-zero sched
	// replaces the listing's auction window (approval); a zero one keeps it.
	ReviewListing(ctx context.Context, id, reviewerID string, to Status, reason string, sched Schedule) (Listing, error)
	// ListingsBySeller returns the seller's listings, newest first.
	ListingsBySeller(ctx context.Context, sellerID string) ([]Listing, error)
	// ListingsByStatus returns listings in a status, oldest submission first (at most 200).
	ListingsByStatus(ctx context.Context, status Status) ([]Listing, error)

	// The photo writes below lock the listing row and only act on an editable listing of the
	// seller (ErrNotEditable otherwise), so they can't race with each other, Submit or delete.

	// CreatePhoto stores a photo row after the listing's last photo, or ErrTooManyPhotos if
	// the listing already has maxPhotos.
	CreatePhoto(ctx context.Context, sellerID string, maxPhotos int, p Photo) (Photo, error)
	// Photos returns the listing's photos in order.
	Photos(ctx context.Context, listingID string) ([]Photo, error)
	// PhotosByListings returns the photos of each listing, in order, keyed by listing ID. A
	// listing without photos has no entry.
	PhotosByListings(ctx context.Context, listingIDs []string) (map[string][]Photo, error)
	// DeletePhoto removes the photo and closes the gap in the positions.
	DeletePhoto(ctx context.Context, listingID, sellerID, photoID string) (Photo, error)
	// ReorderPhotos sets the photos' positions to the order of photoIDs, which must be exactly
	// the listing's photos (ErrPhotosChanged if they no longer are).
	ReorderPhotos(ctx context.Context, listingID, sellerID string, photoIDs []string) error
}

// ErrBrokenTree means the category rows don't form a tree: a parent that doesn't exist, a
// duplicate id, or a cycle. The schema prevents most of it; BuildTree checks anyway.
var ErrBrokenTree = errors.New("catalog: category rows don't form a tree")

var (
	ErrNotFound   = errors.New("catalog: not found")
	ErrNotAuction = errors.New("catalog: listing takes no bids")
	// ErrNotEditable: the listing is in review or approved, so the seller can't change it.
	ErrNotEditable = errors.New("catalog: listing can't be changed in its current status")
	// ErrTooManyPhotos: the listing already has MaxPhotos photos.
	ErrTooManyPhotos = errors.New("catalog: listing has the most photos allowed")
	// ErrPhotosChanged: a photo was added or deleted while a reorder was on its way.
	ErrPhotosChanged = errors.New("catalog: the listing's photos changed")
	// ErrNotPendingReview: approve/reject on a listing that isn't waiting for review.
	ErrNotPendingReview = errors.New("catalog: listing is not waiting for review")
	// ErrVerificationRequired: the seller must verify email and phone before submitting.
	ErrVerificationRequired = errors.New("catalog: verify your email and phone first")
)

// ValidationError maps a JSON field name to what is wrong with it. It is an error.
type ValidationError map[string]string

func (e ValidationError) Error() string {
	var b strings.Builder
	b.WriteString("catalog: invalid listing:")
	for _, field := range slices.Sorted(maps.Keys(e)) { // sorted, so the message is stable
		fmt.Fprintf(&b, " %s %s;", field, e[field])
	}
	return b.String()
}

// orNil returns nil for an empty map, so callers can write `return errs.orNil()`.
// (Returning an empty ValidationError as error would be a non-nil error.)
func (e ValidationError) orNil() error {
	if len(e) == 0 {
		return nil
	}
	return e
}
