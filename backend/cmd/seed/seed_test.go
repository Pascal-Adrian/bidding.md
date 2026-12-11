package main

import (
	"slices"
	"testing"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/imageproc"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle"
)

// The seed goes through the real services, which validate everything again; these tests catch
// a broken data table before a run fails halfway through.

func TestPeopleAreUnique(t *testing.T) {
	emails, phones := map[string]bool{}, map[string]bool{}
	for _, p := range people {
		if emails[p.email] || phones[p.phone] {
			t.Errorf("%s: email or phone used twice", p.email)
		}
		emails[p.email], phones[p.phone] = true, true
	}
	if people[0].email != adminEmail {
		t.Errorf("people[0] = %s, want the moderator", people[0].email)
	}
}

func TestLots(t *testing.T) {
	if len(lots) != 30 {
		t.Fatalf("%d lots, want 30", len(lots))
	}
	regions := map[string]bool{}
	for _, r := range vehicle.Regions() {
		regions[r.Slug] = true
	}
	sectors := map[string]bool{}
	for _, r := range vehicle.ChisinauSectors() {
		sectors[r.Slug] = true
	}
	vins := map[string]bool{}
	phases := map[phase]int{}
	currencies := map[string]int{}
	for i, l := range lots {
		name := l.make + " " + l.model
		v, ok := vehicle.NormalizeVIN(vin(l, i))
		if !ok || vins[v] {
			t.Errorf("%s: VIN %q invalid or repeated", name, v)
		}
		vins[v] = true
		if l.seller < 1 || l.seller >= len(people) {
			t.Errorf("%s: seller %d is not a seeded user (or is the moderator)", name, l.seller)
		}
		if !regions[l.region] || (l.region == vehicle.RegionChisinau && !sectors[l.sector]) {
			t.Errorf("%s: region %q / sector %q", name, l.region, l.sector)
		}
		if _, ok := paint[l.color]; !ok {
			t.Errorf("%s: no paint for colour %q", name, l.color)
		}
		if _, ok := shapes[l.body]; !ok {
			t.Errorf("%s: no shape for body %q", name, l.body)
		}
		if (l.typ == catalog.TypeReserveAuction) != (l.reserve > 0) || (l.typ == catalog.TypeBuyItNow) != (l.buyNow > 0) {
			t.Errorf("%s: prices don't match type %s", name, l.typ)
		}
		if l.phase == active && (l.at <= 0 || l.at >= auctionLength) {
			t.Errorf("%s: active lots must end within the auction length, got %s", name, l.at)
		}
		if l.bids > 0 && l.phase != active {
			t.Errorf("%s: only active lots get bids", name)
		}
		phases[l.phase]++
		currencies[l.currency]++
	}
	if phases[active] == 0 || phases[upcoming] == 0 || phases[pending] == 0 {
		t.Errorf("phases %v: want some of each", phases)
	}
	if currencies["EUR"] <= currencies["USD"]+currencies["MDL"] || currencies["USD"] == 0 || currencies["MDL"] == 0 {
		t.Errorf("currencies %v: want mostly EUR, a few USD and MDL", currencies)
	}
}

func TestPhotosPassTheListingPhotoCheck(t *testing.T) {
	// One lot per body type, every picture.
	var bodies []string
	for _, l := range lots {
		if slices.Contains(bodies, l.body) {
			continue
		}
		bodies = append(bodies, l.body)
		for n := range photoCount {
			data, err := photo(l, n)
			if err != nil {
				t.Fatal(err)
			}
			// The same limits as catalog's photo check (10 MB, 480 px on the short side).
			info, err := imageproc.Check(data, imageproc.Limits{MaxBytes: catalog.MaxPhotoBytes, MinSide: 480,
				MaxPixels: 30_000_000, MaxDecodedBytes: 90_000_000})
			if err != nil {
				t.Fatalf("%s photo %d: %v", l.body, n, err)
			}
			if info.ContentType != "image/jpeg" {
				t.Errorf("%s photo %d: %s", l.body, n, info.ContentType)
			}
		}
	}
}
