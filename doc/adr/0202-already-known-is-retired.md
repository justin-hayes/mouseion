# ADR 0202: Already known is retired

Status: **Accepted; implementation follows [#4240](https://github.com/justin-hayes/mouseion/issues/4240)** · Date: 2026-12-18 · Author: Justin + OpenCode

Specified in [#4240](https://github.com/justin-hayes/mouseion/issues/4240).
Supersedes the Already-known half of
[ADR 0197](0197-the-checklist-is-retired.md) §2; Discard stays an answer on
introduction and review. No migration is needed: the stored shape stays as
ADR 0197 §8 settled it.

## Context

**Already known** is the answer a learner can give when Study introduces a
word: the word enters study Mature, and the answer is recorded as an event,
never as a grade. It has its own event table, evidence row and Report/Discard
undo-safety count, so every Study change has to work around it.

It also lets a learner claim knowledge without the early reviews that would
catch a false claim. Got it already brings a known word to Mature through
graded reviews, and Discard stays the answer for a word the learner does not
want to study. This is the same reasoning
[ADR 0197](0197-the-checklist-is-retired.md) §1 applied to the Checklist.

## Decision

### §1 Already known is retired

The introduction card, for a word and for an Idiom, offers only **Again** and
**Got it**. There is no Already-known control, and the `3` key does nothing on
the card and is not reassigned. No way to claim knowledge remains: a word
becomes Mature only through graded reviews, and Discard stays an answer on
introduction and on review.

### §2 Recorded answers stand

Words answered Already known before this change (sources `introduction`,
`screening`, `backfill` and `priming`) keep their Mature progress, due dates
and events. Nothing is rewritten, demoted or rescheduled (as ADR 0197 §3). The
Study evidence view keeps listing past Already-known events.

### §3 Old address records nothing

`POST /study/already-known` joins the retired Study form addresses (ADR 0197
§5): it checks CSRF and the served language, redirects to the language's Study
page and records nothing. The day-plan entry stays incomplete, so the word is
introduced again. Forged posts stay 403 and an unserved language stays 404.

### §4 The table stays, and no write remains

`study_already_known_event` and its CHECK constraint stay unchanged; no
migration changes them. The write path is deleted: the handler,
`StudyAlreadyKnownOffered`, `StudyAlreadyKnownMemory` and the record type and
constants used only for writing, the `RecordStudyAlreadyKnown` store methods
(Postgres, fixture store, store contract and webapp interfaces), the
`InsertStudyAlreadyKnownEvent` query, and the template form and its CSS. Read
paths stay: the evidence query and the `StudyActionSince` count.
`ListStudyAlreadyKnownEvents` goes once nothing production calls it, and its
tests read the evidence query instead.

### §5 Supersessions

This ADR supersedes the Already-known half of
[ADR 0197](0197-the-checklist-is-retired.md) §2. Discard stays an answer on
introduction and on review.

## Consequences

- Study's introduction card has two answers, Again and Got it, for words and
  Idioms.
- A word becomes Mature only through graded reviews. Existing Already-known
  progress, due dates and events stand, and the evidence view still shows them.
- Stale `/study/already-known` links and forms are harmless: they land on the
  language's Study page and record nothing.
- The `study_already_known_event` table remains for history; no code writes it.

## Related

- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0197: The Checklist is retired](0197-the-checklist-is-retired.md) (§2's Already-known half superseded)
