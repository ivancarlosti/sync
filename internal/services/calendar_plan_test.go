package services

import (
	"testing"
	"time"

	"github.com/ivancarlosti/sync/internal/models"
	"github.com/ivancarlosti/sync/internal/providers"
)

func planEvent(summary string, start time.Time, updated time.Time) *providers.CalendarEvent {
	return &providers.CalendarEvent{
		UID:       "event@example.com",
		Summary:   summary,
		Start:     start,
		End:       start.Add(time.Hour),
		UpdatedAt: updated,
	}
}

func planLink(sourceFingerprint, destFingerprint string) *models.CalendarEventLink {
	return &models.CalendarEventLink{
		UID:               "event@example.com",
		SourceFingerprint: sourceFingerprint,
		DestFingerprint:   destFingerprint,
	}
}

func TestDecideCreatesTheDestinationOfANewSourceEvent(t *testing.T) {
	decision := decide(planInput{
		Source:            planEvent("Standup", time.Now(), time.Time{}),
		SourceFingerprint: "src",
	})
	if decision.Action != actionCreateDest {
		t.Fatalf("action = %s, want %s", decision.Action, actionCreateDest)
	}
}

func TestDecideLeavesAnUnchangedPairAlone(t *testing.T) {
	decision := decide(planInput{
		Link:              planLink("same", "same"),
		Source:            planEvent("Standup", time.Now(), time.Time{}),
		Destination:       planEvent("Standup", time.Now(), time.Time{}),
		SourceFingerprint: "same",
		DestFingerprint:   "same",
	})
	if decision.Action != actionUnchanged {
		t.Fatalf("action = %s, want %s", decision.Action, actionUnchanged)
	}
}

func TestDecideWritesASourceEditToTheDestination(t *testing.T) {
	decision := decide(planInput{
		Link:              planLink("before", "same"),
		Source:            planEvent("Standup v2", time.Now(), time.Time{}),
		Destination:       planEvent("Standup", time.Now(), time.Time{}),
		SourceFingerprint: "after",
		DestFingerprint:   "same",
		Backward:          true,
	})
	if decision.Action != actionUpdateDest {
		t.Fatalf("action = %s, want %s", decision.Action, actionUpdateDest)
	}
}

func TestDecideIgnoresADestinationEditOfAOneWayJob(t *testing.T) {
	decision := decide(planInput{
		Link:              planLink("same", "before"),
		Source:            planEvent("Standup", time.Now(), time.Time{}),
		Destination:       planEvent("Standup", time.Now(), time.Time{}),
		SourceFingerprint: "same",
		DestFingerprint:   "after",
	})
	if decision.Action != actionUnchanged {
		t.Fatalf("action = %s, want %s (a one-way job must not revert a destination edit)", decision.Action, actionUnchanged)
	}
}

func TestDecideWritesADestinationEditBackWhenBidirectional(t *testing.T) {
	decision := decide(planInput{
		Link:              planLink("same", "before"),
		Source:            planEvent("Standup", time.Now(), time.Time{}),
		Destination:       planEvent("Standup", time.Now(), time.Time{}),
		SourceFingerprint: "same",
		DestFingerprint:   "after",
		Backward:          true,
	})
	if decision.Action != actionUpdateSource {
		t.Fatalf("action = %s, want %s", decision.Action, actionUpdateSource)
	}
}

func TestDecideStopsOnAnIdenticalEditOnBothSides(t *testing.T) {
	decision := decide(planInput{
		Link:              planLink("before", "before"),
		Source:            planEvent("Standup", time.Now(), time.Time{}),
		Destination:       planEvent("Standup", time.Now(), time.Time{}),
		SourceFingerprint: "after",
		DestFingerprint:   "after",
	})
	if decision.Action != actionUnchanged {
		t.Fatalf("action = %s, want %s", decision.Action, actionUnchanged)
	}
}

func TestDecideResolvesNewestWinsByTheModificationStamp(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	older := start.Add(-time.Hour)
	newer := start.Add(time.Hour)

	decision := decide(planInput{
		Link:              planLink("before", "before"),
		Source:            planEvent("Source", start, newer),
		Destination:       planEvent("Destination", start, older),
		SourceFingerprint: "source-after",
		DestFingerprint:   "dest-after",
		Policy:            models.ConflictNewestWins,
		Backward:          true,
	})
	if decision.Action != actionUpdateDest {
		t.Fatalf("action = %s, want %s", decision.Action, actionUpdateDest)
	}

	decision = decide(planInput{
		Link:              planLink("before", "before"),
		Source:            planEvent("Source", start, older),
		Destination:       planEvent("Destination", start, newer),
		SourceFingerprint: "source-after",
		DestFingerprint:   "dest-after",
		Policy:            models.ConflictNewestWins,
		Backward:          true,
	})
	if decision.Action != actionUpdateSource {
		t.Fatalf("action = %s, want %s", decision.Action, actionUpdateSource)
	}
}

