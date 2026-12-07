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

// Repository is the storage the catalog service needs. PostgresRepository implements it.
type Repository interface {
	// ListCategories returns every category, flat, in any order.
	ListCategories(ctx context.Context) ([]CategoryRecord, error)
	// CreateListing stores l and returns it with its ID and CreatedAt set.
	CreateListing(ctx context.Context, l Listing) (Listing, error)
	// ListingByID returns the listing, rebuilt through its type's factory, or ErrNotFound.
	ListingByID(ctx context.Context, id string) (Listing, error)
}

// ErrBrokenTree means the category rows don't form a tree: a parent that doesn't exist, a
// duplicate id, or a cycle. The schema prevents most of it; BuildTree checks anyway.
var ErrBrokenTree = errors.New("catalog: category rows don't form a tree")

var (
	ErrNotFound   = errors.New("catalog: not found")
	ErrNotAuction = errors.New("catalog: listing takes no bids")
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
