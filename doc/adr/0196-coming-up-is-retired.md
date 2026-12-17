# ADR 0196: Coming up is retired

Status: **Accepted; implementation follows [#4142](https://github.com/justin-hayes/mouseion/issues/4142); §5, §6's redirect target, §8's keeping of `study_screening_not_yet` and §9's Most-common reservation superseded by [ADR 0197](0197-the-checklist-is-retired.md)** · Date: 2026-12-16 · Author: Justin + OpenCode

Specified in [#4142](https://github.com/justin-hayes/mouseion/issues/4142),
which names this decision ADR 0195; that number was taken by
[ADR 0195](0195-study-ends-on-the-overview-and-study-priority-retires.md), so
it takes the next free one and keeps the spec's section numbers. Supersedes
[ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md) and
[ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md),
and parts of
[ADR 0191](0191-the-checklist-merges-priming-and-screening.md),
[ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md) and
[ADR 0194](0194-lookups-are-evidence-only.md) (§9 lists each). The stored
shape is settled here, before any SQL is written
([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

## Context

The Checklist's **Coming up** source is meant to prepare the learner for the
reading ahead. It shows the Primer words of a chosen span on Checklist pages,
then teaches the Not-yet words on context-free Primer cards, and it defers
Already-known answers as Pre-screened claims until the word is met in Read
text. To do this it needs:

- Primer sessions and cards with their own lifecycle;
- cards waiting for material that is not ready yet;
- a preparation lane of its own, the only place where Study material may be
  prepared from text the learner has not read;
- a trigger that turns a claim into Study progress when the word is met;
- a reservation rule against the daily plan;
- separate primed and not-primed rows on the Study evidence page.

It is the most complex part of Study, and its value is unproven. Every Study
change has to work around it; most recently,
[#4135](https://github.com/justin-hayes/mouseion/issues/4135) spent two
tickets changing Primer eligibility and pre-screen rules.

[#4141](https://github.com/justin-hayes/mouseion/issues/4141) gives the
learner a simpler view of the reading ahead: a **Coming up** filter on the
Book's **Words in this book** list.

## Decision

### §1 Coming up is retired

The Checklist's Coming up source, Primer words, Primer cards, Primer sessions
and Pre-screened words are retired.

Reason: the feature is too complex for its unproven value, and the Book's
**Words in this book** list, filtered to Coming up
([#4141](https://github.com/justin-hayes/mouseion/issues/4141)), shows the
reading ahead.

### §2 Reading still leads new words

Study's reading-driven new-word tiers, **Upcoming text** and the New-word
reason "Coming up N× in *Title*" are unchanged, as ADR 0194 leaves them.

### §3 Study material only from Read text

[ADR 0159](0159-study-quotes-only-text-the-learner-has-read.md) §4 holds
without exception: no Study material or Review context is prepared from
outside Read text. The Primer preparation lane is retired.

### §4 Pending pre-screens are dropped

- A word answered Already known on a Coming-up Checklist page and not yet in
  study claims nothing. It is a candidate like any other new word.
- A word already in study from a pre-screen keeps its progress, its
  Already-known event with source `priming` and its reviews.
- Discards made on Primer cards or Coming-up pages stand.

### §5 The Checklist has one source

- The Checklist is **Most common**
  ([ADR 0179](0179-screening-answers-already-known-many-words-at-a-time.md),
  [ADR 0181](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md)),
  offered only for an Acquiring language with External frequency evidence.
- Its landing address redirects to Most common, or to Study when the source is
  not offered.
- The Checklist link on the Study details page and the overview row shows Most
  common's figures only, and is absent when the source is not offered. ADR
  0195 §1–§3 retired the Done page; this decision does not restore it.
- The shared 40-a-day limit on screened first reviews is Most common's alone.

### §6 Old addresses record nothing

Every Coming-up GET address (picker, session) and every retired form endpoint
(start, confirm, card grades, reveals, discards, and the earlier Priming
addresses that redirect to them) redirects to the Checklist when Most common
is offered and otherwise to Study, recording nothing. This follows ADR 0191 §7
and the batch-retirement precedent. Forged posts stay 403 as today.

### §7 The evidence page has no primed split

The "not in study" row of Lookups per 100 Encounters is one row again;
pre-screened words are no longer a category.

### §8 The stored shape

- The Primer session and card tables (`study_primer_batch`,
  `study_primer_card`) are dropped by a forward-only structural migration once
  no code reads them. Its ticket documents recovery (restore from backup, not
  the down migration) per ADR 0038.
- A separate forward-only data-only migration deletes leftover River jobs of
  the retired Primer preparation kind, keeping data-only cleanup apart from
  structural DDL (ADR 0038). Until then, that kind's worker completes any
  queued job without doing anything. Its recovery is the same pre-migration
  backup; the down migration restores no jobs.
- Most common's storage (`study_screening_not_yet`, the shared Already-known
  event) stays.

### §9 Supersessions

- [ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md),
  whole.
- [ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md),
  whole.
- [ADR 0191](0191-the-checklist-merges-priming-and-screening.md): §2 as to the
  Coming up source; §4 and §5 as to Coming up and pre-screens; §6; §7 as to
  Coming-up entry points; and §8 and §9 as to Primer storage and evidence.
- [ADR 0194](0194-lookups-are-evidence-only.md) §3 and §4.
- [ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md)'s daily plan:
  the reservation of planned new words against a Pre-screen entrance is
  retired; the reservation against Most common stays.
- ADR 0159 §4 and §8 read as before ADR 0178 amended them.

## Consequences

- The Checklist is one quick way to say which common words the learner already
  knows. Maintaining languages, and Acquiring languages without External
  frequency evidence, have no Checklist and no Checklist link.
- No sentence of the reading ahead is used before the learner reads it.
- A pending Pre-screened claim is lost; the word is introduced in the ordinary
  way, where the learner can answer Already known again with the word in its
  sentence. Study progress, Already-known events and discards already recorded
  are kept.
- Stale Coming-up links and forms are harmless.
- The Primer tables and jobs go in a final, human-reviewed migration, after
  every reader is gone.

## Alternatives considered

- **Convert pending pre-screens to Mature.** Rejected: the claim was made
  without the word's sentence, and introducing the word lets the learner
  answer Already known again.
- **Replace it with a sentence-free word list in Study.** Rejected: the Book's
  Words in this book list already shows the reading ahead.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0159: Study quotes only text the learner has read](0159-study-quotes-only-text-the-learner-has-read.md) (§4 and §8 restored)
- [ADR 0178: Primer words prepare the learner for upcoming reading](0178-primer-words-prepare-the-learner-for-upcoming-reading.md) (superseded)
- [ADR 0179](0179-screening-answers-already-known-many-words-at-a-time.md)
- [ADR 0181](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md)
- [ADR 0190: Priming is its own surface, and Primer cards pre-screen](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md) (superseded)
- [ADR 0191: The Checklist merges Priming and Screening](0191-the-checklist-merges-priming-and-screening.md) (partly superseded)
- [ADR 0193: One daily session works from a daily plan](0193-one-daily-session-works-from-a-daily-plan.md)
- [ADR 0194: Lookups are evidence only](0194-lookups-are-evidence-only.md) (§3 and §4 superseded)
- [ADR 0195: Study ends on the overview, and Study priority retires](0195-study-ends-on-the-overview-and-study-priority-retires.md)
- [Study](../features/study.md)
