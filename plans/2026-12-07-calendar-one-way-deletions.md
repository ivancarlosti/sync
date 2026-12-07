# One-way calendar jobs: deletions, and pairing through the recorded event id

## Context

A job configured *Into the destination only* with *Delete missing events* on
(a common shape: an `.ics` subscription mirrored into a Google Workspace
calendar) reports two failures on every run:

```
Delete in the source · Nov 10, 2026, 11:00 AM · Busy
failed: services: invalid input: the subscription is read-only

Skipped · Oct 20, 2026, 2:00 PM · [PepsiCo] Busy
the event exists only in the destination and a one-way job does not write back
```

Both are one event seen twice, and two defects in
`internal/services/calendar_plan.go` plus one in the pairing step of
`internal/services/calendarsync.go`:

1. `decideSourceOnly` plans `delete_source` for an event the source lists and the
   destination lost, without asking whether the job may write to the source at
   all. `one()` already computes the right gate
   (`Backward: e.direction().Backward() && e.source.writable()`), and the file
   engine gates the same decision on `e.backward` (`sync.go`, `decideMissingTarget`).
   For a one-way job over an `.ics` feed the write is refused by
   `calendarEngine.remove` and reported as `failed: … the subscription is read-only`.

2. `decideDestinationOnly` is inverted for deletions: with `DeleteMissing` on it
   keeps the destination copy for a one-way job and only deletes it for a
   bidirectional one. The destination is the side a calendar job *always* writes
   to, so a source deletion must be pruned there whatever the direction is (the
   file engine gates it on `e.forward`, not on `e.backward`). As written,
   `delete_missing` does nothing usable on a one-way job: it either attempts the
   impossible or is ignored.

3. The pairing key is the iCalendar UID (`one()` looks the destination up by the
   source key, `indexEvents` keys by the provider UID), but the engine does not
   always *write* that UID: `destinationUID` derives `sha256(uid)@sync.local` for
   a UID that is not shaped like an iCalendar one, and an Outlook published feed
   carries exactly such UIDs (`0400000082…`, no domain part). Graph additionally
   mints its own `iCalUId` because it does not accept one on create. The copy is
   therefore listed under a key nothing knows, even though
   `calendar_event_links.destination_event_id` recorded it — the column exists
   for this reason (`docs/database.md`) but was only ever used for series
   occurrences. That is why the decorated copy `[PepsiCo] Busy` reads as an
   unknown destination event and its source event as one whose copy was deleted.

## Goal

1. A calendar job never plans a write to a side it does not write to: a one-way
   job (and any job over an `.ics` source) restores a destination copy instead of
   deleting the source.
2. `delete_missing` does what the editor promises — *remove destination events
   that disappeared from the source since the last run* — on both directions,
   while never discarding an edit made since the last run.
3. A listed event whose provider id a link recorded is paired with that link, so a
   copy the engine wrote is never read as a stranger (Google, Microsoft and `.ics`
   sources alike).

## Steps

1. `internal/services/calendar_plan.go`
   * `decideSourceOnly`: `delete_source` only when
     `in.DeleteMissing && in.Backward && in.SourceFingerprint == in.Link.SourceFingerprint`;
     otherwise `create_destination` (`… a one-way job restores it`).
   * `decideDestinationOnly`: drop the `!in.Backward` escape inside the
     `DeleteMissing` branch so a one-way job prunes the destination too, and report
     a `conflict` when the destination copy changed since the last run
     (`the source copy was deleted after the destination copy was edited`).
2. `internal/services/calendarsync.go`: `adoptRecordedCopies(side)`, called at the
   end of `list()`, re-keys a listing by the recorded state: `event.ID → key`
   (dropping ids several events answer, as an `.ics` feed does for the occurrences
   of a series), then moves the event a link's `DestinationEventID` (or
   `SourceEventID`) names to the link's `uid`.
3. Tests: decision-table tests for both one-way branches, the two safety rules and
   the unchanged `delete_missing` path; adoption tests for a copy listed under
   another UID, the end-to-end restore of a deleted destination copy, and the
   ambiguous-id guard.
4. Docs: `docs/calendars.md` §3 step 4 (adoption), §4 decision table, §5
   `delete_missing`, §10 known gaps.
5. Release: `fix(calendar)` conventional commit; the release pipeline owns the
   version.

## Risks

* **A one-way job with `delete_missing` on starts pruning the destination.** That
  is the documented meaning of the switch, and it only takes effect for events the
  source *stopped* listing while a link recorded them; the edited-copy conflict
  keeps the rest.
* **Copies whose link row is gone** (job deleted and re-created, or a provider
  that replaced the event with a new id) cannot be recognised and still surface as
  destination-only `skip` items. Documented as a known gap; matching them by
  content would be a separate change.
* **`destinationUID` keeps deriving a UID** for values without an `@`. Writing the
  raw feed UID instead could make Google reject the create (`iCalUID` is validated
  server-side), so the pairing is fixed through the recorded id rather than by
  changing what is written — existing copies keep working.
* **Adoption trusts the recorded id.** A row hand-edited in the database could
  move an unrelated event to another key; the guard only adopts when the id is
  unique in the listing and the target key is free.
