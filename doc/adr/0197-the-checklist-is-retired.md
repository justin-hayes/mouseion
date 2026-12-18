# ADR 0197: The Checklist is retired

Status: **Accepted; implementation follows [#4169](https://github.com/justin-hayes/mouseion/issues/4169); partly superseded by [ADR 0202](0202-already-known-is-retired.md) (§2's Already-known half; Discard stays an answer)** · Date: 2026-12-17 · Author: Justin + OpenCode

Specified in [#4169](https://github.com/justin-hayes/mouseion/issues/4169).
Supersedes
[ADR 0181](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md),
[ADR 0191](0191-the-checklist-merges-priming-and-screening.md), and parts of
[ADR 0179](0179-screening-answers-already-known-many-words-at-a-time.md),
[ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md) and
[ADR 0196](0196-coming-up-is-retired.md) (§9 lists each). The stored shape is
settled here, before any SQL is written
([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

## Context

The **Checklist** is the Study surface where a learner answers Already known
for many words at once. Since
[#4154](https://github.com/justin-hayes/mouseion/pull/4154)
([ADR 0196](0196-coming-up-is-retired.md)) it has one source, **Most common**:
Checklist pages of up to 40 of the language's most common words met in Read
text, each starting as Already known, which the learner may turn into Not yet
or Discard. It is offered only for an Acquiring language with External
frequency evidence.

To support that one page, Study carries:

- its own candidate query and order: ADR 0181's lemma frequency weighted by
  part-of-speech share, used nowhere else;
- a 40-a-day limit on screened first reviews that spreads Already-known
  answers over later Study days;
- a reservation of planned new words against the daily plan;
- a **Not yet** answer and table that exist only to keep a word off later
  Checklist pages;
- the "External frequency evidence" offering rule;
- a Checklist link with waiting and checked figures on Study details and the
  Study overview row, and a completion notice;
- redirects for three generations of retired addresses: Priming, Screening
  and Coming up.

Its value is unproven, and a learner can already answer **Already known** when
Study introduces a word, with the word in its sentence. The Checklist is a
second, parallel way to claim knowledge, and every Study change has to work
around it.

## Decision

### §1 The Checklist is retired

The Checklist, its one source Most common, the Checklist page and the Not-yet
answer are retired.

Reason: a second, parallel way to claim knowledge whose value is unproven and
whose machinery every Study change has to work around. Already known when
Study introduces a word, in its sentence, already covers a word the learner
knows.

No bulk Already-known route replaces it.

### §2 Already known and Discard remain Study answers

Already known stays an answer when Study introduces a word (source
`introduction`, Mature at once, unchanged). Discard stays an answer on
introduction and on a review. Neither is offered anywhere else.

### §3 Recorded answers stand

A word answered Already known on a Checklist page (or a Screening page before
it) keeps its Study progress, its scheduled first review and its Already-known
event with source `screening`. Its awaiting-first-material placeholder
(omission reason `screening`) is still replaced by real Study material
prepared from Read text within the existing lead, as ADR 0179 §8 describes.
Nothing is backfilled, rewritten or deleted. Discards made on Checklist pages
stand. Words answered Not yet are ordinary candidates, as they already are.

### §4 No new screened first reviews

The 40-a-day limit on screened first reviews (ADR 0179 §7, ADR 0196 §5) has
no new entries. Already-spread first reviews keep their due dates.

### §5 Old addresses record nothing

The Checklist landing address, the Most-common page, its Confirm form, and
every earlier Priming, Screening and Coming-up GET address and form endpoint
redirect to the language's Study page and record nothing (following ADR 0191
§7 and ADR 0196 §6). Forged posts stay 403 as today.

### §6 Study shows no Checklist

Study details and the Study overview row show no Checklist link or figures.
Study's completion notice has no Checklist variant, and an old
`finished=checklist` parameter is ignored.

### §7 What frequency keeps

The External frequency tables, their generator, the Study frequency floor
([ADR 0160](0160-study-frequency-floor.md)), the Production
band and the forecast stay. ADR 0181's order and the "External frequency
evidence" offering predicate are retired with the Checklist.

### §8 The stored shape

The Not-yet table (`study_screening_not_yet`) is dropped by a forward-only
migration once no code reads it. The Already-known event table and its
`screening` source value stay as history. This is destructive DDL, so its
ticket documents recovery (restore from backup, not the down migration) per
ADR 0038.

### §9 Supersessions

- [ADR 0179](0179-screening-answers-already-known-many-words-at-a-time.md)
  (whole, except §6 and §8 as they describe words already recorded).
- [ADR 0181](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md)
  (whole).
- [ADR 0191](0191-the-checklist-merges-priming-and-screening.md) (all
  remaining clauses).
- [ADR 0196](0196-coming-up-is-retired.md) §5 and §6's redirect target.
- [ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md)'s reservation
  of planned new words against Most common.

The ADR status lines of 0179, 0181, 0191 and 0196 are updated to point at ADR
0197, following ADR 0196's precedent.

## Consequences

- Study is the one place a learner says they already know a word, as it is
  introduced in its sentence. No language has a Checklist or a Checklist link.
- Words already answered Already known on a Checklist or Screening page stay
  Mature; their first reviews keep their days and still get real Study
  material from Read text. Discards stand; Not-yet answers claimed nothing and
  are dropped with their table.
- Stale Checklist, Most-common, Priming, Screening and Coming-up links and
  forms are harmless: they land on Study and record nothing.
- Every code path that exists only for the Checklist goes: Most common's
  candidates and order, the first-review spread, the planned-new-word
  reservation, the External-frequency-evidence offering rule and the
  `screened` progress flag.
- The `study_screening_not_yet` table goes in a final, human-reviewed
  migration, after every reader is gone.

## Alternatives considered

- **Keep Most common as the Checklist's one source.** Rejected: it keeps a
  second, parallel way to claim knowledge, with its own order, limit,
  reservation and offering rule, for unproven value.
- **Replace it with another bulk or placement route.** Rejected: Already known
  on introduction, with the word in its sentence, already covers a word the
  learner knows.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0160: Study frequency floor](0160-study-frequency-floor.md) (kept)
- [ADR 0179: Screening answers Already known many words at a time](0179-screening-answers-already-known-many-words-at-a-time.md) (superseded except §6 and §8)
- [ADR 0181: Screening orders words by lemma frequency weighted by part-of-speech share](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md) (superseded)
- [ADR 0191: The Checklist merges Priming and Screening](0191-the-checklist-merges-priming-and-screening.md) (superseded)
- [ADR 0193: One daily session works from a daily plan](0193-one-daily-session-works-from-a-daily-plan.md) (Most common reservation retired)
- [ADR 0195: Study ends on the overview, and Study priority retires](0195-study-ends-on-the-overview-and-study-priority-retires.md) (Checklist link retired by §6)
- [ADR 0196: Coming up is retired](0196-coming-up-is-retired.md) (§5 and §6's redirect target superseded)
- [Study](../features/study.md)
