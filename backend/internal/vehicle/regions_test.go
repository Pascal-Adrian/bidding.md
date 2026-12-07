package vehicle

import (
	"slices"
	"testing"
)

func TestRegions(t *testing.T) {
	rs := Regions()
	if len(rs) != 35 { // Chișinău, Bălți, Gagauzia and 32 raions
		t.Errorf("len(Regions()) = %d, want 35", len(rs))
	}
	slugs := make([]string, len(rs))
	for i, r := range rs {
		slugs[i] = r.Slug
		if r.Name == "" {
			t.Errorf("region %q has no name", r.Slug)
		}
	}
	if !slices.IsSorted(slugs) || len(slices.Compact(slices.Clone(slugs))) != len(slugs) {
		t.Errorf("region slugs must be sorted and unique: %v", slugs)
	}
	if !slices.Contains(slugs, RegionChisinau) {
		t.Errorf("regions lack %q", RegionChisinau)
	}

	rs[0].Name = "changed"
	if Regions()[0].Name == "changed" {
		t.Error("Regions() returned the package's own slice")
	}
	if len(ChisinauSectors()) != 5 {
		t.Errorf("Chișinău has %d sectors, want 5", len(ChisinauSectors()))
	}
}
