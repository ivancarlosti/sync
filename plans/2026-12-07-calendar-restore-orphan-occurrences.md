# Occurrences the source stops listing: restore them where the rule wants them

## Context

A job into the destination only (`delete_missing` and `mirror_destination` on) kept
reporting the same three rows on every run:

```
Busy · Nov 16, 2026, 2:30 PM · Skipped · the source no longer lists the occurrence
```

Their UID is a compound pairing key (`<series blob>\x1f2026-11-16T17:30:00Z`), so
they are *occurrences of a series*, not events of their own. `one()` diverts every
compound key to the exception phase, and `applyException` answered a missing source
occurrence with a hard-coded skip **before** any option, before the window-drift rule
and without forgetting the row:

```go
if source == nil || source.OriginalStart.IsZero() {
	e.run.EventsSkipped++
	e.record(uid, …, actionSkip, "the source no longer lists the occurrence")
	return
}
```

That is why `delete_missing` and `mirror_destination` had no effect on them, and why
they came back every run even after the destination had dropped them.

An occurrence is only listed separately while it is an exception (`RECURRENCE-ID`).
When the source drops that override the occurrence is still part of the series — it
simply follows the rule again — so the mirror-correct answer is not to delete the
copy but to write it back to the instant the rule gives it.

## Goal

1. An occurrence the source stopped listing is **restored at its rule instant** with
   the master's content (no gap in the destination, no skip row), and a run over an
   already restored copy writes nothing.
2. When nothing can be restored (the series left a side, or the destination dropped
   the occurrence), `delete_missing` / `mirror_destination` remove the copy and a row
   with nothing left on either side is forgotten.
3. The safety rules of the copy phase keep applying: an edited copy is a `conflict`,
   and an occurrence whose rule instant left the window is left alone.

## Steps

1. `internal/services/calendarsync.go`: split the `source == nil` branch of
   `applyException` into `pruneException`, which:
   * anchors the occurrence to the **rule instant** parsed from the compound key
     (`occurrenceRuleStart`, falling back to the listed copy's `OriginalStart` for
     all-day keys) and uses it for the window test;
   * forgets the row when the destination does not hold the occurrence any more;
   * leaves the copy alone when neither `delete_missing` nor `mirror_destination` is
     on, and reports a `conflict` when the copy was edited since the last run;
   * restores the occurrence (`restoreException`) when both masters are still there,
     writing the occurrence at the rule instant with the source master's content, no
     recurrence and the job options applied once;
   * deletes the copy (`remove`) otherwise, and simulates the same action in a dry
     run so the Preview shows it.
2. Bookkeeping: `remember` the written copy and anchor the row's `SourceStart` to the
   rule instant, so a later window check judges the occurrence by the start it really
   has now.
3. Tests (`calendar_occurrence_test.go`): restore, idempotence, fallback delete on
   both missing-master cases, kept without pruning, edited copy, forgotten row,
   outside the window.
4. Docs: `docs/calendars.md` §4 (decision table), §5 *An occurrence the source stops
   listing*, §10 (the restored copy carries the master's content; a cancelled
   occurrence cannot be brought back).
5. Release `fix(calendar)`; the release pipeline owns the version.

## Risks

* **The override's own content is lost.** The source no longer publishes it, so the
  restored copy carries the master's summary, description and attendees.
* **A provider write per orphaned occurrence**, once per row (the idempotence guard
  keeps later runs quiet). A provider that cannot resolve the instance around the
  original start answers `ErrNotFound`, which is reported as a failure instead of
  being guessed — the copy phase already works that way.
* **A copy somebody edited in the destination** becomes a `conflict` every run until
  it is resolved by hand; the alternative (silently overwriting it) is worse.
