# ADR 0141: Boosts order new words; the Current reading is a focus

Status: **Partially superseded by [ADR 0156](0156-reading-driven-new-words.md) for new-word ordering and sentence choice; implemented (#2969); amended by ADR 0146 (Boost completion), ADR 0153 (Current reading can be removed)** · Date: 2026-11-28 · Author: Justin + OpenCode

Decided in [#2842](https://github.com/justin-hayes/mouseion/issues/2842).
Amends [ADR 0078](0078-book-dispositions-and-current-reading.md),
[ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md) §2 and
[ADR 0137](0137-idioms-are-study-items.md) §4. It settles the stored shape
before any SQL is written (ADR 0038, ADR 0070).

## Context

ADR 0136 §2 lets the Current reading's words come first in Study until the Book
reaches a fixed 98% Target coverage, and ADR 0137 §4 extends that to the Book's
Idioms. The rule is implicit: starting a Book changes the order of new words,
and the learner cannot ask for it, bound it or see when it ends. Target coverage
is a single number for every language, and it depends on the Book being read
now rather than on a choice the learner made about the words.

## Decision

1. **The Current reading has no effect on Study.** It no longer orders new
   words or Idioms, and Target coverage retires. This amends ADR 0078's use of
   the Current reading as a Study input, ADR 0136 §2 (the 98% boost and the
   target) and ADR 0137 §4 (the Current reading's Idioms first). The Current
   reading stays the learner's focus in Reading.
2. **A Boost is the only way a Book's words come first.** The learner starts a
   Boost on a Book from Book detail or the Current reading's hero. While it
   is not complete, its remaining items lead the new-word stream. Active
   Boosts interleave round-robin, most recent first, each in its own ranking,
   with an item listed twice counted once. Everything
   else keeps the ordering ADR 0136 and ADR 0137 define, by frequency across
   the To Read Books.
3. **Sentence preference follows the Boost.** Where Study material or an
   Idiom's sentence preferred the Current reading's Book, it prefers the
   Book of the most recent active Boost listing the item, and has no Book
   preference when none lists it.
4. **Stored shape.** A Boost belongs to one owner, one study language and one
   Book. It records its creation time and, once ended, an end time and a
   reason: removed by the learner, or the Book was removed from Reading. It
   holds a fixed, ranked list of Study items, taken when the Boost starts, by
   the identity Study progress uses (language, canonical lemma, part of speech,
   lexical discriminator, item kind). The list does not change when the Book is
   re-analysed. A Boost follows the language's idiom switch, like Study
   candidates, and includes only Idioms whose counts are ready when it starts.
5. **Completion is derived, not stored.** A Boost is complete when none of its
   items remains: each is in study by the predicate Study already uses, or is
   unpreparable (a reopenable omission counts while it is omitted), or has no eligible
   occurrence left in the Book after a correction or exclusion. No completion state or time
   is written, so a reopened omission makes its item remaining again.
6. **No backfill.** Existing Current readings start no Boost, and the first
   release has no Boosts until the learner starts one.
7. **Removing a Book from Reading ends its Boosts** with the reason above. The
   Current reading cannot be removed, so this applies to other Books.

## Consequences

- Study ordering takes the active Boosts rather than a Current-reading flag.
  Preparation targets still count pending and ready words toward the window, so
  a Boost's items are prepared first and the batch falls back to ready words
  while they wait.
- Retired with Target coverage: the Target coverage text in Reading, the
  Current-reading coverage read, and the Current-reading tie-breaks in Study.
- A migration adds the Boost tables and no data change. It is forward-only in
  production.

## Amendment (2026-12-02)

[ADR 0153](0153-book-reading-state-is-a-projection.md) retires decision 7's rule
that the Current reading cannot be removed. Remove applies to it too; the next
most recently read Started Book becomes the language's Current reading, if any.

## Superseded by ADR 0156 (2026-12-04)

[ADR 0156](0156-reading-driven-new-words.md) supersedes decisions 1 and 2: the
Current reading orders new words again, and a Boost is no longer the only way a
Book's words come first. Reading position, Upcoming text, Lookups and Encounters
order new words in tiers, with Boost items still leading until Spec B retires
Boosts. Decision 3's sentence preference is narrowed by ADR 0156's no-spoiler
rule: a sentence from the unread part of a Started Book is never chosen. The
rest of this record stands.
