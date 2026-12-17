# ADR 0179: Screening answers Already known many words at a time

Status: **Superseded by [ADR 0197](0197-the-checklist-is-retired.md) (whole, except decisions 6 and 8 as they describe words already recorded); was implemented by [#3682](https://github.com/justin-hayes/mouseion/issues/3682); decision 4 was amended by [ADR 0181](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md); decisions 3, 6 and 7 were amended by [ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md); decisions 1, 2, 5 and 12 were amended by [ADR 0191](0191-the-checklist-merges-priming-and-screening.md)** · Date: 2026-12-10 · Author: Justin + OpenCode

Accepted by merging this ADR's pull request. The stored shape is settled here,
before any SQL is written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

It amends [ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
§1: **Already known** may also be answered on a Screening page, without a Gloss
or a sentence; it stays one answer per word and the same fact.

[ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md)
rejected Already known on a Primer card because it would claim knowledge
without a context. That rejection stands; decision 3 and the alternatives below
record why a Screening page is different.

It keeps ADR 0136's Mature as the only claim of knowledge, ADR 0092's
retirement of imported known-word lists, and
[ADR 0159](0159-study-quotes-only-text-the-learner-has-read.md)'s rule that
Study quotes only Read text.

## Context

A learner who already reads a language well starts Mouseion with almost
nothing in Study. In German the learner has about 230 words in study, so Der
ferne Spiegel, a Book they read comfortably, shows 27.7% Mature coverage
(28,137 of 101,595 analyzable tokens). Vocabulary coverage bands, Mature
coverage and the most-readable sort all inherit that error.

Already known is the only way to correct it. It is offered on the introduction
card, one word at a time, inside a New-word batch of 10, at most 30 words a
Study day, and each card needs prepared Study material, which costs one
provider call. At the observed rate of about 55 Already known answers a day,
the roughly 8,000 content words that occur ten or more times in the learner's
German Corpus would take about five months, and every introduction slot and
provider call in that time would go on a word the learner already knows.

ADR 0136 rejected a bulk "mark as known" because knowledge asserted without
checking would be a second, weaker fact. ADR 0092 deleted an imported
known-word list for the same reason. Both reasons still hold. The fix is not a
new kind of knowledge but a faster way to give the existing answer, word by
word, with later reviews still confirming each claim.

## Decision

1. **Screening.** An Acquiring language with External frequency evidence
   offers Screening, a Study surface apart from Today. It shows a **Screening
   page** of up to `ScreeningPageSize` (40) words not yet in study. Screening is
   not part of Today's finish line, takes no New-word batch, does not write the
   batch ledger, and does not count against the new-word allowance.

2. **What a word shows.** Its citation headword (a German noun with its
   article) and its part of speech, and nothing else: no Gloss, no sentence,
   no New-word reason. A page needs no Study material and makes no provider
   call.

3. **Eligible words.** An effective vocabulary identity is eligible when it
   is a word, not an Idiom, of an analyzable part of speech; passes the Study
   frequency floor ([ADR 0160](0160-study-frequency-floor.md)); has no Study
   progress, withdrawn included; is not Discarded or held; has never been
   answered Not yet; and has at least one occurrence in **Read text**.
   Confirmed Lemma corrections and Occurrence exclusions apply as they do for
   Study candidates. The Read-text rule means every claim can be confirmed by a
   sentence the learner has read; the pool grows as they read.

4. **Order.** Most common in the language first: summed External frequency
   evidence (the Zipf sum the floor uses), then Personal analyzed-Book
   occurrences, then [ADR 0156](0156-reading-driven-new-words.md)'s
   deterministic key. The reading tiers play no part. Screening clears known
   words; the tiers already choose which unknown words to learn next.

5. **Answers.** Each word on the page starts as **Already known**. The
   learner may turn it into **Not yet**, or Discard it, and may change their
   mind freely until they confirm the page. Confirming records the whole page
   in one transaction; nothing is recorded before that. Once confirmed, a page
   has no undo. A wrong Already known is corrected by its first review, a wrong
   Not yet by ordinary introduction, and a wrong Discard by Restore. A word
   that stopped being eligible after the page was shown is left untouched.

6. **Already known from Screening.** The word enters study as through the
   existing answer: state review, scheduled days `StudyAlreadyKnownDays` (21),
   stability 21, difficulty 5, one rep, last review at the answer. It is Mature
   at once and counts in coverage at once. As in the ADR 0136 cutover, its
   progress points at a superseded `unpreparable` placeholder Study material,
   here with omission reason `screening`, and its Learned meaning is the lemma
   until real material replaces it. The answer is recorded as an Already-known
   event with source `screening`. No review-log row is written.

7. **First reviews are spread.** A screened word is due at the start of the
   earliest Study day, from the next Study day on, that holds fewer than
   `ScreeningFirstReviewsPerDay` (40) screened first reviews, taking a page's
   words in Screening order. Only screened words still waiting for their first
   review count toward a day. Once due, they are ordinary reviews and count in
   the review forecast, so the backlog brake responds to them like any other
   load.

8. **The first review confirms the claim.** A screened word is awaiting its
   first material, as a backfilled word is: real Study material is prepared from
   Read text within the existing 48-hour lead before it is due, the progress
   moves onto it with no Corrected mark, and its Gloss replaces the placeholder
   Learned meaning. The review shows that sentence and Gloss like any review.
   Again is an ordinary lapse and ends the word's maturity. A word for which no
   Read-text sentence passes the sentence-quality gate follows the backfilled
   words' existing path.

9. **Not yet claims nothing.** A Not yet answer removes the word from
   Screening for good and does nothing else: no Study progress, no change to
   coverage, the reading tiers or the new-word order. The word is introduced in
   the ordinary way when a New-word batch reaches it.

10. **Discard** on a Screening page is the existing Discard by vocabulary
    identity ([ADR 0146](0146-learners-can-discard-study-items.md)), applied in
    the confirming transaction.

11. **Stored shape.** Forward-only, additive changes:
    - the omission reasons allowed on a placeholder Study material gain
      `screening`;
    - the sources allowed on an Already-known event gain `screening`;
    - a new table records Not yet answers: owner, language, the word's identity
      as Study progress keys it, and the answered time, unique per identity.

    No backfill. Nothing else is stored: a Screening page is computed when
    shown.

12. **Scope.** Words only. Not for Latin or Ancient Greek, or any language
    without External frequency evidence. No learner setting for the page size
    or the daily cap; both are domain constants.

## Consequences

- An experienced learner can bring Study up to date in hours. Coverage figures
  become meaningful as soon as pages are confirmed, which future features that
  forecast a reading's familiarity rely on.
- Every screened claim still gets a confirming review, but its first review is
  later than an introduction card's answer: up to the day the spread chooses.
  Until then the word is Mature on the learner's word alone. That is the same
  trust ADR 0136 already gives Already known for 21 days; Screening makes it
  wider, not different.
- Screening many words adds a long, flat run of first reviews, about 40 a
  Study day. Through the forecast this may hold back New-word batches while
  they run. That is intended: the learner is reviewing.
- Provider calls for screened words are paid only when each first review comes
  due, about 40 a day at most, as for the ADR 0136 backfill.
- Already-known events can be told apart by source: `introduction`,
  `backfill` or `screening`.
- A screened word with no passing Read-text sentence is withdrawn, as a
  backfilled one is, until one appears. Requiring a Read-text occurrence should
  keep that rare.

## Alternatives considered

- **Bulk "mark as known" by frequency band, or an imported word list.**
  Rejected for ADR 0136's and ADR 0092's reasons: knowledge with no confirming
  review would be a second fact.
- **A placement estimate that infers knowledge of unscreened words.** Not
  rejected, but not this decision: an estimate is a probability over many
  words, not Study progress. If it comes, it needs its own ADR and must not
  mark words Mature.
- **Show a Gloss or a sentence on each word.** Rejected. A Gloss needs prepared
  Study material, one provider call per word, so screening thousands of words
  would cost real money and wait for preparation. A sentence would slow the
  scan. The headword is enough for a recognition claim, and the first review
  supplies the context.
- **Screen the whole Corpus.** Rejected: a word with no Read-text occurrence
  cannot get first-review material (ADR 0159), so its claim could not be
  confirmed.
- **Order by the reading tiers.** Rejected: the tiers rank words worth learning
  next; Screening wants the words most likely already known.
- **Undo a confirmed page.** Rejected: Already-known events are append-only,
  and each kind of mistake already has a remedy (decision 5).
- **Offer Already known on Primer cards instead.** Still rejected (ADR 0178):
  a Primer word is one the learner has never met, so neither the claim nor its
  confirmation would rest on Read text.

## Related

- [ADR 0092: Retire known-vocabulary import and delete imported Known vocabulary](0092-retire-known-vocabulary-import.md)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0146: Learners can discard Study items](0146-learners-can-discard-study-items.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
- [ADR 0159: Study quotes only text the learner has read](0159-study-quotes-only-text-the-learner-has-read.md)
- [ADR 0160: Study frequency floor](0160-study-frequency-floor.md)
- [ADR 0178: Primer words prepare the learner for upcoming reading](0178-primer-words-prepare-the-learner-for-upcoming-reading.md)
- Spec: [#3682](https://github.com/justin-hayes/mouseion/issues/3682)
