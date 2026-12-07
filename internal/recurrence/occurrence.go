package recurrence

import (
	"sort"
	"time"
)

// OccursAt answers whether the rule of a series still produces the instant one of
// its occurrences was recorded at, and whether that answer can be proven.
//
// An occurrence the source stopped listing is only "the same occurrence, back where
// the rule puts it" when the rule still produces it: an EXDATE that names the day, a
// shorter UNTIL or a BYDAY that no longer holds its weekday means the occurrence is
// gone, and the copy belongs to the pruning rules instead of being restored.
//
// Anything outside DAILY and WEEKLY — MONTHLY, YEARLY, an ordinal BYDAY, an RDATE, a
// rule that cannot be parsed — answers proven=false, because a guess must never
// delete an event. Days are compared in UTC and the time of day is deliberately
// ignored: a series that keeps its wall clock across a daylight-saving change shifts
// its instant, which is not a different occurrence.
func OccursAt(rule *Rule, exdates []time.Time, seriesStart, instant time.Time) (produced, proven bool) {
	if rule == nil || instant.IsZero() || seriesStart.IsZero() {
		return false, false
	}
	day := utcDay(instant)
	start := utcDay(seriesStart)
	if day.Before(start) {
		return false, true
	}
	if !rule.Until.IsZero() && instant.After(rule.Until) {
		return false, true
	}
	for _, excluded := range exdates {
		if utcDay(excluded).Equal(day) {
			return false, true
		}
	}
	interval := int64(rule.Interval)
	if interval <= 0 {
		interval = 1
	}
	switch rule.Freq {
	case "DAILY":
		days := int64(day.Sub(start) / (24 * time.Hour))
		if days%interval != 0 {
			return false, true
		}
		return countAllows(rule, days/interval+1), true
	case "WEEKLY":
		return weeklyOccursAt(rule, start, day, interval)
	}
	return false, false
}

// weeklyOccursAt answers the weekly case: the day has to be one the rule names (or
// the weekday of the series start when BYDAY is absent) and it has to fall in a week
// the interval selects. The occurrence it would be counts from the series start,
// which is what resolves COUNT without expanding the rule.
func weeklyOccursAt(rule *Rule, start, day time.Time, interval int64) (produced, proven bool) {
	days := make([]int, 0, len(rule.ByDay))
	for _, entry := range rule.ByDay {
		if entry.Ordinal != 0 {
			// "The second Tuesday of the month": resolving it needs the layout of
			// the month, so the answer stays unproven.
			return false, false
		}
		index, ok := weekdayIndexByName(entry.Day)
		if !ok {
			return false, false
		}
		days = append(days, index)
	}
	startIndex := weekdayIndex(start.Weekday())
	if len(days) == 0 {
		days = append(days, startIndex)
	}
	sort.Ints(days)
	today := weekdayIndex(day.Weekday())
	position := -1
	for index, candidate := range days {
		if candidate == today {
			position = index
		}
	}
	if position < 0 {
		return false, true
	}
	weeks := int64(mondayOf(day).Sub(mondayOf(start)) / (7 * 24 * time.Hour))
	if weeks%interval != 0 {
		return false, true
	}
	// The days of the first week that fall before the series start are not
	// occurrences: the rule begins at DTSTART.
	before := 0
	for _, candidate := range days {
		if candidate < startIndex {
			before++
		}
	}
	count := weeks/interval*int64(len(days)) + int64(position-before) + 1
	if count < 1 {
		return false, true
	}
	return countAllows(rule, count), true
}

// countAllows reports whether the nth occurrence of a series still exists for a rule
// that ends after COUNT occurrences. A rule without COUNT allows every one of them.
func countAllows(rule *Rule, index int64) bool {
	return rule.Count <= 0 || index <= int64(rule.Count)
}

// weekdayIndex answers the position of a weekday inside a week numbered from Monday,
// which is how RFC 5545 orders one.
func weekdayIndex(day time.Weekday) int {
	return (int(day) + 6) % 7
}

// weekdayIndexByName answers the position of a two-letter weekday name.
func weekdayIndexByName(name string) (int, bool) {
	switch name {
	case "MO":
		return 0, true
	case "TU":
		return 1, true
	case "WE":
		return 2, true
	case "TH":
		return 3, true
	case "FR":
		return 4, true
	case "SA":
		return 5, true
	case "SU":
		return 6, true
	}
	return 0, false
}

// mondayOf answers the UTC date of the Monday that starts the week day belongs to.
func mondayOf(day time.Time) time.Time {
	return day.AddDate(0, 0, -weekdayIndex(day.Weekday()))
}

// utcDay answers the UTC date of a moment, at midnight.
func utcDay(moment time.Time) time.Time {
	year, month, day := moment.UTC().Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
