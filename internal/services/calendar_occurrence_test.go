package services

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ivancarlosti/sync/internal/models"
	"github.com/ivancarlosti/sync/internal/providers"
)

// occurrenceCase describes which pieces of a series an occurrence test lists: the
// source stopped publishing the override that named the occurrence, so only the
// series master (when it still exists) and the destination copy are left.
type occurrenceCase struct {
	sourceMaster      bool
	destinationMaster bool
	destinationCopy   bool
	masterLink        bool
	occurrenceLink    bool
	// rule overrides the instant the rule gives the occurrence (default: in two
	// days), copyStart overrides where the destination copy sits (default: the
	// rule instant plus three hours, i.e. the source moved it before dropping the
	// override) and recordedDest overrides the destination fingerprint the link
	// remembers.
	rule         time.Time
	copyStart    time.Time
	recordedDest string
}

// defaultRuleInstant answers the Monday the fixtures schedule their series on. The
// rule of the fixture repeats Monday, so an instant on another weekday would read as
// one the series no longer produces.
func defaultRuleInstant() time.Time {
	moment := time.Now().UTC().Add(48 * time.Hour)
	offset := (8 - int(moment.Weekday())) % 7
	return moment.AddDate(0, 0, offset).Truncate(time.Second)
}

// newOccurrenceEngine builds the pairing: one weekly master, one occurrence the
// source moved and then stopped listing, and the destination copy of it, recorded
// under the compound key of the rule instant.
func newOccurrenceEngine(t *testing.T, job *models.CalendarJob, c occurrenceCase) (*calendarEngine, *seriesProvider, string, time.Time, string) {
	t.Helper()
	rule := c.rule
	if rule.IsZero() {
		rule = defaultRuleInstant()
	}
	moved := c.copyStart
	if moved.IsZero() {
		moved = rule.Add(3 * time.Hour)
	}
	key := "series@example.com" + seriesKeySeparator + rule.Format(time.RFC3339)
	source := providers.CalendarEvent{
		ID: "source-master", UID: "series@example.com", Summary: "Standup",
		Start: rule, End: rule.Add(30 * time.Minute), TimeZone: "UTC",
		FreeBusy: providers.FreeBusyBusy, Recurring: true, Kind: providers.EventKindMaster,
		Recurrence: []string{"RRULE:FREQ=WEEKLY;BYDAY=MO"},
	}
	copiedID := "dest-master_" + rule.UTC().Format("20060102T150405Z")
	copied := providers.CalendarEvent{
		ID: copiedID, UID: "series@example.com", Summary: "Standup",
		Start: moved, End: moved.Add(30 * time.Minute), TimeZone: "UTC",
		FreeBusy: providers.FreeBusyBusy, Recurring: true, Kind: providers.EventKindException,
		SeriesID: "dest-master", OriginalStart: rule,
	}
	destinationMaster := source
	destinationMaster.ID = "dest-master"

	var sources, targets []providers.CalendarEvent
	if c.sourceMaster {
		sources = append(sources, source)
	}
	if c.destinationMaster {
		targets = append(targets, destinationMaster)
	}
	if c.destinationCopy {
		targets = append(targets, copied)
	}
	engine, writer := newSeriesEngine(job, sources, targets)
	if c.masterLink {
		engine.links["series@example.com"] = models.CalendarEventLink{
			JobID: job.ID, UID: "series@example.com",
			SourceEventID: "source-master", DestinationEventID: "dest-master",
			SourceStart: rule, DestinationStart: rule,
			SourceFingerprint: providers.EventFingerprint(source),
			DestFingerprint:   providers.EventFingerprint(destinationMaster),
		}
	}
	if c.occurrenceLink {
		recorded := c.recordedDest
		if recorded == "" {
			recorded = providers.EventFingerprint(copied)
		}
		engine.links[key] = models.CalendarEventLink{
			JobID: job.ID, UID: key,
			SourceEventID: "source-master", DestinationEventID: copiedID,
			SourceStart: moved, DestinationStart: moved,
			SourceFingerprint: "moved", DestFingerprint: recorded,
		}
	}
	return engine, writer, key, rule, copiedID
}

// runOccurrence reconciles both phases of a run, which is what an occurrence needs
// (its master first, then the occurrence itself).
func runOccurrence(t *testing.T, engine *calendarEngine) {
	t.Helper()
	ctx := context.Background()
	if err := engine.reconcileEvents(ctx); err != nil {
		t.Fatalf("reconcileEvents() error = %v", err)
	}
	if err := engine.reconcileExceptions(ctx); err != nil {
		t.Fatalf("reconcileExceptions() error = %v", err)
	}
	if engine.run.Errors != 0 {
		t.Fatalf("errors = %d (%s), want 0", engine.run.Errors, engine.run.Message)
	}
}

