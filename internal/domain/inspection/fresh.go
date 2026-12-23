package inspection

import "time"

const (
	// MinValidityHours is the shortest time a pass covers a sign-on.
	MinValidityHours = 1
	// MaxValidityHours is the longest: the "at least daily" floor of a site with one daily shift.
	MaxValidityHours = 24
	// DefaultValidityHours is the window of a site that sets none: a conservative reading of "after each shift"
	// for a round-the-clock site.
	DefaultValidityHours = 8
)

// ValidValidityHours reports whether hours is a window a site may set.
func ValidValidityHours(hours int) bool {
	return hours >= MinValidityHours && hours <= MaxValidityHours
}

// ValidUntil is the instant a pass at lastPassAt stops covering a sign-on: the pass plus the window. It is absent
// (false) when there is no pass or the window is not 1..24 hours.
func ValidUntil(lastPassAt *time.Time, validityHours int) (time.Time, bool) {
	if lastPassAt == nil || !ValidValidityHours(validityHours) {
		return time.Time{}, false
	}
	return lastPassAt.Add(time.Duration(validityHours) * time.Hour), true
}

// Fresh reports whether a pass at lastPassAt still covers a sign-on at now: now is strictly before the pass plus
// the window, so a sign-on exactly at the limit is stale. A unit with no pass is not fresh, and neither is any
// pass judged against a window outside 1..24 hours: a bad setting refuses rather than admits. It is judged at
// sign-on only; nothing ends a session whose pass lapses.
func Fresh(lastPassAt *time.Time, now time.Time, validityHours int) bool {
	until, ok := ValidUntil(lastPassAt, validityHours)
	return ok && now.Before(until)
}
