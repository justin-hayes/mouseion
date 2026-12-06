# ADR 0162: The Current reading goes to the most recently read qualifying Book

Status: **Accepted; implemented (#3422)** · Date: 2026-12-06 · Author: Justin + OpenCode

Amends [ADR 0153](0153-book-reading-state-is-a-projection.md) §2 and
[ADR 0155](0155-reading-spans-all-study-languages.md) §2 (tier 1 only).

## Context

The Current reading's first tier ranks Started Books with a qualifying Reading
day (5 minutes or more) by the latest such day, then the larger Reading time
that day, then the latest visit end. On 6 Dec 2026 *Nel mare ci sono i
coccodrilli* was read 63.5 minutes with its last visit ending 13:33, and *Der
ferne Spiegel* 51.1 minutes ending 16:46. Both qualified that Reading day, so
the Italian Book was the hero on Reading time, although the learner had most
recently been reading the German one.

## Decision

1. **Tier 1 ranks by when the latest qualifying day last ended.** A Book's
   recency is the end of its latest Page visit on its latest qualifying Reading
   day in the current run. The Started Book with the latest recency is the
   Current reading. Reading time no longer breaks ties.
2. A brief look on a day the Book did not qualify still moves nothing: only
   qualifying days count, so a Book that qualified yesterday and has a
   2-minute look today keeps yesterday's recency.
3. Unchanged: the 5-minute qualifying threshold, the stand-in tiers (latest
   Last read, then latest Reading status report), "Reading since", the Also
   reading order, and ties falling to the Book identifier.

## Consequences

- Two Books that qualify on one Reading day go to the one read later that day,
  whatever their Reading times.
- No stored state or migration changes; the projection is derived.

## Related

- [ADR 0153](0153-book-reading-state-is-a-projection.md)
- [ADR 0155](0155-reading-spans-all-study-languages.md)
