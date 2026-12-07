// Package catalog owns what is sold and how it is organised: the category tree today; listings,
// promotions and fees later.
package catalog

import (
	"context"
	"errors"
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
}

// ErrBrokenTree means the category rows don't form a tree: a parent that doesn't exist, a
// duplicate id, or a cycle. The schema prevents most of it; BuildTree checks anyway.
var ErrBrokenTree = errors.New("catalog: category rows don't form a tree")
