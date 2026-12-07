package catalog

import (
	"errors"
	"slices"
	"testing"
)

// carTree is Vehicles → Cars → {Sedan, SUV} built by hand, plus an empty Boats group.
func carTree() *Group {
	cars := NewGroup(2, "cars", "Cars", NewLeaf(3, "sedan", "Sedan"), NewLeaf(4, "suv", "SUV"))
	return NewGroup(0, "", "", NewGroup(1, "vehicles", "Vehicles", cars), NewGroup(5, "boats", "Boats"))
}

// TestCompositeUniformTreatment shows the point of the pattern: Find and LeafSlugs are called
// the same way on the root, a group or a leaf, and each node handles the recursion itself.
func TestCompositeUniformTreatment(t *testing.T) {
	root := carTree()

	tests := []struct {
		slug       string
		wantName   string
		wantLeaves []string
	}{
		{slug: "vehicles", wantName: "Vehicles", wantLeaves: []string{"sedan", "suv"}},
		{slug: "cars", wantName: "Cars", wantLeaves: []string{"sedan", "suv"}},
		{slug: "suv", wantName: "SUV", wantLeaves: []string{"suv"}},
		{slug: "boats", wantName: "Boats", wantLeaves: nil}, // a group with no children yet
	}
	for _, tt := range tests {
		t.Run(tt.slug, func(t *testing.T) {
			c, ok := root.Find(tt.slug)
			if !ok {
				t.Fatalf("Find(%q) found nothing", tt.slug)
			}
			if c.Name() != tt.wantName || c.Slug() != tt.slug {
				t.Errorf("Find(%q) = %s/%s, want %s/%s", tt.slug, c.Slug(), c.Name(), tt.slug, tt.wantName)
			}
			if got := c.LeafSlugs(); !slices.Equal(got, tt.wantLeaves) {
				t.Errorf("%s.LeafSlugs() = %v, want %v", tt.slug, got, tt.wantLeaves)
			}
		})
	}

	if _, ok := root.Find("pickup"); ok {
		t.Error(`Find("pickup") found a node that isn't in the tree`)
	}
	if got := root.LeafSlugs(); !slices.Equal(got, []string{"sedan", "suv"}) {
		t.Errorf("root.LeafSlugs() = %v, want [sedan suv]", got)
	}
}

func TestLeafHasNoChildren(t *testing.T) {
	if got := NewLeaf(3, "sedan", "Sedan").Children(); got != nil {
		t.Errorf("Leaf.Children() = %v, want nil", got)
	}
}

func TestGroupChildrenIsACopy(t *testing.T) {
	g := NewGroup(2, "cars", "Cars", NewLeaf(3, "sedan", "Sedan"))
	g.Children()[0] = NewLeaf(9, "hacked", "Hacked")
	if g.Children()[0].Slug() != "sedan" {
		t.Error("changing the slice from Children() changed the group")
	}
}

func TestBuildTree(t *testing.T) {
	// Deliberately out of order: children before parents, positions not matching ids.
	records := []CategoryRecord{
		{ID: 4, ParentID: 2, Slug: "hatchback", Name: "Hatchback", Position: 1},
		{ID: 3, ParentID: 2, Slug: "sedan", Name: "Sedan", Position: 0},
		{ID: 5, ParentID: 2, Slug: "suv", Name: "SUV", Position: 1}, // same position: id decides
		{ID: 2, ParentID: 1, Slug: "cars", Name: "Cars"},
		{ID: 1, Slug: "vehicles", Name: "Vehicles"},
	}
	root, err := BuildTree(records)
	if err != nil {
		t.Fatalf("BuildTree: %v", err)
	}

	top := root.Children()
	if len(top) != 1 || top[0].Slug() != "vehicles" {
		t.Fatalf("top level = %v, want [vehicles]", slugs(top))
	}
	cars, _ := root.Find("cars")
	if _, ok := cars.(*Group); !ok {
		t.Errorf("cars is %T, want *Group (it has children)", cars)
	}
	sedan, _ := root.Find("sedan")
	if _, ok := sedan.(*Leaf); !ok {
		t.Errorf("sedan is %T, want *Leaf (it has no children)", sedan)
	}
	if got, want := slugs(cars.Children()), []string{"sedan", "hatchback", "suv"}; !slices.Equal(got, want) {
		t.Errorf("cars children = %v, want %v (by position, then id)", got, want)
	}
}

func TestBuildTreeEmpty(t *testing.T) {
	root, err := BuildTree(nil)
	if err != nil || len(root.Children()) != 0 {
		t.Errorf("BuildTree(nil) = %v children, %v; want an empty root", len(root.Children()), err)
	}
}

func TestBuildTreeBroken(t *testing.T) {
	tests := []struct {
		name    string
		records []CategoryRecord
	}{
		{name: "missing parent", records: []CategoryRecord{
			{ID: 1, Slug: "vehicles"}, {ID: 2, ParentID: 99, Slug: "cars"},
		}},
		{name: "cycle", records: []CategoryRecord{
			{ID: 1, Slug: "vehicles"}, {ID: 2, ParentID: 3, Slug: "a"}, {ID: 3, ParentID: 2, Slug: "b"},
		}},
		{name: "self parent", records: []CategoryRecord{{ID: 1, ParentID: 1, Slug: "loop"}}},
		{name: "duplicate id", records: []CategoryRecord{{ID: 1, Slug: "a"}, {ID: 1, Slug: "b"}}},
		{name: "zero id", records: []CategoryRecord{{ID: 0, Slug: "a"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := BuildTree(tt.records); !errors.Is(err, ErrBrokenTree) {
				t.Errorf("BuildTree error = %v, want ErrBrokenTree", err)
			}
		})
	}
}

func slugs(cs []Category) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Slug()
	}
	return out
}