// TestASourceStoppedOccurrenceIsRestoredAtItsRuleInstant is the reported case: the
// source no longer publishes the override, so the copy goes back to the instant the
// rule of the series gives it (and not out of the calendar).
func TestASourceStoppedOccurrenceIsRestoredAtItsRuleInstant(t *testing.T) {
	job := &models.CalendarJob{ID: 9, DeleteMissing: true}
	engine, writer, key, rule, _ := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true,
	})

	runOccurrence(t, engine)

	if len(writer.created) != 1 {
		t.Fatalf("writes = %d, want the restored occurrence", len(writer.created))
	}
	restored := writer.created[0]
	if !restored.Start.Equal(rule) || !restored.OriginalStart.Equal(rule) {
		t.Fatalf("start = %s, original = %s, want %s for both", restored.Start, restored.OriginalStart, rule)
	}
	if restored.SeriesID != "dest-master" {
		t.Fatalf("series = %q, want the destination master", restored.SeriesID)
	}
	if len(restored.Recurrence) != 0 {
		t.Fatalf("an occurrence was written with the rule %v", restored.Recurrence)
	}
	if engine.run.EventsUpdated != 1 {
		t.Fatalf("updated = %d, want 1", engine.run.EventsUpdated)
	}
	row, ok := engine.pending[key]
	if !ok {
		t.Fatalf("the occurrence was not recorded under %q", key)
	}
	if !row.SourceStart.Equal(rule) {
		t.Fatalf("recorded source start = %s, want %s", row.SourceStart, rule)
	}
	if row.LastAction != string(actionUpdateDest) {
		t.Fatalf("action = %q, want %q", row.LastAction, actionUpdateDest)
	}
}

// TestARestoredOccurrenceIsNotRewritten keeps a run over a restored copy quiet: it
// already sits at the rule instant and matches what the job wrote.
func TestARestoredOccurrenceIsNotRewritten(t *testing.T) {
	rule := defaultRuleInstant()
	job := &models.CalendarJob{ID: 10, DeleteMissing: true}
	engine, writer, _, _, _ := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true, rule: rule, copyStart: rule,
	})

	runOccurrence(t, engine)

	if len(writer.created) != 0 || len(writer.updated) != 0 {
		t.Fatalf("the restored occurrence was written again: created %d, updated %d", len(writer.created), len(writer.updated))
	}
}

// TestASourceStoppedOccurrenceIsDeletedWhenTheSeriesIsGone covers the fallback: with
// no series to restore into (the source master is gone), the occurrence copy is
// removed when the job prunes, whichever switch asked for it.
func TestASourceStoppedOccurrenceIsDeletedWhenTheSeriesIsGone(t *testing.T) {
	cases := []struct {
		name string
		job  *models.CalendarJob
	}{
		{"delete missing", &models.CalendarJob{ID: 11, DeleteMissing: true}},
		{"mirror", &models.CalendarJob{
			ID: 12, Direction: string(models.CalendarDirectionOneWay), MirrorDestination: true,
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			engine, writer, _, _, copiedID := newOccurrenceEngine(t, testCase.job, occurrenceCase{
				destinationMaster: true, destinationCopy: true,
				masterLink: true, occurrenceLink: true,
			})

			runOccurrence(t, engine)

			if !slices.Contains(writer.deleted, copiedID) {
				t.Fatalf("deleted = %v, want it to hold %q", writer.deleted, copiedID)
			}
			if engine.run.EventsDeleted == 0 {
				t.Fatal("nothing was counted as deleted")
			}
		})
	}
}

// TestASourceStoppedOccurrenceIsKeptWithoutPruning pins the default: a job that does
// not prune leaves the copy alone, and the run says nothing about it.
func TestASourceStoppedOccurrenceIsKeptWithoutPruning(t *testing.T) {
	job := &models.CalendarJob{ID: 13}
	engine, writer, _, _, _ := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true,
	})

	runOccurrence(t, engine)

	if len(writer.created) != 0 || len(writer.updated) != 0 || len(writer.deleted) != 0 {
		t.Fatalf("a job that does not prune wrote: created %d, updated %d, deleted %d",
			len(writer.created), len(writer.updated), len(writer.deleted))
	}
	if len(engine.items) != 0 {
		t.Fatalf("items = %+v, want none", engine.items)
	}
}

// TestAnEditedDestinationOccurrenceIsReportedInsteadOfRestored keeps the safety rule
// of the copy phase: an edit made next to the occurrence is not overwritten.
func TestAnEditedDestinationOccurrenceIsReportedInsteadOfRestored(t *testing.T) {
	job := &models.CalendarJob{ID: 14, DeleteMissing: true}
	engine, writer, _, _, _ := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true, recordedDest: "before-the-edit",
	})

	runOccurrence(t, engine)

	if len(writer.created) != 0 || len(writer.updated) != 0 || len(writer.deleted) != 0 {
		t.Fatal("an edited occurrence was written or deleted")
	}
	if engine.run.Conflicts != 1 {
		t.Fatalf("conflicts = %d, want 1", engine.run.Conflicts)
	}
}

