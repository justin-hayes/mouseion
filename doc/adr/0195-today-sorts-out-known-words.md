# ADR 0195: Today sorts out known words

Status: **Proposed** · Date: 2026-12-16 · Author: Justin + OpenCode

Blocked by [ADR 0194](0194-set-aside-replaces-discard-and-study-reports.md),
whose Set aside it counts. Supersedes the Most-common source of
[ADR 0191](0191-the-checklist-merges-priming-and-screening.md) (decision 2's
Most common, and decisions 3 and 5 for it), and with it
[ADR 0179](0179-screening-answers-already-known-many-words-at-a-time.md) and
[ADR 0181](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md).
Amends [ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md) §5, §6
and §7 for new-word entries. The stored shape is settled here, before any SQL
is written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

## Context

ADR 0179 made Screening, now the Checklist's Most-common source, for a learner
who already reads a language well and starts Mouseion with almost nothing in
Study. Already known was the only way to say they knew a word, and it was capped
by the daily new-word limit, so clearing the words they already knew would
take months. The Checklist page answers Already known forty words at a time,
apart from Today.

Since ADR 0193, Today is one session from a daily plan, and New words a day is
the learner's own setting. The cap that made a separate surface necessary is
now a rule of the plan: an Already-known answer completes a new-word entry and
uses up one of New words a day. If Already known and Set aside did not use up
the limit, the learner could sort out known words in Today, one card at a time,
and the Most-common source would have no reason to exist apart from it.

The learner accepts the extra taps of one card per word: at the frequencies
that matter, they were changing most of a Checklist page anyway.

## Decision

### §1 Most common is retired

The Most-common source, its Checklist page, its landing-page entry and its
figures on the Study and Done links are retired. Its address and its Confirm
endpoint redirect to the language's Study page and record nothing. Words
answered Not yet on a Most-common Checklist page return to the ordinary new-word
order. Words already made Mature by it stay Mature.

### §2 New words a day counts words taken into study

A new-word entry counts towards New words a day only when the word is taken
into study: answered Again or Got it at its introduction. An entry answered
**Already known** completes without counting, and one **Set aside** leaves the
plan without counting (ADR 0194 §4).

### §3 The plan refills

When a new-word entry completes as Already known or leaves as Set aside, the
plan adds the next ready candidate in the reading-driven order (ADR 0156) in
its place, at any time of the day. This amends ADR 0193 §6 ("nothing else adds
entries" once a card is shown) and §7 ("nothing replaces a removed new word")
for these two answers only; every other removal is still not replaced.

- "N left" is unchanged by the answer, because the replacement takes the
  answered entry's place.
- When no ready candidate is left, nothing replaces the entry, and the session
  finishes with fewer new words. This is meant to be rare (§6).
- A same-day Undo of a Set aside restores the entry and removes its replacement
  if the replacement has not been shown.

### §4 Already known on the front

The introduction card offers **Already known** on its front as well as on its
answer side, so a word the learner knows costs one tap. Its keyboard shortcut
(3) works on both sides. A repeat is still never offered Already known.

### §5 Every Already known is spread

Every Already-known answer, in Today or from sorting a set-aside word (ADR 0194
§3), makes the word Mature at once with its first review spread at most 40 a
Study day, as Checklist claims are spread today. `ScreeningFirstReviewsPerDay`
is renamed `AlreadyKnownFirstReviewsPerDay`, still 40.

### §6 Preparation runs ahead

The plan's preparation prepares Study material ahead for more candidates than
New words a day: the setting divided by the share of the language's recent
introductions that were taken into study, at least New words a day and at most
`NewWordPoolMultiple` (5) times it. The recent share is taken over the last
`NewWordPoolWindow` (100) introduction answers, and is 1 until there are any.
Both constants are starting values, not tuned.

## Stored shape

Forward-only and additive, with no backfill (ADR 0038, ADR 0070):

- `study_day_plan_item` gains a nullable `completed_answer` text column,
  checked to `taken` or `already-known`, set with `completed_at`. A new-word
  entry counts towards New words a day when it is not removed and its answer is
  not `already-known`.
- A replacement entry is an ordinary new `study_day_plan_item` at a sparse
  position just after the entry it replaces.
- `study_screening_not_yet` is no longer read or written. Dropping it is left to
  a later, human-reviewed migration.

## Consequences

- An experienced learner sorts out known words in Today, one card each, and
  keeps going until New words a day is used up, with no separate surface.
- Every sorted-out word costs a provider call, where the Checklist page cost
  none. The pool's upper bound caps how far that spending runs ahead.
- Already-known first reviews arrive spread out however many are answered in a
  day.
- The Checklist is left with Coming up only, until ADR 0196 retires it.
- The migration needs human review.

## Alternatives considered

- **Keep the Most-common Checklist page beside Today.** Rejected: the page
  existed to get around the daily limit; a second surface for the same answer
  is what ADR 0191 set out to remove.
- **A Wanted tier for words answered Not yet.** Withdrawn with Not yet: on a card
  with a reveal, a word the learner does not know is simply studied.
- **Prepare material only on demand.** Rejected: the learner would wait at
  every refill.
- **No upper bound on the pool.** Rejected: an unbounded pool spends provider
  calls on words the learner is likely to answer Already known.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
- [ADR 0179: Screening answers Already known many words at a time](0179-screening-answers-already-known-many-words-at-a-time.md) (superseded)
- [ADR 0181: Screening orders words by lemma frequency weighted by part-of-speech share](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md) (superseded)
- [ADR 0191: The Checklist merges Priming and Screening](0191-the-checklist-merges-priming-and-screening.md) (Most common superseded)
- [ADR 0193: One daily session works from a daily plan](0193-one-daily-session-works-from-a-daily-plan.md) (§5–§7 amended)
- [ADR 0194: Set aside replaces Discard and Study reports](0194-set-aside-replaces-discard-and-study-reports.md)
- [Study](../features/study.md)
