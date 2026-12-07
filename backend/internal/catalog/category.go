package catalog

import (
	"cmp"
	"fmt"
	"slices"
)

// Composite pattern: the category tree (Vehicles → Cars → Sedan, Hatchback, …).
//
//   - Component: Category, the interface every node implements.
//   - Leaf: *Leaf, a category without subcategories (a body type). Listings will be filed here.
//   - Composite: *Group, a category that holds child Categories (Vehicles, Cars).
//
// Callers walk the tree, search it and render it through Category alone, without asking
// whether a node is a Leaf or a Group: the recursion lives inside the two node types.

// Category is the Component: what callers can do with any node of the tree.
type Category interface {
	ID() int32
	Slug() string
	Name() string
	// Children returns the direct subcategories; nil for a Leaf.
	Children() []Category
	// Find returns the node with the given slug: this one or any descendant.
	Find(slug string) (Category, bool)
	// LeafSlugs returns the slugs of every Leaf at or under this node, in display order.
	// Search uses it to turn "cars" into "any car body type".
	LeafSlugs() []string
}

// info holds what Leaf and Group have in common. Both embed it, so its methods are promoted.
type info struct {
	id   int32
	slug string
	name string
}

func (i info) ID() int32    { return i.id }
func (i info) Slug() string { return i.slug }
func (i info) Name() string { return i.name }

// Leaf is a category with no subcategories.
type Leaf struct {
	info
}

// NewLeaf returns a leaf category.
func NewLeaf(id int32, slug, name string) *Leaf {
	return &Leaf{info{id: id, slug: slug, name: name}}
}

func (l *Leaf) Children() []Category { return nil }

func (l *Leaf) Find(slug string) (Category, bool) {
	if l.slug == slug {
		return l, true
	}
	return nil, false
}

func (l *Leaf) LeafSlugs() []string { return []string{l.slug} }

// Group is a category that contains other categories, Leaves or Groups.
type Group struct {
	info
	children []Category
}

// NewGroup returns a group with the given children (more can be added with Add).
func NewGroup(id int32, slug, name string, children ...Category) *Group {
	return &Group{info: info{id: id, slug: slug, name: name}, children: children}
}

// Add appends a child category.
func (g *Group) Add(c Category) { g.children = append(g.children, c) }

// Children returns a copy, so callers can't reorder or drop the group's children.
func (g *Group) Children() []Category { return slices.Clone(g.children) }

func (g *Group) Find(slug string) (Category, bool) {
	if g.slug == slug {
		return g, true
	}
	for _, c := range g.children {
		if found, ok := c.Find(slug); ok { // the child decides how to search itself
			return found, true
		}
	}
	return nil, false
}

func (g *Group) LeafSlugs() []string {
	var slugs []string
	for _, c := range g.children {
		slugs = append(slugs, c.LeafSlugs()...)
	}
	return slugs
}

// Compile-time checks that both node types satisfy the Component interface.
var (
	_ Category = (*Leaf)(nil)
	_ Category = (*Group)(nil)
)

// BuildTree turns the flat rows into the tree. It returns an unnamed root Group (id 0, no slug)
// whose children are the top-level categories, so the whole catalog is one Category.
// A row with children becomes a Group, a row without becomes a Leaf. Siblings are ordered
// by Position, then ID. Rows that don't form a tree give an error wrapping ErrBrokenTree.
func BuildTree(records []CategoryRecord) (*Group, error) {
	sorted := slices.Clone(records)
	slices.SortFunc(sorted, func(a, b CategoryRecord) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID))
	})

	ids := make(map[int32]bool, len(sorted))
	byParent := make(map[int32][]CategoryRecord) // parent id → children, in display order
	for _, r := range sorted {
		if r.ID == 0 || ids[r.ID] {
			return nil, fmt.Errorf("%w: invalid or duplicate id %d", ErrBrokenTree, r.ID)
		}
		ids[r.ID] = true
		byParent[r.ParentID] = append(byParent[r.ParentID], r)
	}

	root := NewGroup(0, "", "")
	placed := addChildren(root, byParent)
	// Rows under a missing parent, or in a cycle, are never reached from the root.
	if placed != len(sorted) {
		return nil, fmt.Errorf("%w: %d of %d categories are not reachable from the top level",
			ErrBrokenTree, len(sorted)-placed, len(sorted))
	}
	return root, nil
}

// addChildren adds parent's children (recursively) and returns how many nodes it added.
func addChildren(parent *Group, byParent map[int32][]CategoryRecord) int {
	placed := 0
	for _, r := range byParent[parent.id] {
		if len(byParent[r.ID]) == 0 {
			parent.Add(NewLeaf(r.ID, r.Slug, r.Name))
			placed++
			continue
		}
		g := NewGroup(r.ID, r.Slug, r.Name)
		placed += 1 + addChildren(g, byParent)
		parent.Add(g)
	}
	return placed
}
