package services

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ivancarlosti/sync/internal/models"
	"github.com/ivancarlosti/sync/internal/providers"
)

// longRunningMaster is a weekly series whose first occurrence is two months ago: the
// recorded start of such a series is outside the listing window even though the rule
// keeps producing occurrences inside it.
func longRunningMaster() providers.CalendarEvent {
	start := time.Now().UTC().AddDate(0, 0, -60).Truncate(time.Second)
	return providers.CalendarEvent{
		ID: "source-master", UID: "series@example.com", Summary: "Standup",
		Start: start, End: start.Add(30 * time.Minute), TimeZone: "UTC",
		FreeBusy: providers.FreeBusyBusy, Recurring: true, Kind: providers.EventKindMaster,
		Recurrence: []string{"RRULE:FREQ=WEEKLY;BYDAY=MO"},
	}
}

// TestALongRunningSeriesIsReplicatedWhenItsCopyIsMissing is the replication half of
// the window fix: the copy the destination lost is re-created instead of being read
// as window drift just because the series began long ago.
func TestALongRunningSeriesIsReplicatedWhenItsCopyIsMissing(t *testing.T) {
	master := longRunningMaster()
	job := &models.CalendarJob{ID: 23, DeleteMissing: true}
	engine, writer := newSeriesEngine(job, []providers.CalendarEvent{master}, nil)
	engine.links["series@example.com"] = models.CalendarEventLink{
		JobID: job.ID, UID: "series@example.com",
		SourceEventID: "source-master", DestinationEventID: "dest-master",
		SourceStart: master.Start, DestinationStart: master.Start,
		SourceFingerprint: providers.EventFingerprint(master), DestFingerprint: "before",
	}

	if err := engine.reconcileEvents(context.Background()); err != nil {
		t.Fatalf("reconcileEvents() error = %v", err)
	}

	if len(writer.created) != 1 {
		t.Fatalf("writes = %d, want the series copy re-created", len(writer.created))
	}
	if writer.created[0].SeriesID != "" {
		t.Fatalf("the write targeted the occurrence %q, want the master", writer.created[0].SeriesID)
	}
	if engine.run.EventsCreated != 1 || engine.run.Errors != 0 {
		t.Fatalf("created = %d, errors = %d (%s)", engine.run.EventsCreated, engine.run.Errors, engine.run.Message)
	}
}

// TestADestinationSeriesTheSourceDroppedIsPruned keeps the other direction honest: a
// master only the destination lists is a series the source gave up, so a mirror
// removes it even though the recorded start of the series is long past.
func TestADestinationSeriesTheSourceDroppedIsPruned(t *testing.T) {
	master := longRunningMaster()
	master.ID = "dest-master"
	job := &models.CalendarJob{
		ID:                24,
		Direction:         string(models.CalendarDirectionOneWay),
		MirrorDestination: true,
	}
	engine, writer := newSeriesEngine(job, nil, []providers.CalendarEvent{master})
	engine.links["series@example.com"] = models.CalendarEventLink{
		JobID: job.ID, UID: "series@example.com",
		SourceEventID: "source-master", DestinationEventID: "dest-master",
		SourceStart: master.Start, DestinationStart: master.Start,
		SourceFingerprint: "before", DestFingerprint: providers.EventFingerprint(master),
	}

	if err := engine.reconcileEvents(context.Background()); err != nil {
		t.Fatalf("reconcileEvents() error = %v", err)
	}

	if !slices.Contains(writer.deleted, "dest-master") {
		t.Fatalf("deleted = %v, want the stale series", writer.deleted)
	}
	if engine.run.Errors != 0 {
		t.Fatalf("errors = %d (%s), want 0", engine.run.Errors, engine.run.Message)
	}
}

// TestAMicrosoftSourceDoesNotProveTheWindow is the safety gate: a Microsoft calendar
// view never lists a master (it is read only when an exception names it), so an
// unlisted master has to keep reading as drift instead of a deletion.
func TestAMicrosoftSourceDoesNotProveTheWindow(t *testing.T) {
	master := longRunningMaster()
	master.ID = "dest-master"
	job := &models.CalendarJob{
		ID:                25,
		Direction:         string(models.CalendarDirectionOneWay),
		MirrorDestination: true,
	}
	engine, writer := newSeriesEngine(job, nil, []providers.CalendarEvent{master})
	engine.source.kind = models.CalendarSourceMicrosoft
	engine.links["series@example.com"] = models.CalendarEventLink{
		JobID: job.ID, UID: "series@example.com",
		SourceEventID: "source-master", DestinationEventID: "dest-master",
		SourceStart: master.Start, DestinationStart: master.Start,
		SourceFingerprint: "before", DestFingerprint: providers.EventFingerprint(master),
	}

	if err := engine.reconcileEvents(context.Background()); err != nil {
		t.Fatalf("reconcileEvents() error = %v", err)
	}

	if len(writer.deleted) != 0 {
		t.Fatalf("deleted = %v, want the series kept", writer.deleted)
	}
	if len(engine.items) != 0 {
		t.Fatalf("items = %+v, want none", engine.items)
	}
}
