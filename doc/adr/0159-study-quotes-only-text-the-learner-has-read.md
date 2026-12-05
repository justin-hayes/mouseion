# ADR 0159: Study quotes only text the learner has read

Status: **Accepted; implementation follows [#3349](https://github.com/justin-hayes/mouseion/issues/3349)** · Date: 2026-12-05 ·
Author: Justin + OpenCode

Specified in [#3349](https://github.com/justin-hayes/mouseion/issues/3349).
Amends [ADR 0152](0152-read-spans-come-only-from-what-a-screen-showed.md) §5,
[ADR 0156](0156-reading-driven-new-words.md) decision 8 and
[ADR 0157](0157-mature-reviews-rotate-contexts.md) §5. It changes no stored
shape and needs no migration.

## Context

Study's no-spoiler rule covers only Started Books. An introducing sentence or a
Review context never comes from the part of a Started Book after its Reading
position, but To Read, On hold and Read Books are unrestricted. A word can
therefore be introduced with a sentence from a Book the learner plans to read
but has not opened, or from the unread rest of a Book they put aside.

Even within a Started Book, the Reading position is a coarse boundary. A learner
who reads chapters 2, 3 and 7 of a ten-chapter Book has every sentence of
chapters 1–7 treated as read, and going back to chapter 3 makes chapter 7
unread although it was read.

Mouseion already knows exactly what the learner read: the Read spans their
Device reports (ADR 0152).

## Decision

1. **Read text is the sentences a Book's counting Read spans cover entirely.**
   A Book's Read text is the sentences of its current analysis that its
   counting Read spans cover entirely, taken together. A **counting** span is a
   Read span placed in that analysis that lasts at least the Encounter threshold
   (ADR 0152's "too brief to have been read" rule, `MinEncounterSpanDuration` of
   5 seconds). The threshold is one named constant in the domain package, shared
   with Encounters rather than copied.
2. **Coverage is taken across spans together.** A sentence split across two
   spans or across a page break is Read text once both parts were read. This is
   union coverage, not the "newly shows" rule that decides Encounters (ADR 0152
   §4): a sentence a later span overlaps still counts once, and a sentence only
   partly covered by any span is not read. An unplaced span, one too coarse to
   place, or one outside the analysed text contributes nothing.
3. **The rule is the same in every bucket.** A Book's Read text does not depend
   on its Book workflow bucket or its Reading position. A Book with no counting
   spans has no Read text, whatever its bucket, Read included. Read text comes
   from Read spans alone: no Reading position, page fraction, manual entry or
   pre-capture source adds to it.
4. **Study material and Review contexts never come from outside Read text.**
   No introducing sentence, for a word or an Idiom, and no Review context is
   taken from outside its Book's Read text, at any step. The Reading position no
   longer bounds them. It still drives Upcoming text and new-word ordering,
   which are unchanged (ADR 0156).
5. **Waiting, re-preparation and already-in-study material keep their rules.**
   A word whose only passing sentences lie outside Read text waits. It is not
   marked unpreparable for that reason, does not hold the preparation window,
   and is tried again when the reading evidence changes. Material not yet
   introduced that now lies outside Read text is prepared again before it is
   offered, and meanwhile the batch uses other ready words. Material for a word
   already in study is never replaced by this rule, and a Study material refresh
   keeps pinning the same occurrence (ADR 0154).
6. **The reading-evidence fingerprint covers Read text.** The fingerprint a
   waiting item is tried against records the Read text rather than one unread
   start per Started Book, so a new counting span makes the item eligible to
   try again. A Device report that changes Read text queues planning, as the
   existing triggers do.
7. **Reading is assumed captured as Read spans.** The learner's reading counts
   only where a plugin version records Read spans. Reading done before capture,
   on paper, or on a Device without capture is not Read text.
8. **Accepted losses.** A learner who has read little gets few or no new words
   until they read, which follows reading being the primary learning activity.
   A Book marked Read or On hold from reading done before capture supplies no
   sentences. A pre-capture fallback — everything before the Reading position at
   a Book's first counting span — can be added later as one more input to the
   same rule if a learner needs it.
9. **Fluency stays outside the rule.** Fluency contexts remain outside the
   no-spoiler rule until D2 (#3295) retires Fluency, as ADR 0156 decision 8
   says.

## Consequences

- Study can quote only a sentence the learner has actually seen, in any Book of
  the Corpus, so a word introduced from a page ahead or from an unopened Book
  is no longer possible.
- Read spans now bound what Study may quote, not only which sentence it
  prefers, so more new words wait. The Study evidence page shows how many new
  words are waiting for a read sentence, so the effect is visible.
- Non-contiguous reading is respected: chapters read out of order give their
  sentences, and going back does not make a later read chapter unread.
- Nothing new is stored: Read text is derived from placed spans and the current
  analysis, so it can never disagree with them and no migration is needed.
- A Book whose analysis is replaced places its spans again, and Read text
  follows the current analysis like Encounters do.
- Reading done before Read-span capture never becomes Read text, and no amount
  of later work recovers it.

## Alternatives considered

- **Keep the Reading-position no-spoiler rule.** Rejected: it spoils any Book
  the learner has not started, and within a Started Book it treats unread
  chapters as read while making previously read ones unread.
- **Exclude only the unread part of Started Books and leave the other buckets
  unrestricted.** Rejected: a sentence from a To Read or On hold Book spoils it
  just as much, and the rule would still trust a position over what was read.
- **Use the "newly shows" Encounters rule for Read text.** Rejected: it
  suppresses text a previous span already showed, so a sentence across a page
  break or a reread would not count; Read text needs union coverage.
- **Fall back to the Reading position when a Book has no spans.** Deferred, not
  rejected: it is the pre-capture fallback, and it can be added later as one
  more input to the same rule. Shipping it now would hide a typo or a gap in
  capture behind an estimate.
- **Store each Book's Read text or its sentence ranges.** Rejected: it depends
  on the current analysis and the placed spans, so a stored copy goes stale;
  both are already held.

## Related

- [ADR 0152: Read spans come only from what a screen showed](0152-read-spans-come-only-from-what-a-screen-showed.md) (§5 amended)
- [ADR 0154: Study material follows its occurrence across Analysis updates](0154-study-material-follows-its-occurrence-across-analysis-updates.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md) (decision 8 amended)
- [ADR 0157: Mature reviews rotate contexts; Fluency retires](0157-mature-reviews-rotate-contexts.md) (§5 amended)
- [Study](../features/study.md)
