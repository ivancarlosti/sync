# A date list travels as the instant it names

## Context

A job mirroring a published Outlook calendar kept one destination instance the source
had excluded: `[PepsiCo] Busy` at 10:45, while the feed's master carries

```
DTSTART;TZID=Central Standard Time (Mexico):20261109T074500
RRULE:FREQ=WEEKLY;UNTIL=20270607T134500Z;INTERVAL=1;BYDAY=MO,TU,TH,FR;WKST=SU
EXDATE;TZID=Central Standard Time (Mexico):20261126T074500,20261203T074500,20261207T074500
```

The instance is not an event of the pairing: it is what the destination provider
generates from the copied master's rule, so no `calendar_event_links` row exists and no
run can prune it. `internal/ical.recurrenceLines` forwarded the exclusion verbatim — a
**Windows TZID** Google cannot resolve plus wall-clock values with no offset, which a
provider (and the engine's own matcher) reads as UTC. The exclusion was therefore lost
(or moved six hours), and the instance survived.

## Goal

Write an `RDATE`/`EXDATE` as the instant it names, so the destination series honours the
same exclusions as the source: UTC instants for a timed series, `VALUE=DATE` for an
all-day one, and a value that cannot be read dropped instead of written wrong.

## Steps

1. `internal/ical`: `recurrenceLines(props, fallbackZone)` passes every date value
   through `parseMoment` (which already resolves Windows labels and floating times) and
   re-renders it with `dateList` as `EXDATE:20261207T134500Z`; an all-day exclusion
   keeps `;VALUE=DATE`. The fallback zone is the event's own start zone, then the feed
   default.
2. Tests: the Microsoft shape (a Windows TZID list) becomes UTC instants, the `RRULE`
   is untouched, and an all-day exclusion keeps its date form.
3. Docs: `docs/calendars.md` §4 (a date list is rewritten as the instant) and §10 (a
   Microsoft destination still has no pattern for an exclusion).
4. Release `fix(ical)`.

## Risks

* **One rewrite per series.** The recurrence lines are part of `EventFingerprint`, so
  every paired master with an exclusion is written once after the upgrade.
* **A Microsoft destination cannot express an exclusion** (`patternedRecurrence` has no
  place for it): the excluded occurrence still shows there. Materialising the exclusions
  as cancelled occurrences would fix that and is a separate change.
* **An unreadable exclusion is dropped**, never guessed: a wrong exclusion silently hides
  a real meeting, which is worse than an extra one.
