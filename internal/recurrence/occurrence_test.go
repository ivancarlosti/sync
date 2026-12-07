package recurrence

import (
	"testing"
	"time"
)

// monday is the series start the occurrence tests build on: 7 December 2026 is a
// Monday, which is also the weekday the weekly rules below repeat.
var monday = time.Date(2026, 12, 7, 10, 45, 0, 0, time.UTC)

// mustRule parses the lines of a master or fails the test.
func mustRule(t *testing.T, lines ...string) (*Rule, []time.Time) {
	t.Helper()
	rule, exdates, err := Parse(lines)
	if err != nil {
		t.Fatalf("Parse(%v) error = %v", lines, err)
	}
	return rule, exdates
}

func TestOccursAtRepeatsTheWeekdaysOfTheRule(t *testing.T) {
	rule, exdates := mustRule(t, "RRULE:FREQ=WEEKLY;BYDAY=MO,TU,TH,FR")
	cases := []struct {
		name string
		day  time.Time
		want bool
	}{
		{"the day the series starts", monday, true},
		{"the next day", monday.AddDate(0, 0, 1), true},
		{"a weekday the rule skips", monday.AddDate(0, 0, 2), false},
		{"Thursday", monday.AddDate(0, 0, 3), true},
		{"the same weekday a week later", monday.AddDate(0, 0, 7), true},
		{"a week before the series", monday.AddDate(0, 0, -7), false},
	}
	for _, testCase := range cases {
		produced, proven := OccursAt(rule, exdates, monday, testCase.day)
		if !proven {
			t.Fatalf("%s: the answer has to be proven", testCase.name)
		}
		if produced != testCase.want {
			t.Fatalf("%s: produced = %v, want %v", testCase.name, produced, testCase.want)
		}
	}
}

func TestOccursAtHonoursAnExDate(t *testing.T) {
	rule, exdates := mustRule(t, "RRULE:FREQ=WEEKLY;BYDAY=MO", "EXDATE:20261221T104500Z")
	if produced, proven := OccursAt(rule, exdates, monday, monday.AddDate(0, 0, 14)); !proven || produced {
		t.Fatalf("the excluded day: produced = %v, proven = %v", produced, proven)
	}
	if produced, proven := OccursAt(rule, exdates, monday, monday.AddDate(0, 0, 7)); !proven || !produced {
		t.Fatalf("a day that is not excluded: produced = %v, proven = %v", produced, proven)
	}
}

func TestOccursAtHonoursTheIntervalAndUntil(t *testing.T) {
	rule, exdates := mustRule(t, "RRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=MO;UNTIL=20270104T104500Z")
	cases := []struct {
		name string
		day  time.Time
		want bool
	}{
		{"the week the interval skips", monday.AddDate(0, 0, 7), false},
		{"the week the interval selects", monday.AddDate(0, 0, 14), true},
		{"the UNTIL day itself", monday.AddDate(0, 0, 28), true},
		{"a selected week after UNTIL", monday.AddDate(0, 0, 42), false},
	}
	for _, testCase := range cases {
		produced, proven := OccursAt(rule, exdates, monday, testCase.day)
		if !proven || produced != testCase.want {
			t.Fatalf("%s: produced = %v, proven = %v, want %v", testCase.name, produced, proven, testCase.want)
		}
	}
}

func TestOccursAtCountsTheOccurrencesOfACountRule(t *testing.T) {
	rule, exdates := mustRule(t, "RRULE:FREQ=WEEKLY;BYDAY=MO,TU;COUNT=3")
	cases := []struct {
		name string
		day  time.Time
		want bool
	}{
		{"the first occurrence", monday, true},
		{"the second one", monday.AddDate(0, 0, 1), true},
		{"the last one", monday.AddDate(0, 0, 7), true},
		{"one past COUNT", monday.AddDate(0, 0, 8), false},
	}
	for _, testCase := range cases {
		produced, proven := OccursAt(rule, exdates, monday, testCase.day)
		if !proven || produced != testCase.want {
			t.Fatalf("%s: produced = %v, proven = %v, want %v", testCase.name, produced, proven, testCase.want)
		}
	}
}

func TestOccursAtHandlesADailyRule(t *testing.T) {
	rule, exdates := mustRule(t, "RRULE:FREQ=DAILY;INTERVAL=2")
	if produced, proven := OccursAt(rule, exdates, monday, monday.AddDate(0, 0, 2)); !proven || !produced {
		t.Fatalf("the second day of a two-day interval: produced = %v, proven = %v", produced, proven)
	}
	if produced, proven := OccursAt(rule, exdates, monday, monday.AddDate(0, 0, 1)); !proven || produced {
		t.Fatalf("the day the interval skips: produced = %v, proven = %v", produced, proven)
	}
}

// TestOccursAtLeavesWhatItCannotProveAlone is the guard that keeps a guess from
// deleting an event: everything the matcher cannot resolve answers proven=false.
func TestOccursAtLeavesWhatItCannotProveAlone(t *testing.T) {
	monthly, _ := mustRule(t, "RRULE:FREQ=MONTHLY;BYMONTHDAY=7")
	ordinal, _ := mustRule(t, "RRULE:FREQ=WEEKLY;BYDAY=2TU")
	cases := []struct {
		name string
		rule *Rule
	}{
		{"no rule", nil},
		{"a monthly rule", monthly},
		{"an ordinal weekday", ordinal},
	}
	for _, testCase := range cases {
		produced, proven := OccursAt(testCase.rule, nil, monday, monday.AddDate(0, 0, 7))
		if proven || produced {
			t.Fatalf("%s: produced = %v, proven = %v, want an unproven answer", testCase.name, produced, proven)
		}
	}
}