func TestDecideReportsAConflictWhenNoStampCanDecideIt(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	decision := decide(planInput{
		Link:              planLink("before", "before"),
		Source:            planEvent("Source", start, time.Time{}),
		Destination:       planEvent("Destination", start, time.Time{}),
		SourceFingerprint: "source-after",
		DestFingerprint:   "dest-after",
		Policy:            models.ConflictNewestWins,
		Backward:          true,
	})
	if decision.Action != actionConflict {
		t.Fatalf("action = %s, want %s", decision.Action, actionConflict)
	}
}

func TestDecideHonoursSourceWinsAndSkip(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	base := planInput{
		Link:              planLink("before", "before"),
		Source:            planEvent("Source", start, start),
		Destination:       planEvent("Destination", start, start),
		SourceFingerprint: "source-after",
		DestFingerprint:   "dest-after",
		Backward:          true,
	}

	sourceWins := base
	sourceWins.Policy = models.ConflictSourceWins
	if got := decide(sourceWins).Action; got != actionUpdateDest {
		t.Fatalf("source_wins action = %s, want %s", got, actionUpdateDest)
	}

	skip := base
	skip.Policy = models.ConflictSkip
	if got := decide(skip).Action; got != actionConflict {
		t.Fatalf("skip action = %s, want %s", got, actionConflict)
	}
}

func TestDecidePropagatesADestinationDeletion(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "same")
	link.DestinationStart = start

	withDelete := planInput{
		Link:              link,
		Source:            planEvent("Standup", start, start),
		SourceFingerprint: "same",
		DestInWindow:      true,
		Backward:          true,
		DeleteMissing:     true,
	}
	if got := decide(withDelete).Action; got != actionDeleteSource {
		t.Fatalf("deleting action = %s, want %s", got, actionDeleteSource)
	}

	withRecreate := withDelete
	withRecreate.DeleteMissing = false
	if got := decide(withRecreate).Action; got != actionCreateDest {
		t.Fatalf("recreating action = %s, want %s", got, actionCreateDest)
	}
}

// A one-way job has no writable source (and an .ics subscription is read-only by
// nature), so a destination copy that disappeared is restored there instead of
// being propagated back. Planning a delete_source for it is what answered
// "failed: the subscription is read-only" on every run.
func TestDecideNeverDeletesTheSourceOfAOneWayJob(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "same")
	link.DestinationStart = start

	oneWay := planInput{
		Link:              link,
		Source:            planEvent("Busy", start, start),
		SourceFingerprint: "same",
		DestInWindow:      true,
		DeleteMissing:     true,
	}
	if got := decide(oneWay).Action; got != actionCreateDest {
		t.Fatalf("action = %s, want %s (a one-way job must not write to the source)", got, actionCreateDest)
	}
}

// Propagating the deletion of a destination copy must not throw away an edit the
// operator made to the source since the last run: the destination copy is
// restored instead.
func TestDecideKeepsASourceEditedAfterItsDestinationCopyWasDeleted(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("before", "same")
	link.DestinationStart = start

	decision := decide(planInput{
		Link:              link,
		Source:            planEvent("Standup v2", start, start),
		SourceFingerprint: "after",
		DestInWindow:      true,
		Backward:          true,
		DeleteMissing:     true,
	})
	if decision.Action != actionCreateDest {
		t.Fatalf("action = %s, want %s", decision.Action, actionCreateDest)
	}
}

// The destination is the side a calendar job always writes to, so a job into the
// destination only still prunes it: an event the source no longer lists is
// removed there, which is what "delete missing events" promises.
func TestDecidePrunesTheDestinationOfAOneWayJob(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "same")
	link.SourceStart = start

	decision := decide(planInput{
		Link:            link,
		Destination:     planEvent("Busy", start, start),
		DestFingerprint: "same",
		SourceInWindow:  true,
		DeleteMissing:   true,
	})
	if decision.Action != actionDeleteDest {
		t.Fatalf("action = %s, want %s", decision.Action, actionDeleteDest)
	}
}

func TestDecideKeepsTheDestinationCopyOfAOneWayJobWithoutDeleteMissing(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "same")
	link.SourceStart = start

	decision := decide(planInput{
		Link:            link,
		Destination:     planEvent("Busy", start, start),
		DestFingerprint: "same",
		SourceInWindow:  true,
	})
	if decision.Action != actionUnchanged {
		t.Fatalf("action = %s, want %s", decision.Action, actionUnchanged)
	}
}

// A copy somebody edited next to the engine is reported, not deleted: the
// deletion the source made must not discard that edit.
func TestDecideReportsAConflictWhenTheDeletedSourceHadAnEditedDestination(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "before")
	link.SourceStart = start

	decision := decide(planInput{
		Link:            link,
		Destination:     planEvent("Busy (edited)", start, start),
		DestFingerprint: "after",
		SourceInWindow:  true,
		DeleteMissing:   true,
	})
	if decision.Action != actionConflict {
		t.Fatalf("action = %s, want %s", decision.Action, actionConflict)
	}
}

