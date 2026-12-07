# A mirror option for one-way calendar jobs

## Context

A job configured *Into the destination only* with *Delete missing events* on still
reports, for the copies a previous version orphaned:

```
Skipped · Oct 20, 2026, 2:00 PM · [PepsiCo] Busy
the event exists only in the destination and a one-way job does not write back
```

`delete_missing` only applies to a **pairing the engine remembers**
(`calendar_event_links`, `Link != nil` in `internal/services/calendar_plan.go`).
An event that exists only in the destination has no row, so it cannot be proven to
be a copy of the engine and is left alone — deliberately, because deleting an
untracked event could throw away something somebody else put in that calendar
(the file engine keeps untracked destination files for the same reason).

Before 1.36.4 every run re-created the copy of an event whose feed UID had no
domain part, and each create overwrote the link's `destination_event_id`: those
earlier duplicates are orphaned for good and no run can match them again. The
`delete_missing` switch therefore cannot clean them up, which is what an operator
who turns it on expects.

## Goal

1. A **separate, explicit** job option — `mirror_destination`, default off — that
   makes a one-way job remove *every* destination event the source does not list,
   tracked or not, so the destination calendar becomes an exact mirror of the
   source window and the leftovers are cleaned up.
2. `delete_missing` keeps its meaning unchanged: it only propagates the deletion
   of a copy the engine recorded.
3. The safety rules stay: a destination copy edited since the last run is a
   `conflict` rather than a deletion, window drift is never read as a deletion,
   the option is one-way only, and the Preview endpoint shows the planned
   deletions before the first run.

## Steps

1. `internal/models/calendar.go`: `CalendarJob.MirrorDestination` (`BOOLEAN`
   default `false`, `json:"mirror_destination"`); `AutoMigrate` adds the column, so
   every existing job inherits `false` and nothing changes on upgrade.
2. `internal/services/calendar_plan.go`: `planInput.MirrorDestination`, and in
   `decideDestinationOnly` an unlinked destination event becomes
   `delete_destination` (*"the event is not in the source calendar; the job mirrors
   the destination"*) when the flag is set; the tracked branch prunes on
   `DeleteMissing || MirrorDestination`, so the two switches cannot contradict each
   other.
3. `internal/services/calendarsync.go`: `mirrorDestination()` (`job flag &&
   !direction.Backward()`), passed into `planInput` by `one()`, so an `.ics` source
   or a stored bidirectional row can never trigger it.
4. `internal/handlers/calendars.go`: the payload field, stored as
   `input.MirrorDestination && direction == one_way` (the option is forced off
   rather than refused, the way an `.ics` source forces its direction).
5. Web: the field on `CalendarJob`/`CalendarPayload`, the draft defaults, a switch
   in the editor that only appears for a one-way job (cleared when the direction
   becomes both ways), a list badge, and `calendars.mirrorDestination` /
   `mirrorDestinationHint` in all seven catalogs.
6. Tests: four decision-table tests (untracked prune, tracked prune without
   `delete_missing`, edited copy stays a conflict, bidirectional ignores the flag)
   and a handler test (one-way and `.ics` store it, bidirectional does not).
7. Docs: `docs/calendars.md` (§4 row, §5 *Mirroring the destination*, §10),
   `docs/api.md` (§7 columns, payload sample, prose), `docs/database.md`.

## Risks

* **Destructive by design.** Anything in the destination calendar the source does
  not list is removed, so the calendar must belong to the pairing. Mitigations:
  default off, one-way only, an explicit switch with a hint, the Preview dry run,
  and run-item evidence on every removal.
* **Two switches that look similar.** `delete_missing` prunes what the engine
  recorded, `mirror_destination` prunes everything (and implies the former). The
  docs and the two hints say so, but an operator can still enable only the first
  and wonder about the leftovers.
* **First run after enabling is a large deletion** in a calendar that has drifted.
  Preview is the answer; a confirmation in the editor would be a separate change.
* **API surface grows** by one field per job (payload, view, database column,
  seven catalogs).
