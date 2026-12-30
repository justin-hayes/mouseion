# ADR 0207: Marked known holds recognition only

Status: **Accepted; implementation pending; §1 amended by [ADR 0208](0208-corpus-opens-on-a-vocabulary-view-across-books.md); §1 amended by [ADR 0213](0213-vocabulary-short-label-and-corpus-language-selector.md) (label only)** · Date: 2026-12-21 · Author: Justin + OpenCode

Amends [ADR 0206](0206-learners-can-mark-words-known.md) where it holds a
Marked known word out of all Study, and clarifies the hold condition for
Production in [ADR 0166](0166-production-cards-in-keep-going.md) §4 and
[ADR 0192](0192-production-cards-activate-intermediate-vocabulary.md) §3.

## Context

A learner may recognise a word in reading and still want to practise producing
it. Under ADR 0206, marking the word known frees recognition time but also
stops Production. Treating the mark as proof of maturity would go too far the
other way: it would let the claim qualify a word for Production without the
recognition reviews that normally earn maturity.

## Decision

### §1 The mark holds recognition

**Mark as known for recognition** is offered on recognition cards and in a
Book's **Words in this book** list, including its bulk action. The status stays
**Marked known** and counts toward reading coverage as before. Production
cards no longer offer the mark; **Don't practise producing** and **Discard**
remain available there. Vocabulary identity and language-wide scope stay as
defined in ADR 0206.

Marking a word suppresses its introduction, recognition reviews, and
recognition material and Review-context preparation. It removes only the
word's active recognition and new-word entries from today's daily plan
with reason `marked_known`. An active Production entry stays in place.

### §2 Production keeps its entry requirements and schedule

A Marked known word gets Production reviews and a first Production attempt
when it otherwise qualifies. It must still be Mature and meet the existing
Production choice or frequency rules. A word marked before it becomes Mature
does not start Production while the mark is active. The mark does not change
Production progress, review history, choice or due date.

Production can use the word's existing introducing sentence or a previously
used Review context under the usual sentence requirements. If neither
provides a usable sentence, Study skips the Production card. Study does not
prepare new recognition material or Review contexts to supply it.

### §3 Unmark, Undo and Discard

**Unmark** ends the recognition hold and shifts only the recognition due date
by the time held. A never-introduced word becomes a new-word candidate again.
Undo restores or removes only the recognition entries affected by the mark or
unmark, following ADR 0206's same-day rules. The Undo window is unchanged:
a subsequent Production grade in the same language closes it.

**Discarded** and **Marked known** still replace each other. Discarding a
Marked known word holds both recognition and Production. Marking a Discarded
word known replaces the full hold with a recognition hold, retaining the
original recognition hold start. The next daily plan checks whether the word
qualifies for Production; a Production card already removed from today's
plan stays removed.

### §4 Existing marks

Existing marks take on the same recognition-only meaning without requiring
the learner to unmark and mark again. Keep each mark and its progress. The
next daily plan can schedule eligible Production cards again; applying the
new rule does not reopen Production entries already removed from today's plan.
