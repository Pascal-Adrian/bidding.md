package search

import (
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseFilters(t *testing.T) {
	q, _ := url.ParseQuery("q=+VW++Passat%20B8+a+b+c+d&make=+BMW+&model=3+Series&yearMin=2015&yearMax=2020&priceMin=500000&priceMax=2000000" +
		"&mileageMax=150000&fuel=diesel,Petrol&fuel=diesel&gearbox=automatic&drivetrain=awd&region=chisinau&sector=botanica" +
		"&noReserve=true&status=upcoming&sort=price_asc&page=2&pageSize=12&utm_source=fb")
	got, err := ParseFilters(q)
	want := Filters{
		Words: []string{"vw", "passat", "b8", "a", "b", "c"}, // lower-cased, at most 6
		Make:  "BMW", Model: "3 Series", YearMin: 2015, YearMax: 2020, PriceMinEUR: 500000, PriceMaxEUR: 2000000,
		MileageMax: 150000, Fuels: []string{"diesel", "petrol"}, Gearboxes: []string{"automatic"},
		Drivetrains: []string{"awd"}, Regions: []string{"chisinau"}, Sector: "botanica",
		NoReserve: true, Status: StatusUpcoming, Sort: SortPriceAsc, Page: 2, PageSize: 12,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ParseFilters = %+v, %v\nwant %+v", got, err, want)
	}
}

func TestParseFiltersDefaults(t *testing.T) {
	got, err := ParseFilters(url.Values{})
	want := Filters{Status: StatusAll, Sort: SortEndingSoonest, Page: 1, PageSize: DefaultPageSize}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ParseFilters(empty) = %+v, %v; want %+v", got, err, want)
	}
}

func TestParseFiltersErrors(t *testing.T) {
	tests := []struct {
		query string
		field string
	}{
		{"yearMin=old", "yearMin"},
		{"yearMin=2020&yearMax=2015", "yearMax"},
		{"priceMin=900&priceMax=100", "priceMax"},
		{"priceMax=-1", "priceMax"},
		{"mileageMax=1.5", "mileageMax"},
		{"fuel=diesel%3Bdrop", "fuel"},
		{"region=Chi%C8%99in%C4%83u", "region"}, // a name, not a slug
		{"noReserve=yes", "noReserve"},
		{"status=sold", "status"},
		{"sort=cheapest", "sort"},
		{"page=0", "page"},
		{"page=501", "page"},
		{"pageSize=100", "pageSize"},
		{"make=" + strings.Repeat("x", 41), "make"},
		{"q=" + strings.Repeat("x", 81), "q"},
	}
	for _, tt := range tests {
		q, err := url.ParseQuery(tt.query)
		if err != nil {
			t.Fatal(err)
		}
		_, err = ParseFilters(q)
		var verr ValidationError
		if !errors.As(err, &verr) || verr[tt.field] == "" {
			t.Errorf("%s: error = %v, want a problem with %s", tt.query, err, tt.field)
		}
	}
}

func TestEscapeLike(t *testing.T) {
	if got := escapeLike(`100%_a\b`); got != `100\%\_a\\b` {
		t.Errorf("escapeLike = %q", got)
	}
}
