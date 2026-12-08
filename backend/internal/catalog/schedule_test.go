package catalog

import (
	"errors"
	"testing"
	"time"
)

func TestDefaultSchedule(t *testing.T) {
	tests := []struct {
		name      string
		now       string // RFC 3339
		wantStart string
		wantEnd   string
	}{
		// Chisinau is UTC+2 in winter, UTC+3 in summer.
		{"winter evening", "2026-12-08T20:30:00Z", "2026-12-09T16:00:00Z", "2026-12-16T16:00:00Z"},
		{"just after local midnight", "2026-12-08T22:30:00Z", "2026-12-10T16:00:00Z", "2026-12-17T16:00:00Z"},
		{"summer", "2026-07-01T09:00:00Z", "2026-07-02T15:00:00Z", "2026-07-09T15:00:00Z"},
		// Clocks go forward on 29 March 2026: the end is still 18:00 local, so 1 h shorter.
		{"across a DST change", "2026-03-25T09:00:00Z", "2026-03-26T16:00:00Z", "2026-04-02T15:00:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DefaultSchedule(mustTime(t, tt.now))
			want := Schedule{StartsAt: mustTime(t, tt.wantStart), EndsAt: mustTime(t, tt.wantEnd)}
			if got != want {
				t.Errorf("DefaultSchedule = %+v, want %+v", got, want)
			}
			errs := ValidationError{}
			checkScheduleShape(got, errs)
			if len(errs) != 0 {
				t.Errorf("the default schedule fails its own rules: %v", errs)
			}
		})
	}
}

func TestScheduleRules(t *testing.T) {
	now := mustTime(t, "2026-12-08T12:00:00Z")
	day := 24 * time.Hour
	at := func(d time.Duration) time.Time { return now.Add(d) }
	tests := []struct {
		name      string
		sched     Schedule
		wantField string // "" = valid
	}{
		{"none", Schedule{}, ""},
		{"one week from tomorrow", Schedule{at(day), at(8 * day)}, ""},
		{"shortest", Schedule{at(day), at(2 * day)}, ""},
		{"longest", Schedule{at(day), at(15 * day)}, ""},
		{"start only", Schedule{StartsAt: at(day)}, "endsAt"},
		{"end only", Schedule{EndsAt: at(day)}, "startsAt"},
		{"too short", Schedule{at(day), at(day + 23*time.Hour)}, "endsAt"},
		{"too long", Schedule{at(day), at(16 * day)}, "endsAt"},
		{"end before start", Schedule{at(2 * day), at(day)}, "endsAt"},
		{"start in the past", Schedule{at(-time.Hour), at(2 * day)}, "startsAt"},
		{"start now", Schedule{now, at(2 * day)}, "startsAt"},
		{"start too far ahead", Schedule{at(31 * day), at(38 * day)}, "startsAt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs := ValidationError{}
			checkScheduleShape(tt.sched, errs)
			CheckScheduleStart(tt.sched, now, errs)
			switch {
			case tt.wantField == "" && len(errs) != 0:
				t.Errorf("errors = %v, want none", errs)
			case tt.wantField != "" && errs[tt.wantField] == "":
				t.Errorf("errors = %v, want one on %s", errs, tt.wantField)
			}
		})
	}
}

// TestConfirmSchedule: approval keeps the admin's window, else the seller's, else the default;
// buy-it-now is an auction like the others.
func TestConfirmSchedule(t *testing.T) {
	now := mustTime(t, "2026-12-08T12:00:00Z")
	day := 24 * time.Hour
	seller := Schedule{now.Add(2 * day), now.Add(9 * day)}
	admin := Schedule{now.Add(3 * day), now.Add(6 * day)}
	passed := Schedule{now.Add(-day), now.Add(6 * day)}

	auction := func(s Schedule) Listing {
		l, err := NewListing(TypeEnglishAuction, Core{SellerID: "s", CategoryID: 1, Title: "car", Schedule: s}, Prices{Start: 100})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	bin, err := NewListing(TypeBuyItNow, Core{SellerID: "s", CategoryID: 1, Title: "car"}, Prices{Start: 50, BuyNow: 100})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		listing Listing
		admin   Schedule
		want    Schedule
		wantErr string // field of the ValidationError
	}{
		{"seller's proposal", auction(seller), Schedule{}, seller, ""},
		{"admin overrides", auction(seller), admin, admin, ""},
		{"no proposal: default", auction(Schedule{}), Schedule{}, DefaultSchedule(now), ""},
		{"proposal passed in review", auction(passed), Schedule{}, Schedule{}, "startsAt"},
		{"admin fixes a passed proposal", auction(passed), admin, admin, ""},
		{"buy-it-now gets the default too", bin, Schedule{}, DefaultSchedule(now), ""},
		{"buy-it-now with the admin's window", bin, admin, admin, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := confirmSchedule(tt.listing, tt.admin, now)
			var verr ValidationError
			switch {
			case tt.wantErr != "":
				if !errors.As(err, &verr) || verr[tt.wantErr] == "" {
					t.Errorf("error = %v, want a ValidationError on %s", err, tt.wantErr)
				}
			case err != nil:
				t.Errorf("error = %v", err)
			case got != tt.want:
				t.Errorf("schedule = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
