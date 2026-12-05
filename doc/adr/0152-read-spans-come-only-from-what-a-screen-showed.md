# ADR 0152: Read spans come only from what a screen showed

Status: **Accepted; implemented (#3108); §5 amended by ADRs 0156 and 0159** · Date: 2026-12-01 ·
Author: Justin + OpenCode

Tracked by [#3092](https://github.com/justin-hayes/mouseion/issues/3092)
(spec [#3091](https://github.com/justin-hayes/mouseion/issues/3091)). Extends
[ADR 0143](0143-device-credentials-and-the-koreader-integration.md): a Read span
is one more thing the KOReader plugin reports, and it stays a signal only.
Relies on [ADR 0149](0149-an-unchanged-library-file-joins-the-current-content-revision.md)
for which Document digest belongs to an analysis.

## Context

Mouseion knows where the learner is in a Book and how long they read. Reading
position arrives as one xpointer per progress push, thinned to one every five
minutes; Reading time is summed from Page visits, which hold a layout page
number and a page count. Neither says which text the learner actually read.

KOReader keeps no history of text positions, so the text someone read cannot be
reconstructed after the fact. Every day without capture is reading lost for
good, which is why capture ships as its own change rather than waiting for the
surfaces that will display it.

## Decision

1. **A Read span is what the screen showed.** The plugin records the start and
   end positions of the whole screen each time it shows new text, with when it
   was shown and for how long, in paged, scroll and two-column modes. Capture is
   separate from KOReader's reading statistics, which record no positions.
2. **A text range is never estimated.** A Page visit's page fraction is never
   turned into a text range, and there is no backfill from history. Only text
   positions a Device reported make a Read span.
3. **Encounters are derived, never stored.** Which words a placed span shows is
   worked out each time it is read. No table records an Encounter, so it can
   never disagree with the current analysis.
4. **The "newly shows" rule decides which words count.** A span gives Encounters
   only for occurrences it newly shows. A scroll or redraw that shows the same
   text counts nothing twice; paging back or rereading counts again. A span too
   brief to have been read, or whose ends cannot be placed in the text, gives
   none.
5. **Read spans and Encounters are signal only.** They are never evidence a word
   is known and never change Study. They change no Boosts, no coverage, no
   Reading position and no Reading time either.

## Consequences

- A Read span belongs to the Document digest, like a Page visit, so it follows
  its Document link: linking a digest later brings in its whole history, and
  unlinking keeps the spans.
- A span is placed in the Book's current analysis and placed again when that
  analysis is replaced. A span whose ends can be placed only to a chapter is
  kept but not treated as placed, so the record holds no guesses.
- Book detail can tell the learner when some spans could not be placed, and
  why. The Devices page can tell the learner when a Device sends reading
  statistics but no Read spans, so an old plugin is visible.
- Storage grows with reading and is kept indefinitely, following the Page visit
  retention rule.
- Reading done before capture shipped has no Read spans, and no amount of later
  work recovers it.

## Alternatives considered

- **Reuse KOReader's reading statistics.** Rejected: statistics record a page
  number and a duration, never a text position, so they cannot say which text
  was read.
- **Estimate a text range from a Page visit's page fraction.** Rejected: a page
  fraction locates nothing in the text, so the result would be a guess recorded
  as if a Device had reported it.
- **Store Encounters.** Rejected: an Encounter depends on the current analysis,
  so a stored one goes stale whenever the analysis is replaced. Deriving it from
  the placed span keeps it true by construction.

## Related

- [ADR 0143: Device credentials and the KOReader integration](0143-device-credentials-and-the-koreader-integration.md)
- [ADR 0149: An unchanged Library file joins the current content revision](0149-an-unchanged-library-file-joins-the-current-content-revision.md)

## Amendment (2026-12-04)

[ADR 0156](0156-reading-driven-new-words.md) narrows §5: the Encounters a Read
span gives may choose the sentence that introduces a new word, because the
learner has already met that sentence. Read spans and Encounters are still never
evidence a word is known and never change Study progress, scheduling or grading,
and they still change no Boosts, coverage, Reading position or Reading time.

## Amendment (2026-12-05)

[ADR 0159](0159-study-quotes-only-text-the-learner-has-read.md) amends §5 again:
Read spans now bound which sentences Study may quote, not only which it prefers.
Study material and Review contexts come only from a Book's Read text — the
sentences its counting Read spans cover entirely — in every bucket. Read spans
and Encounters are still never evidence a word is known and never change Study
progress, scheduling or grading, and they still change no Boosts, coverage,
Reading position or Reading time.