func TestDecideDoesNotMistakeAWindowEdgeForADeletion(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "same")
	link.DestinationStart = start

	decision := decide(planInput{
		Link:              link,
		Source:            planEvent("Standup", start, start),
		SourceFingerprint: "same",
		DestInWindow:      false,
		Backward:          true,
		DeleteMissing:     true,
	})
	if decision.Action != actionUnchanged {
		t.Fatalf("action = %s, want %s (a copy outside the window is not a deletion)", decision.Action, actionUnchanged)
	}
}

func TestDecideForgetsAnEventGoneFromBothSides(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "same")
	link.SourceStart = start
	link.DestinationStart = start

	decision := decide(planInput{Link: link, SourceInWindow: true, DestInWindow: true})
	if decision.Action != actionForgetLink {
		t.Fatalf("action = %s, want %s", decision.Action, actionForgetLink)
	}
}

func TestDecideAdoptsADestinationOnlyEventWhenBidirectional(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	event := planEvent("Local", start, start)

	oneWay := decide(planInput{Destination: event, DestFingerprint: "dst"})
	if oneWay.Action != actionSkip {
		t.Fatalf("one-way action = %s, want %s", oneWay.Action, actionSkip)
	}

	bidirectional := decide(planInput{Destination: event, DestFingerprint: "dst", Backward: true})
	if bidirectional.Action != actionCreateSource {
		t.Fatalf("bidirectional action = %s, want %s", bidirectional.Action, actionCreateSource)
	}
}

// A one-way job that mirrors the destination removes an event the source does not
// list even when no link recorded it: that is the only way to clean up a copy a
// previous run orphaned (or anything else left in a calendar dedicated to the
// mirror).
func TestDecideMirrorsAnUntrackedDestinationEvent(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

	decision := decide(planInput{
		Destination:       planEvent("[PepsiCo] Busy", start, start),
		DestFingerprint:   "dst",
		MirrorDestination: true,
	})
	if decision.Action != actionDeleteDest {
		t.Fatalf("action = %s, want %s", decision.Action, actionDeleteDest)
	}

	// Without the option the event is a stranger the engine leaves alone.
	off := decide(planInput{Destination: planEvent("[PepsiCo] Busy", start, start), DestFingerprint: "dst"})
	if off.Action != actionSkip {
		t.Fatalf("action = %s, want %s", off.Action, actionSkip)
	}
}

// The mirror also removes a tracked copy whose source event vanished, so it cannot
// contradict delete_missing when that switch is off.
func TestDecideMirrorsASourceDeletionWithoutDeleteMissing(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "same")
	link.SourceStart = start

	decision := decide(planInput{
		Link:              link,
		Destination:       planEvent("Busy", start, start),
		DestFingerprint:   "same",
		SourceInWindow:    true,
		MirrorDestination: true,
	})
	if decision.Action != actionDeleteDest {
		t.Fatalf("action = %s, want %s", decision.Action, actionDeleteDest)
	}
}

// Mirroring does not override the safety rule: a copy somebody edited is
// reported, not deleted.
func TestDecideKeepsAnEditedCopyWhenMirroring(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	link := planLink("same", "before")
	link.SourceStart = start

	decision := decide(planInput{
		Link:              link,
		Destination:       planEvent("Busy (edited)", start, start),
		DestFingerprint:   "after",
		SourceInWindow:    true,
		MirrorDestination: true,
	})
	if decision.Action != actionConflict {
		t.Fatalf("action = %s, want %s", decision.Action, actionConflict)
	}
}

// A job that writes back copies the event into the source instead: the mirror is a
// one-way statement, and the engine only sets it for a job that cannot write back.
func TestDecideIgnoresMirrorOnAJobThatWritesBack(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

	decision := decide(planInput{
		Destination:       planEvent("Local", start, start),
		DestFingerprint:   "dst",
		Backward:          true,
		MirrorDestination: true,
	})
	if decision.Action != actionCreateSource {
		t.Fatalf("action = %s, want %s", decision.Action, actionCreateSource)
	}
}

func TestCalendarActionReportsWhetherItMutates(t *testing.T) {
	for _, action := range []calendarAction{actionCreateDest, actionUpdateDest, actionDeleteDest, actionCreateSource, actionUpdateSource, actionDeleteSource} {
		if !action.mutating() {
			t.Fatalf("%s must be reported as mutating", action)
		}
	}
	for _, action := range []calendarAction{actionUnchanged, actionForgetLink, actionConflict, actionSkip} {
		if action.mutating() {
			t.Fatalf("%s must not be reported as mutating", action)
		}
	}
}
