package services

import (
	"context"
	"testing"
	"time"

	"github.com/ivancarlosti/sync/internal/models"
	"github.com/ivancarlosti/sync/internal/providers"
)

// feedUID is a UID shaped like the one an Outlook published calendar carries: no
// domain part, so isCalendarUID refuses it and the engine writes a derived UID.
const feedUID = "040000008200E00074C5B7101A82E008000000001"

// TestACopyListedUnderAnotherUIDIsPairedThroughItsRecordedID is the case of a
// destination that publishes a UID of its own (Google stores the derived one, or
// mints one when it does not accept the field). The copy must be adopted under
// the key its link is stored with, or every run reads it as a stranger and the
// source event as one whose destination copy was deleted.
func TestACopyListedUnderAnotherUIDIsPairedThroughItsRecordedID(t *testing.T) {
	start := time.Now().UTC().Add(48 * time.Hour)
	source := []providers.CalendarEvent{{
		ID:       feedUID,
		UID:      feedUID,
		Summary:  "Busy",
		Start:    start,
		End:      start.Add(time.Hour),
		FreeBusy: providers.FreeBusyBusy,
	}}
	copied := []providers.CalendarEvent{{
		ID:       "google-event-id",
		UID:      "c0ffee@sync.local",
		Summary:  "[PepsiCo] Busy",
		Start:    start,
		End:      start.Add(time.Hour),
		FreeBusy: providers.FreeBusyBusy,
	}}
	job := &models.CalendarJob{
		ID:            1,
		Direction:     string(models.CalendarDirectionOneWay),
		DeleteMissing: true,
		TitlePrefix:   "[PepsiCo]",
	}
	engine, writer := newSeriesEngine(job, source, copied)
	engine.links[feedUID] = models.CalendarEventLink{
		JobID:              job.ID,
		UID:                feedUID,
		SourceEventID:      source[0].ID,
		DestinationEventID: copied[0].ID,
		SourceStart:        start,
		DestinationStart:   start,
		SourceFingerprint:  providers.EventFingerprint(source[0]),
		DestFingerprint:    providers.EventFingerprint(copied[0]),
		OptionsFingerprint: optionsOf(job).fingerprint,
	}

	engine.adoptRecordedCopies(engine.target)

	if _, ok := engine.target.events[feedUID]; !ok {
		t.Fatalf("the copy was not adopted under %q: the listing still holds %v", feedUID, listedKeys(engine.target))
	}
	if _, stray := engine.target.events[copied[0].UID]; stray {
		t.Fatalf("the copy is still listed under its own UID %q", copied[0].UID)
	}

	engine.reconcileEvents(context.Background())
	if len(writer.created) != 0 || len(writer.updated) != 0 {
		t.Fatalf("the run wrote %d creates and %d updates, want none", len(writer.created), len(writer.updated))
	}
	if engine.run.Errors != 0 {
		t.Fatalf("errors = %d (%s), want 0", engine.run.Errors, engine.run.Message)
	}
}

// TestAOneWayJobRestoresADeletedDestinationCopyInsteadOfTheSource is the reported
// failure in one run: a job into the destination only, delete missing events on,
// and a destination copy that disappeared. The copy is restored and the source,
// which the job may not write to, is left alone.
func TestAOneWayJobRestoresADeletedDestinationCopyInsteadOfTheSource(t *testing.T) {
	start := time.Now().UTC().Add(48 * time.Hour)
	source := []providers.CalendarEvent{{
		ID:       feedUID,
		UID:      feedUID,
		Summary:  "Busy",
		Start:    start,
		End:      start.Add(time.Hour),
		FreeBusy: providers.FreeBusyBusy,
	}}
	job := &models.CalendarJob{
		ID:            2,
		Direction:     string(models.CalendarDirectionOneWay),
		DeleteMissing: true,
	}
	engine, writer := newSeriesEngine(job, source, nil)
	engine.links[feedUID] = models.CalendarEventLink{
		JobID:              job.ID,
		UID:                feedUID,
		SourceEventID:      source[0].ID,
		DestinationEventID: "deleted-in-the-calendar",
		SourceStart:        start,
		DestinationStart:   start,
		SourceFingerprint:  providers.EventFingerprint(source[0]),
		DestFingerprint:    "before",
	}

	engine.reconcileEvents(context.Background())

	if engine.run.Errors != 0 {
		t.Fatalf("errors = %d (%s), want 0", engine.run.Errors, engine.run.Message)
	}
	if len(writer.created) != 1 {
		t.Fatalf("created = %d, want 1 (the destination copy is restored)", len(writer.created))
	}
	if engine.run.EventsCreated != 1 || engine.run.EventsDeleted != 0 {
		t.Fatalf("created = %d, deleted = %d, want 1 and 0", engine.run.EventsCreated, engine.run.EventsDeleted)
	}
}

