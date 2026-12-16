# ADR 0194: Set aside replaces Discard and Study reports

Status: **Proposed** · Date: 2026-12-16 · Author: Justin + OpenCode

Amends [ADR 0146](0146-learners-can-discard-study-items.md) (Discard becomes
Set aside) and [ADR 0135](0135-study-reports.md) (a Study report is no longer
made on the card; it is one way of sorting a set-aside word). Amends
[ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md) §7 only in name:
the `discarded` and `held` removal reasons become `set-aside`. The stored shape
is settled here, before any SQL is written
([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).
[ADR 0195](0195-today-sorts-out-known-words.md) and
[ADR 0196](0196-priming-is-its-own-surface-again.md) depend on it.

## Context

A Study card offers several ways out besides its answers:

- **Discard** (ADR 0146) holds the item across the Corpus. It keeps its Study
  progress, claims no knowledge and is restored from the Corpus page.
- **Report** (ADR 0135) opens a form with a choice of two kinds and a message
  box. A **Wrong word** report holds the word and leads to a remediation
  screen. An **Unsuitable context** report retires one sentence for the word and
  does not hold it.
- **Don't practise producing** (ADR 0192 §4) drops only the word's Production
  cards.

To get a card out of the way, the learner has to decide on the card which of
these it is and fill in a form for one of them. Often the learner does not want
to decide there: the word is known well enough not to need studying, its
sentence is odd, or the word looks wrong. Discard already does what all of
these need first: it holds the word and keeps its progress. Only the reason
differs, and the reason can be given later.

## Decision

### §1 One way out

**Set aside** replaces Discard and the on-card Study reports. It is offered on
every Study card, on the front and on the answer side: introduction and review
cards in Today, Production cards and Primer cards. It is one tap, with no form.
**Don't practise producing** stays as the separate control for dropping only a
word's Production cards.

### §2 What Set aside does

- It acts on the item's vocabulary identity, as Discard does, so every card of
  that word or Idiom stops, whichever card it was set aside from. Another part
  of speech of the same lemma stays a separate item.
- A **set-aside** item claims no knowledge. A set-aside item in study keeps its
  Study progress, gets no reviews and does not fall overdue, Mature items
  included. Its tokens leave the analyzable-token total of Mature coverage, as
  a Discarded item's do today.
- Study never offers it again (as a new word, a review, a Production card or a
  Primer card) until it is sorted.
- It records the card it was set aside from: the Study material or Review
  context the card showed, if any. A Primer card records its Study material.
- The next card shows the status line "Set aside *word*." with **Undo**, in the
  established Discard pattern. Undo deletes the set-aside record and restores a
  daily-plan entry it removed, as ADR 0193 §7 restores a same-day Discard.

### §3 Sorting

A set-aside item stays set aside until the learner sorts it. Not sorting it is
an answer in itself: it is how the learner says "not worth studying". The
Corpus page's Discarded list becomes the **Set aside** list, and each row
offers:

- **Restore**: the item returns to Study where it was.
- **Already known**: the item is restored as Mature, with an Already-known
  event, its first review spread as ADR 0195 §5 spreads it. For a word the
  learner has never met in Read text, the claim waits until the word is first
  met (ADR 0191 §4's rule). An item already in study as Mature is not offered
  this.
- **Wrong word**: when the recorded card showed an occurrence, opens today's
  remediation screen for it, as a Wrong-word report does now. The item stays
  set aside until the correction is confirmed or the report dismissed.
- **Bad sentence**: when the recorded card showed a sentence, retires that
  sentence as an Unsuitable-context report does now, and restores the item.

Wrong word and Bad sentence are not offered when no card was recorded. The
notes box of a Study report is retired.

### §4 Daily plan

A set-aside item's daily-plan entries leave the plan with the reason
`set-aside`, which replaces `discarded`; a word held by Wrong word is set aside,
so `held` is no longer written. `withdrawn` and `reintroduced` are unchanged:
a correction confirmed from the remediation screen and a retired introducing
sentence have the same effect on the plan as today.

### §5 Existing data

- Every Discarded item becomes a set-aside item with no recorded card.
- Every open Wrong-word report becomes a set-aside item whose recorded card is
  the reported Study material, sorted as Wrong word: its remediation screen
  stays reachable from the Set aside list.
- Closed reports and Unsuitable-context reports are history and are not
  converted.

### §6 Stored shape

Forward-only and additive, with no table renamed (ADR 0038, ADR 0070):

- `study_discard` stays the store of held items; a set-aside item is a row of
  it. It gains two nullable columns recording the card: `card_material_id`
  (foreign key to `study_material`) and `card_review_context_id` (foreign key
  to `study_review_context`), at most one of them set.
- `study_report` stays the store of Wrong-word and retired-sentence outcomes,
  now written by sorting. Its `note` column is no longer written.
- The `study_day_plan_item.removed_reason` check gains `set-aside`; the old
  values stay allowed for history.
- The conversion in §5 is a data-only backfill in its own migration, separate
  from the structural change, idempotent by its natural keys.

## Consequences

- Every card has one way out besides its answers, and the learner never has to
  classify a problem while studying.
- A word with a bad sentence is held until the learner sorts it; today an
  Unsuitable-context report keeps it in Study. The learner who wants it back
  sooner sorts it as Bad sentence.
- Setting aside a Mature word because it is well known stops its reviews but
  does not count it as known. Counting such words would need a separate state;
  it can arrive later as another way to sort.
- The Set aside list carries every capability the card menus had, so nothing
  is lost when the card controls go; a fuller sorting surface can come later.
- The migrations need human review.

## Alternatives considered

- **Keep Discard and add Set aside beside it.** Rejected: two nearly identical
  ways out on every card, and Discard already does what Set aside needs.
- **Set aside, Flag (Report) and Discard on every card.** Rejected: it keeps
  the on-card decision this ADR removes.
- **Offer the reason right after Set aside.** Rejected: the learner wanted one
  tap; the Set aside list asks later.
- **Hold only the card kind it was set aside from.** Rejected: it would bring
  back a choice of ways out; Don't practise producing already covers the one
  per-kind case.
- **Name it Park or Not now.** Rejected: Set aside says plainly what happens.
  "Set aside" leaves On hold's _Avoid_ list; a Book is put On hold.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
- [ADR 0135: Study reports](0135-study-reports.md) (amended)
- [ADR 0146: Learners can discard Study items](0146-learners-can-discard-study-items.md) (amended)
- [ADR 0192: Production cards activate intermediate vocabulary](0192-production-cards-activate-intermediate-vocabulary.md) (§4 kept)
- [ADR 0193: One daily session works from a daily plan](0193-one-daily-session-works-from-a-daily-plan.md) (§7 reasons renamed)
- [ADR 0195: Today sorts out known words](0195-today-sorts-out-known-words.md)
- [ADR 0196: Priming is its own surface again](0196-priming-is-its-own-surface-again.md)
- [Study](../features/study.md)
