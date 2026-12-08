package catalog

import (
	"fmt"
	"time"
	_ "time/tzdata" // embeds the time zone database, so Europe/Chisinau loads on distroless too
)

// Schedule is when a listing's auction runs. The seller proposes it with the listing (the sell
// form pre-fills DefaultSchedule), the admin confirms or changes it on approval, and the
// auction module copies it into the auction (ListingApproved). The zero Schedule means "no
// proposal": approval then uses DefaultSchedule. Every listing type gets one, buy-it-now
// included.
type Schedule struct {
	StartsAt time.Time
	EndsAt   time.Time
}

// Limits of a schedule.
const (
	MinAuctionDuration = 24 * time.Hour
	MaxAuctionDuration = 14 * 24 * time.Hour
	MaxStartLead       = 30 * 24 * time.Hour // the start is at most this far ahead

	defaultStartHour = 18 // local time in Chisinau
	defaultDays      = 7
)

// chisinau is the time zone of the default start hour. With time/tzdata embedded it always
// loads; the fixed EET offset is only a guard.
var chisinau = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Chisinau")
	if err != nil {
		return time.FixedZone("EET", 2*60*60)
	}
	return loc
}()

// IsZero reports whether no schedule was set.
func (s Schedule) IsZero() bool { return s.StartsAt.IsZero() && s.EndsAt.IsZero() }

// UTC returns the schedule with both times in UTC, as it is stored.
func (s Schedule) UTC() Schedule { return Schedule{StartsAt: s.StartsAt.UTC(), EndsAt: s.EndsAt.UTC()} }

// DefaultSchedule starts at 18:00 Chisinau time on the day after now and runs for 7 days
// (ending at 18:00 local time too, also across a daylight-saving change).
func DefaultSchedule(now time.Time) Schedule {
	local := now.In(chisinau)
	start := time.Date(local.Year(), local.Month(), local.Day()+1, defaultStartHour, 0, 0, 0, chisinau)
	return Schedule{StartsAt: start.UTC(), EndsAt: start.AddDate(0, 0, defaultDays).UTC()}
}

// checkScheduleShape checks the rules that don't depend on the time of day: both times or
// neither, and a duration within the limits. The factories run it, also when a stored listing
// is loaded, so it must not look at the clock (a start in the past is fine for a stored row).
func checkScheduleShape(s Schedule, errs ValidationError) {
	switch {
	case s.IsZero():
	case s.StartsAt.IsZero():
		errs["startsAt"] = "is required when endsAt is set"
	case s.EndsAt.IsZero():
		errs["endsAt"] = "is required when startsAt is set"
	default:
		if d := s.EndsAt.Sub(s.StartsAt); d < MinAuctionDuration || d > MaxAuctionDuration {
			errs["endsAt"] = fmt.Sprintf("must be %s to %s after startsAt",
				formatDays(MinAuctionDuration), formatDays(MaxAuctionDuration))
		}
	}
}

// CheckScheduleStart checks a schedule that is being set now (by the seller or the admin): the
// start must be in the future and at most MaxStartLead ahead. The zero Schedule passes.
func CheckScheduleStart(s Schedule, now time.Time, errs ValidationError) {
	switch {
	case s.StartsAt.IsZero():
	case !s.StartsAt.After(now):
		errs["startsAt"] = "must be in the future"
	case s.StartsAt.Sub(now) > MaxStartLead:
		errs["startsAt"] = fmt.Sprintf("must be at most %s ahead", formatDays(MaxStartLead))
	}
}

// formatDays writes a whole number of days ("1 day", "14 days").
func formatDays(d time.Duration) string {
	n := int(d / (24 * time.Hour))
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}