// TestAFeedCopyIsNotAdoptedByAnAmbiguousID keeps the adoption honest: an .ics feed
// publishes its UID as the id of every occurrence of a series, so that id names
// none of them and must not move an event to another key.
func TestAFeedCopyIsNotAdoptedByAnAmbiguousID(t *testing.T) {
	start := time.Now().UTC().Add(48 * time.Hour)
	listed := []providers.CalendarEvent{
		{ID: feedUID, UID: feedUID, Summary: "Master", Start: start, End: start.Add(time.Hour), Kind: providers.EventKindMaster},
		{ID: feedUID, UID: feedUID, Summary: "Moved", Start: start.Add(time.Hour), End: start.Add(2 * time.Hour), Kind: providers.EventKindException, OriginalStart: start.Add(time.Hour)},
	}
	job := &models.CalendarJob{ID: 3}
	engine, _ := newSeriesEngine(job, nil, listed)
	engine.links["other@example.com"] = models.CalendarEventLink{
		JobID: job.ID, UID: "other@example.com", DestinationEventID: feedUID,
	}

	engine.adoptRecordedCopies(engine.target)

	if _, adopted := engine.target.events["other@example.com"]; adopted {
		t.Fatal("an ambiguous provider id must not adopt an event")
	}
	if len(engine.target.events) != len(listed) {
		t.Fatalf("the listing holds %d events, want %d", len(engine.target.events), len(listed))
	}
}

// TestAOneWayMirrorRemovesAnUntrackedDestinationEvent is the reported case end to
// end: a job into the destination only, mirror on, and a copy no link recorded. The
// run deletes it instead of reporting it as a skip.
func TestAOneWayMirrorRemovesAnUntrackedDestinationEvent(t *testing.T) {
	start := time.Now().UTC().Add(48 * time.Hour)
	orphan := providers.CalendarEvent{
		ID:       "evt-orphan",
		UID:      "c0ffee@sync.local",
		Summary:  "[PepsiCo] Busy",
		Start:    start,
		End:      start.Add(time.Hour),
		FreeBusy: providers.FreeBusyBusy,
	}
	job := &models.CalendarJob{
		ID:                4,
		Direction:         string(models.CalendarDirectionOneWay),
		DeleteMissing:     true,
		MirrorDestination: true,
	}
	engine, writer := newSeriesEngine(job, nil, []providers.CalendarEvent{orphan})

	engine.reconcileEvents(context.Background())

	if engine.run.Errors != 0 {
		t.Fatalf("errors = %d (%s), want 0", engine.run.Errors, engine.run.Message)
	}
	if len(writer.deleted) != 1 || writer.deleted[0] != orphan.ID {
		t.Fatalf("deleted = %v, want %q", writer.deleted, orphan.ID)
	}
	if engine.run.EventsDeleted != 1 || engine.run.EventsSkipped != 0 {
		t.Fatalf("deleted = %d, skipped = %d, want 1 and 0", engine.run.EventsDeleted, engine.run.EventsSkipped)
	}
}

// TestAOneWayJobWithoutTheMirrorKeepsAnUntrackedDestinationEvent pins the default:
// nothing the engine cannot account for is deleted unless the operator asked for a
// mirror.
func TestAOneWayJobWithoutTheMirrorKeepsAnUntrackedDestinationEvent(t *testing.T) {
	start := time.Now().UTC().Add(48 * time.Hour)
	orphan := providers.CalendarEvent{
		ID: "evt-orphan", UID: "c0ffee@sync.local", Summary: "[PepsiCo] Busy",
		Start: start, End: start.Add(time.Hour), FreeBusy: providers.FreeBusyBusy,
	}
	job := &models.CalendarJob{
		ID:            5,
		Direction:     string(models.CalendarDirectionOneWay),
		DeleteMissing: true,
	}
	engine, writer := newSeriesEngine(job, nil, []providers.CalendarEvent{orphan})

	engine.reconcileEvents(context.Background())

	if len(writer.deleted) != 0 {
		t.Fatalf("deleted = %v, want nothing", writer.deleted)
	}
	if len(engine.items) != 1 || engine.items[0].Action != string(actionSkip) {
		t.Fatalf("items = %+v, want the one skip", engine.items)
	}
}

// listedKeys names the pairing keys of a side, for failure messages.
func listedKeys(side *calendarSide) []string {
	keys := make([]string, 0, len(side.events))
	for key := range side.events {
		keys = append(keys, key)
	}
	return keys
}
