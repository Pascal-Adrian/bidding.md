package search

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// maxPriceMinor is the largest price filter, €1 billion in cents.
const maxPriceMinor = 100_000_000_000

// maxValues caps list filters (fuel, region…); more than this is not a real search.
const maxValues = 40

// slugPattern is the shape of enum values and region slugs. Values that pass but don't exist
// simply match nothing.
var slugPattern = regexp.MustCompile(`^[a-z0-9]+([_-][a-z0-9]+)*$`)

// ParseFilters reads and validates the query string of GET /api/search. Every problem is
// reported at once, keyed by parameter name. Unknown parameters are ignored, so links with
// tracking parameters still work.
func ParseFilters(q url.Values) (Filters, error) {
	errs := ValidationError{}
	f := Filters{
		Words:       words(text(q, "q", maxQueryLen, errs)),
		Make:        text(q, "make", 40, errs),
		Model:       text(q, "model", 60, errs),
		YearMin:     number(q, "yearMin", 1900, 2100, errs),
		YearMax:     number(q, "yearMax", 1900, 2100, errs),
		PriceMinEUR: int64(number(q, "priceMin", 0, maxPriceMinor, errs)),
		PriceMaxEUR: int64(number(q, "priceMax", 0, maxPriceMinor, errs)),
		MileageMax:  number(q, "mileageMax", 0, 2_000_000, errs),
		Fuels:       list(q, "fuel", errs),
		Gearboxes:   list(q, "gearbox", errs),
		Drivetrains: list(q, "drivetrain", errs),
		Regions:     list(q, "region", errs),
		Sector:      text(q, "sector", 60, errs),
		Page:        number(q, "page", 1, MaxPage, errs),
		PageSize:    number(q, "pageSize", 1, MaxPageSize, errs),
	}

	if f.YearMin > 0 && f.YearMax > 0 && f.YearMin > f.YearMax {
		errs["yearMax"] = "must not be before yearMin"
	}
	if f.PriceMinEUR > 0 && f.PriceMaxEUR > 0 && f.PriceMinEUR > f.PriceMaxEUR {
		errs["priceMax"] = "must not be below priceMin"
	}

	switch v := strings.TrimSpace(q.Get("noReserve")); v {
	case "", "false":
	case "true":
		f.NoReserve = true
	default:
		errs["noReserve"] = "must be true or false"
	}

	switch s := Status(strings.TrimSpace(q.Get("status"))); s {
	case StatusAll, StatusLive, StatusEndingToday, StatusUpcoming, StatusResults:
		f.Status = s
	default:
		errs["status"] = "must be live, ending_today, upcoming or results"
	}

	switch s := Sort(strings.TrimSpace(q.Get("sort"))); s {
	case "":
		f.Sort = SortEndingSoonest
	case SortEndingSoonest, SortNewest, SortPriceAsc, SortPriceDesc, SortYearDesc, SortMileageAsc:
		f.Sort = s
	default:
		errs["sort"] = "must be ending_soonest, newest, price_asc, price_desc, year_desc or mileage_asc"
	}

	if f.Page == 0 {
		f.Page = 1
	}
	if f.PageSize == 0 {
		f.PageSize = DefaultPageSize
	}
	if len(errs) > 0 {
		return Filters{}, errs
	}
	return f, nil
}

// text returns a trimmed parameter of at most maxLen characters.
// The search box: at most this many characters and words (the rest of the words are ignored).
const (
	maxQueryLen   = 80
	maxQueryWords = 6
)

// words splits the search box text into lower-case words, at most maxQueryWords.
func words(s string) []string {
	w := strings.Fields(strings.ToLower(s))
	if len(w) == 0 {
		return nil
	}
	if len(w) > maxQueryWords {
		w = w[:maxQueryWords]
	}
	return w
}

func text(q url.Values, name string, maxLen int, errs ValidationError) string {
	v := strings.TrimSpace(q.Get(name))
	if len([]rune(v)) > maxLen {
		errs[name] = fmt.Sprintf("must be at most %d characters", maxLen)
		return ""
	}
	return v
}

// number returns an integer parameter in [min, max], or 0 when it is absent.
func number(q url.Values, name string, minV, maxV int, errs ValidationError) int {
	v := strings.TrimSpace(q.Get(name))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < minV || n > maxV {
		errs[name] = fmt.Sprintf("must be a whole number from %d to %d", minV, maxV)
		return 0
	}
	return n
}

// list returns the values of a repeatable parameter. Both fuel=diesel&fuel=lpg and
// fuel=diesel,lpg work; duplicates and empty items are dropped.
func list(q url.Values, name string, errs ValidationError) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range q[name] {
		for _, v := range strings.Split(raw, ",") {
			v = strings.ToLower(strings.TrimSpace(v))
			if v == "" || seen[v] {
				continue
			}
			if !slugPattern.MatchString(v) || len(v) > 40 {
				errs[name] = fmt.Sprintf("%q is not a valid value", v)
				return nil
			}
			seen[v] = true
			out = append(out, v)
		}
	}
	if len(out) > maxValues {
		errs[name] = fmt.Sprintf("at most %d values", maxValues)
		return nil
	}
	return out
}
