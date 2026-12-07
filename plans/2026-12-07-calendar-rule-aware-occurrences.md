# Rule-aware occurrences and long-running series

## Context

After the restore of source-less occurrences shipped (v1.37.1) two situations still
went wrong, and they look identical in a calendar:

1. **A copy the source cancelled came back.** `restoreException` assumes "the source
   dropped the override ⇒ the rule still produces the occurrence". A series can also
   stop producing it — an `EXDATE` that names the day, a shorter `UNTIL`, a `BYDAY`
   that no longer holds the weekday, a `COUNT` already past. The rule lives in
   `master.Recurrence` (`RRULE`/`EXDATE` lines) and the engine never read it, so a
   cancelled occurrence was written back to the destination.
2. **A long-running series was invisible.** `internal/ical` dropped every VEVENT whose
   `DTSTART` was before `WindowStart`, including a *master* whose rule still recurs
   into the window (one event resource, first occurrence months ago). The job could not
   copy it, could not update its rule, and never noticed that the copy the destination
   lost was missing: `one()` judges the window by the link's recorded start, which for
   a master is the beginning of the series.

## Goal

1. Restore an occurrence only when the rule still produces it; prune the copy when the
   rule provably does not, and never prune on a guess.
2. Keep a recurring master visible to the job while its rule reaches the window, and
   judge the window of a series by the series (a listed master), so a missing copy is
   re-created and a series the source dropped can be pruned.

## Steps

1. `internal/recurrence/occurrence.go`: `OccursAt(rule, exdates, seriesStart, instant)
   (produced, proven)`. `EXDATE` naming the day, `UNTIL` before the instant, `BYDAY`
   without the weekday, `INTERVAL` week/day distance and `COUNT` are answered for
   `DAILY` and `WEEKLY`; `MONTHLY`, `YEARLY`, an ordinal `BYDAY` or a rule the parser
   refuses answer `proven=false`. Days are compared in UTC and the time of day is
   ignored so a DST shift is not a different occurrence.
2. `internal/ical`: `reachesWindow` keeps a master whose `UNTIL` has not passed the
   window start (or that has no `UNTIL`/`COUNT`), and keeps a master whose rule the
   parser refuses so the engine can report it; a plain event keeps today's rule.
3. `internal/services`:
   * `staleOccurrence(master, instant)` (parse + `OccursAt`) prunes the copy
     (`delete_destination`, *the series no longer produces the occurrence*) before the
     restore, including the dry run;
   * `masterWindowProof()` + `isSeriesMaster()` make a listed master proof that the
     series is inside the window, so `SourceInWindow`/`DestInWindow` are both true for
     that UID — a lost destination copy is re-created and a dropped series is pruned.
     The proof is disabled for a **Microsoft** source, whose listing never carries a
     master.
4. Tests: `internal/recurrence` table tests (weekday, EXDATE, `INTERVAL`/`UNTIL`,
   `COUNT`, `DAILY`, unprovable rules), `internal/ical` (kept/dropped master), and the
   engine (EXDATE prunes, dropped weekday prunes, unprovable rule restores, a
   long-running series is re-created, a dropped series is pruned, a Microsoft source
   does not prove the window).
5. Docs: `docs/calendars.md` §3 window, §4 table, §5 *An occurrence the source stops
   listing*, §10.

## Risks

* **The matcher is deliberately narrow.** `MONTHLY`, `YEARLY`, ordinal `BYDAY` and
  unparsable rules keep the restore, so a cancelled occurrence of such a series is
  still resurrected. Widening it means implementing month layout and occurrence
  counting for every pattern.
* **Day-level comparison** ignores the wall-clock time on purpose (DST), so a series
  that moved an occurrence within the same day is still "produced".
* **More masters per run.** Keeping long-running series means a feed with many
  historical but active series lists more events (bounded by `MaxEvents` and by the
  "rule reaches the window" test).
* **An ended series** (`UNTIL` before the window) is still dropped by the parser, and
  its destination copy is therefore left alone — a documented gap that needs the
  opposite proof (the series provably ended) to prune.