// TestADestinationOccurrenceThatIsGoneIsForgotten ends the repetition: the
// destination does not hold the occurrence any more, so the link is dropped instead
// of being reported on every run.
func TestADestinationOccurrenceThatIsGoneIsForgotten(t *testing.T) {
	job := &models.CalendarJob{ID: 15, DeleteMissing: true}
	engine, writer, key, _, _ := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true,
		masterLink: true, occurrenceLink: true,
	})

	runOccurrence(t, engine)

	if len(writer.created) != 0 || len(writer.deleted) != 0 {
		t.Fatal("an occurrence that is on neither side was written")
	}
	if len(engine.forgotten) != 1 || engine.forgotten[0] != key {
		t.Fatalf("forgotten = %v, want %q", engine.forgotten, key)
	}
	if len(engine.items) != 0 {
		t.Fatalf("items = %+v, want none", engine.items)
	}
}

// TestAStoppedOccurrenceOutsideTheWindowIsLeftAlone keeps the window drift rule: an
// occurrence whose rule instant fell out of the listing was not deleted.
func TestAStoppedOccurrenceOutsideTheWindowIsLeftAlone(t *testing.T) {
	rule := time.Now().UTC().AddDate(0, 0, -60).Truncate(time.Second)
	job := &models.CalendarJob{ID: 16, DeleteMissing: true}
	engine, writer, _, _, _ := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true,
		rule: rule, copyStart: time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second),
	})

	runOccurrence(t, engine)

	if len(writer.created) != 0 || len(writer.updated) != 0 || len(writer.deleted) != 0 {
		t.Fatal("an occurrence outside the window was written")
	}
}

// TestASourceCancelledOccurrenceIsPrunedInsteadOfRestored is the guard against the
// restore resurrecting an occurrence the series itself excludes: an EXDATE names its
// day, so the copy belongs to the pruning rules.
func TestASourceCancelledOccurrenceIsPrunedInsteadOfRestored(t *testing.T) {
	job := &models.CalendarJob{ID: 20, DeleteMissing: true}
	engine, writer, _, rule, copiedID := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true,
	})
	master := engine.source.events["series@example.com"]
	master.Recurrence = []string{
		"RRULE:FREQ=WEEKLY;BYDAY=MO",
		"EXDATE:" + rule.UTC().Format("20060102T150405Z"),
	}
	engine.source.events["series@example.com"] = master

	runOccurrence(t, engine)

	if len(writer.created) != 0 {
		t.Fatal("an occurrence the series excludes was restored")
	}
	if !slices.Contains(writer.deleted, copiedID) {
		t.Fatalf("deleted = %v, want it to hold %q", writer.deleted, copiedID)
	}
}

// TestAnOccurrenceOfAWeekdayTheRuleDroppedIsPruned is the other proven case: the rule
// no longer repeats that weekday, so the occurrence is gone with it.
func TestAnOccurrenceOfAWeekdayTheRuleDroppedIsPruned(t *testing.T) {
	job := &models.CalendarJob{ID: 21, DeleteMissing: true}
	engine, writer, _, _, copiedID := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true,
	})
	master := engine.source.events["series@example.com"]
	master.Recurrence = []string{"RRULE:FREQ=WEEKLY;BYDAY=TU"}
	engine.source.events["series@example.com"] = master

	runOccurrence(t, engine)

	if !slices.Contains(writer.deleted, copiedID) {
		t.Fatalf("deleted = %v, want it to hold %q", writer.deleted, copiedID)
	}
}

// TestAnUnprovableRuleStillRestores keeps the matcher conservative: a rule it cannot
// resolve must not turn a restore into a deletion.
func TestAnUnprovableRuleStillRestores(t *testing.T) {
	job := &models.CalendarJob{ID: 22, DeleteMissing: true}
	engine, writer, _, rule, _ := newOccurrenceEngine(t, job, occurrenceCase{
		sourceMaster: true, destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true,
	})
	master := engine.source.events["series@example.com"]
	master.Recurrence = []string{"RRULE:FREQ=MONTHLY;BYMONTHDAY=7"}
	engine.source.events["series@example.com"] = master

	runOccurrence(t, engine)

	if len(writer.created) != 1 || !writer.created[0].Start.Equal(rule) {
		t.Fatalf("writes = %+v, want the occurrence restored", writer.created)
	}
	if len(writer.deleted) != 0 {
		t.Fatalf("deleted = %v, want nothing", writer.deleted)
	}
}

// TestASourceStoppedOccurrenceIsDeletedWhenTheSourceMasterIsGone is the other
// fallback: the whole series left the source, so the occurrence goes with it.
func TestASourceStoppedOccurrenceIsDeletedWhenTheSourceMasterIsGone(t *testing.T) {
	job := &models.CalendarJob{ID: 17, DeleteMissing: true}
	engine, writer, _, _, copiedID := newOccurrenceEngine(t, job, occurrenceCase{
		destinationMaster: true, destinationCopy: true,
		masterLink: true, occurrenceLink: true,
	})

	runOccurrence(t, engine)

	if !slices.Contains(writer.deleted, copiedID) {
		t.Fatalf("deleted = %v, want it to hold %q", writer.deleted, copiedID)
	}
}
