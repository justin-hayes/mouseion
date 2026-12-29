# ADR 0206: Learners can mark words known

Status: **Accepted; implementation follows [#4320](https://github.com/justin-hayes/mouseion/issues/4320); §§7–9 amended by [ADR 0208](0208-corpus-opens-on-a-vocabulary-view-across-books.md); §§7–8 amended by [ADR 0213](0213-vocabulary-short-label-and-corpus-language-selector.md) (label only)** · Date: 2026-12-21 · Author: Justin + OpenCode

Specified in [#4320](https://github.com/justin-hayes/mouseion/issues/4320).

Supersedes [ADR 0202](0202-already-known-is-retired.md) §1's sentence "No way
to claim knowledge remains" and the matching Consequence. Amends
[ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md) (Mature
as the one claim of knowledge, §3's coverage numerator, and the rejected bulk
"mark as known" alternative) and
[ADR 0146](0146-learners-can-discard-study-items.md) §3, §6 and §8. Relies on
[ADR 0146](0146-learners-can-discard-study-items.md) §2, §4 and §5 and on
[ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md) for the Daily
plan. A structural migration extends the Discard table and adds an event table
(§11).

## Context

Study introduces new words by the reading tiers and then by frequency
([ADR 0156](0156-reading-driven-new-words.md)). Nothing asks whether the
learner already knows a word before it takes a new-word slot, and once it is in
study it costs reviews for weeks before it is Mature. For a learner who reads
well, many of those slots and reviews go to words they have known for years,
not to the words that most help them understand what they are reading now.

The learner's answers today are wrong for such a word. **Got it** brings it to
Mature through about three weeks of reviews. **Discard** takes it out of Study,
but says it is not worth learning, takes its tokens out of the coverage total
instead of counting them as understood, and is only reachable once Study shows
the word. **Already known** was retired by ADR 0202 because it let a learner
claim knowledge without the early reviews that would catch a false claim.

That concern is real, and this ADR accepts the trade it names: the learner's
judgement over a review check, for words the learner chooses. Three things
differ from the retired Already known and Checklist. The claim is a status the
learner can see, list and undo at any time, not an answer folded into Study
progress as Mature. It is made from the learner's own reading (a Book's word
list, filtered as they choose) or from a card Study is showing, not from a
screening surface Study drives. And it never becomes Mature, so Mature keeps
meaning what reviews earned.

## Decision

### §1 Marked known is a claim of knowledge

**Marked known** is a learner status on a word: the learner says they know it,
so Study spends no time on it. No review checks the claim. It is not Mature,
and a word never becomes Mature by being marked. Mature stays the claim of
knowledge reviews earn; Marked known is the second, unchecked claim. This
supersedes ADR 0202 §1's "No way to claim knowledge remains" and amends ADR
0136's rule that Mature is the one claim of knowledge and ADR 0146 §3's
restatement of it. ADR 0202's other decisions stand: the introduction card
still has only Again and Got it as answers, and the `3` key still does nothing.

There is one level. There is no "familiar" or partial claim: a word the learner
half knows is a word Study is for.

### §2 It is keyed like Discard, for words only

A Marked known word is the owner, study language and vocabulary identity
(canonical lemma, part of speech, lexical discriminator), as ADR 0146 §2 keys a
Discarded word. It applies across the whole Corpus in that language, including
Books added later, and confirmed Lemma corrections apply: an occurrence
corrected to a Marked known identity is Marked known. Another part of speech
of the same lemma is a separate word. Idioms cannot be marked.

### §3 Coverage counts it as covered

Tokens whose effective vocabulary identity is Marked known count as covered in
Mature coverage, in the lighter in-study figure and in the Vocabulary coverage
band, exactly as a Mature word's tokens do, and they stay in the
analyzable-token total. No coverage surface shows a separate Marked known share;
a Book's word list shows which words are marked (§7). This amends ADR 0136 §3
and ADR 0146 §6, whose subtraction from the total stays for Discarded words
only.

### §4 Study never offers it

A Marked known word is not a new-word candidate, gets no recognition or
Production reviews, no First Production attempt, and no Study material or
Review context preparation, as ADR 0146 §4 holds a Discarded item. Marking a
word whose entry is in today's Daily plan removes that entry with the reason
`marked_known`, as a discard does (ADR 0146 §4): nothing replaces it, it does
not count against New words a day, and Undo (§8, §10) restores it in place on
the same Study day.

### §5 A word in study is held, and unmarking shifts its schedule

A Marked known word that was in study keeps its Study progress and Learned
meaning, gets no reviews and does not fall overdue, as ADR 0146 §5 holds a
Discarded item. **Unmark** ends the hold: a word that was in study resumes with
its due date moved later by the time it was held, as Restore does; a word never
introduced becomes an ordinary new-word candidate again. A word held first as
Discarded and then Marked known is held from the discard.

### §6 Marked known and Discarded exclude each other

A word is at most one of Marked known and Discarded. Marking one Discarded word
replaces its Discard, and Discarding a Marked known word replaces its mark; in
both the word stays held from when its hold began (§5). Bulk marking (§8) skips
Discarded words.

### §7 Book detail's Words in this book marks and unmarks

Each word row of a Book's **Words in this book** list carries **Mark as known**,
or **Unmark** when the word is Marked known. A Discarded row carries **Restore**
and **Mark as known**. Marked known is a word state beside Not yet introduced,
In study, Mature and Discarded, shown on the row and offered as a state filter.
This amends ADR 0146 §8: restoring is no longer the only vocabulary edit the
page makes.

### §8 Bulk marking works on one page of the list

Each word row has a checkbox, and the list has one that selects every row on
the current page (at most `VocabularyBrowsePageSize`, 25). With rows selected,
the list offers **Mark as known** and **Unmark**. Bulk Mark as known applies to
every selected Not yet introduced, In study or Mature word and skips Discarded
rows; bulk Unmark applies to the selected Marked known words. There is no
confirmation and no action across pages or across the whole filter.

After a single or bulk action the page shows what it did ("Marked 18 words
known") with **Undo**, which reverses exactly that action: the marks or unmarks,
any Discard a single-row mark replaced, the due-date shift an Unmark applied and
the Daily plan entries it removed or restored the same Study day. Undo is
offered while no later Study action in that language followed it: a graded
review, a Production grade, a report, a discard, or another mark or unmark.
This amends the rejection of bulk "mark as known" in ADR 0136's Alternatives:
the batch is one page the learner filtered and sees, every word stays listed
and reversible, and nothing becomes Mature.

### §9 The Corpus page lists Marked known words

The Corpus page lists the language's Marked known words beside its Discarded
items, each with **Unmark**, with the same row checkboxes, select-page checkbox
and Undo as §8, offering only **Unmark**. The Study overview shows a **Marked
known N** link beside the Discarded count, to that list.

### §10 Study cards offer Mark as known in their More menu

On a word's introduction card and on its reviews in Today, the More menu offers
**Mark as known** beside Discard, naming the headword and part of speech and
saying it applies everywhere. It is not an answer button and has no key. It
takes effect at once, with an undo on the next card, as Discard does (ADR 0146
§1). Idiom cards do not offer it.

### §11 Storage extends the Discard table

A structural migration adds to `study_discard`:

- `disposition`, text, not null, default `'discarded'`, checked to
  `'discarded'` or `'marked_known'`, with a check that `'marked_known'` rows
  have `item_kind = 'word'`;
- `disposition_at`, the database time the row took its current disposition,
  not null, backfilled from `recorded_at` in the same migration (the table's
  existing rows are all discards, so this is part of the structural change, not
  a separate data backfill).

The existing unique identity index then enforces §6. `discarded_at` keeps its
meaning as the start of the hold, so §5's shift reads it for both dispositions.
Every reader that means Discarded (the Study overview count, the Corpus page's
Discarded list, the word state, coverage's total subtraction) filters on
`disposition = 'discarded'`; every reader that means held (Study eligibility,
preparation, `ListStudyProgress`'s hold) keeps reading every row.

A new learner-owned table, `study_known_mark_event`, records each mark and
unmark: owner, language, vocabulary identity, `action` (`'mark'` or
`'unmark'`), a `batch_id` shared by one single or bulk action, whether the mark
replaced a Discard, the held-since time and due-date shift Undo needs, and
`occurred_at` and `recorded_at`. Undo deletes its batch's events, as Discard's
undo deletes the discard. The word's Study evidence lists its remaining mark and
unmark events, and the Undo window's "later Study action" count (§8) includes
them. Both changes are additive and forward-only (ADR 0038, ADR 0070), and rows
are deleted with their owner.

## Consequences

- Coverage is no longer Mature words alone: Marked known words enter its
  numerator, so a Book's band can rise on the learner's word with no review.
- Study's new-word slots and reviews go to words the learner has not marked,
  which is the point: more of Study goes to the words of the current reading.
- A false mark is never caught by Study. The learner finds it on the Corpus
  page or in a Book's word list, filtered to Marked known, and unmarks it.
- `study_discard` now holds two kinds of row. Code that meant "Discarded" must
  say so with the disposition filter (§11); code that meant "held" is
  unchanged.
- Words answered Already known before ADR 0202 stay Mature with their events
  (ADR 0202 §2); they are not converted to Marked known.

## Alternatives considered

- **Bring back Already known as an answer.** Rejected: it made a claimed word
  Mature, so Mature stopped meaning what reviews earned, and it was reachable
  only as Study introduced the word.
- **Check claims with later confirmation reviews.** Rejected: it brings back the
  event bookkeeping ADR 0202 removed and spends the review time this exists to
  save.
- **Count Discarded words as covered.** Rejected: Discard means not worth
  learning, such as *31er*, and ADR 0146's reason for leaving the total stands.
- **A "familiar" second level** counted only in the in-study figure. Rejected:
  a half-known word is what Study is for, and two claims double every surface.
- **Mark every word matching the filter.** Rejected for now: one click could
  claim hundreds of unseen words. It can be added later with a count to confirm.
- **A separate `study_known_mark` table.** Rejected: mutual exclusion with
  Discard would live in every write path instead of in the unique index, and
  every hold reader would read two tables.
- **Mark Idioms.** Deferred: Words in this book lists only words, and adding
  Idioms later undoes nothing here.

## Related

- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0146: Learners can discard Study items](0146-learners-can-discard-study-items.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
- [ADR 0193: One daily session works from a daily plan](0193-one-daily-session-works-from-a-daily-plan.md)
- [ADR 0202: Already known is retired](0202-already-known-is-retired.md)
