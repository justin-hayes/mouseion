# ADR 0178: Primer words prepare the learner for upcoming reading

Status: **Superseded by [ADR 0196](0196-coming-up-is-retired.md); was implemented by [#3646](https://github.com/justin-hayes/mouseion/issues/3646) and its tickets; §2–§8 were amended by [ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md); §3's resolved-Lookup exclusion was superseded by [ADR 0194](0194-lookups-are-evidence-only.md) §3; §5 was amended [2026-12-16](#amendment-2026-12-16-report-on-a-primer-card-and-discard-only-on-its-back)** · Date: 2026-12-09 · Author: Justin + OpenCode

Accepted by merging this ADR's pull request. Decided in a grilling session on
pre-learning the words of the next stretch of reading. The stored shape is
settled here, before any SQL is written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

It amends:

- [ADR 0134](0134-study-in-mouseion-vocabulary-review.md) §3 (where Study's
  words come from) and §6 (Study material is shown only to introduce and
  review a word);
- [ADR 0156](0156-reading-driven-new-words.md) decision 1: reading signals
  also choose Primer words;
- [ADR 0159](0159-study-quotes-only-text-the-learner-has-read.md) §4: Study
  material may be *prepared* from outside Read text for a Primer word, but is
  never *shown* from it, and §8: priming partly answers "few or no new words
  until they read".

It leaves [ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md)'s
Mature as the only claim of knowledge, and it answers
[ADR 0157](0157-mature-reviews-rotate-contexts.md)'s retirement of Fluency
(decision 2 below).

## Context

ADR 0156 puts the words coming up in the Current reading first among new words.
ADR 0159 then lets Study quote only a sentence the learner has read. A word the
learner has never met has no such sentence, so the words of the next chapter,
the ones they are about to look up, wait until the learner has read past them.
The learner meets them cold, and ADR 0159 §8 accepted that a learner who has
read little gets few or no new words.

Mouseion already knows those words: the Upcoming text names them, the
dictionary index gives their part of speech, gender, plural and principal
parts, and Study material preparation can give their meaning. What it cannot
do without spoiling the Book is show them in a sentence.

Pre-teaching the words of a text before it is read is an established practice.
A card with no sentence cannot carry FSRS reviews the way Study does (ADR 0134
§6), and it should not: FSRS history should hold only words learned in a
context.

ADR 0157 retired Fluency, an ungraded optional round, because most learners
stopped before it and nothing in it reached the schedule. It decided that
reading is the practice and Study should check it, not run a second practice
beside it.

## Decision

1. **Priming prepares the learner for reading; it claims nothing.** A
   **Primer word** is a word coming up in the Current reading that the learner
   has never met, offered on a context-free **Primer card** before they reach
   it. Its purpose is to make the next stretch of reading easier: fewer Lookups
   and better comprehension when the learner meets the word. Priming creates no
   Study progress, no FSRS state and no review-log row; a Primer word is not in
   study, is never Mature or Already known through priming, and counts toward
   nothing that reads Study progress (the forecast, the finish line, coverage).
   This extends ADR 0156 decision 1: reading signals may now also choose Primer
   words, and still never evidence that a word is known.

2. **Priming is not Fluency again.** Fluency was a second practice beside
   reading; priming prepares for reading, the learner's primary activity, and
   its effect is measured by reading's own signal (decision 8). It is offered
   as batches the learner takes or declines before new words, not as an
   optional round after everything else, and the evidence page decides whether
   it stays.

3. **Which words are Primer words.** A word is a Primer word when all of these
   hold:
   - **Source:** it occurs in the Current reading's Upcoming text, when the
     Current reading is in the study language. When it is in another language,
     the language's most recently read Started Book takes its place, the
     Book ADR 0156 calls read most recently. With neither, the language has no
     Primer words.
   - **Soon and often:** it occurs at least `UpcomingMinCount` (2) times within
     the **Primer horizon**, the next `PrimerHorizon` (5,000) word tokens of
     that Upcoming text, counted as Upcoming text counts them.
   - **Never met:** the learner has no Encounter and no resolved Lookup of it in
     any Book of the language.
   - **Eligible for Study:** it is a word, never an Idiom; it passes the Study
     frequency floor (ADR 0160); it is not in study, not Discarded and not held.
   - **Language:** the language is Acquiring and its card policy is the
     modern-language provider route (ADR 0133). Source-evidence languages are
     deferred.
   - **Preparable:** its Study material can be prepared from an upcoming
     sentence (decision 6).
   - **Not retired:** it has no Primer card answered Got it at its first
     showing (decision 5).

   Primer words rank by their count within the Primer horizon, then by the
   soonest first occurrence, then by ADR 0156's tier-5 order. `PrimerHorizon`
   is a named constant in the domain package, not configuration.

4. **Primer batches come after the reviews and before new words.** Once Today's
   due reviews are answered, Today offers **Primer batches** of `PrimerBatchSize`
   (10) Primer words, at most `PrimerBatchesPerDay` (2) a Study day, which the
   learner takes or declines with one tap. Then it offers New-word batches as
   today. Primer batches:
   - are never part of Today's finish line and never part of Keep going, and
     the day is Done once its Primer and New-word batches are taken or
     declined;
   - are offered only in an Acquiring language;
   - are not limited by the backlog brake, because they add no reviews, and do
     not count against the New-word batches' cap;
   - contain only words whose Study material is ready, so fewer, or none, may be
     offered while it is prepared;
   - include a word at most once a Study day. A word of a taken batch left
     unanswered may be offered again on a later Study day.

5. **The Primer card is the word and its notes, never a sentence.**
   - **Front:** the citation headword, with its article for a noun where the
     language has one and the dictionary index gives its gender (*der Hund*),
     and the New-word reason ("Coming up N× in *Title*").
   - **Back:** the Gloss of the word's Study material, the part-of-speech line
     and the dictionary forms line (gender, plural, principal parts), with the
     components the Study card uses. There is no sentence, translation,
     alignment, "Met N×" line or source Book.
   - **Answers:** Again or Got it. Again brings the card back later in its
     batch until it is answered Got it. Answers feed no schedule.
   - **Discard** is offered, as on an introduction or review, with the same
     undo. Already known is not: it would claim knowledge without a context,
     and the learner can still answer it when the word is introduced. Study
     reports are not offered, because there is no context to report on.
     Superseded by the
     [2026-12-16 amendment](#amendment-2026-12-16-report-on-a-primer-card-and-discard-only-on-its-back):
     Discard and Report are offered in the More menu on the back.
   - **Across Study days:** Got it at a word's first showing in a batch retires
     it from priming, so a word the learner already knows does not return. A
     word first answered Again is offered again on a later Study day. Priming a
     word ends when the learner first meets it in Read text, it enters study, it
     is Discarded, or it stops qualifying under decision 3.

6. **A Primer card shows the word's ordinary Study material.** There is no
   separate Primer gloss. A Primer word's Study material is prepared as for a
   new word, from the soonest upcoming occurrence that passes the
   sentence-quality gate and the Idiom-avoiding search, moving on past a
   `lemma_mismatch` as ADR 0169 does, along the upcoming occurrences in reading
   order. Its sentence is unread when it is prepared.
   - **Never shown from unread text.** This amends ADR 0159 §4: Study material
     may be prepared from outside Read text only for a Primer word, and no
     surface shows its sentence, translation or alignment, or introduces the
     word, while that sentence is outside Read text. The Primer card shows only
     its Gloss.
   - **Usually ready when the word is met.** A learner reading in order first
     meets the word at that sentence, which is then Read text and the met
     sentence ADR 0156 decision 7 prefers, so the material serves the word's
     introduction without a second provider call. A word met first at another
     sentence has its material prepared again before it is offered, under ADR
     0159 §5.
   - **One meaning.** The Primer card and the introduction show the same Gloss
     unless the material is prepared again, so the primed sense and the Learned
     meaning normally agree. The Learned meaning is still set at introduction
     (ADR 0134 §6).
   - **Its own lane.** Primer material is prepared in a lane separate from
     new-word preparation, about one Study day's Primer offer (20 words) ahead,
     so neither holds the other's preparation window. It is queued by the same
     triggers as new-word planning, and only in an Acquiring language.
   - **Failures mark nothing.** A word with no upcoming sentence that passes the
     gate is not a Primer word, and is not marked unpreparable for that reason;
     it reaches Study through the normal path once it is met. Material for a
     word that stops being a Primer word is kept, as ADR 0156 decision 6 keeps
     ready material for a word that drops back.
   - **New-word ordering is unchanged.** A primed word that is then met is
     already in ADR 0156's tier 1 or 2 and needs no boost.

7. **The stored shape is settled here.** The migration is additive, with no
   backfill, and forward-only in production (ADR 0038, ADR 0070):
   - **`study_primer_batch`**, owned by the learner, one row per offered Primer
     batch:
     - `owner_id` and `id`, keyed `(owner_id, id)`, with a foreign key to
       `users` that cascades on delete;
     - `language` and `study_day`;
     - `outcome`, checked to `offered`, `taken` or `declined`, and
       `offered_at` and `answered_at`, with `answered_at` set exactly when the
       outcome is `taken` or `declined`.

     The day's cap counts its taken and declined rows, as the New-word ledger
     counts its batches.
   - **`study_primer_card`**, one row per word in a taken Primer batch:
     - `owner_id`, `id` and `batch_id`, with a foreign key to
       `study_primer_batch` that cascades on delete;
     - the word's identity as Study progress keys it: `language`,
       `canonical_lemma`, `upos` and `lexical_discriminator`, words only, unique
       per batch;
     - `material_id`, with a foreign key to the `study_material` the card
       showed, and `position` in the batch;
     - `first_answer`, checked to `again` or `got-it` and null until answered,
       with `first_answered_at`, and `got_it_at`, set when the card is answered
       Got it.

     A word is retired from priming when any of its rows has `first_answer`
     `got-it`; it was **primed** at a moment when one of its rows has
     `first_answered_at` before it. Later Again answers within a batch are
     not stored: they only reorder the batch.
   - No existing table or column changes. Nothing that reads Study progress or
     the review log reads these tables.

8. **Whether priming helps reading is judged on evidence.** On the Study
   evidence page, the **Lookups per 100 Encounters** row for words not in study
   splits into words **primed** before the moment the learner met them and
   words **not primed**. Primer words are chosen because they are frequent in
   the coming text, so the two rows are not matched groups: the comparison is
   indicative, and it decides nothing automatically. If primed words are looked
   up about as often as unprimed ones, priming is reconsidered.

9. **Out of scope.** Idioms are never Primer words: their counts are per Book,
   not per position, and an Idiom needs its context. Source-evidence languages
   (Latin, Ancient Greek) are deferred until a Primer card's back can be
   defined from their cited senses.

## Consequences

- The learner can meet the next chapter's most frequent new words before
  reading it, without any sentence from it being shown.
- One provider call usually serves both the Primer card and the word's later
  introduction, and the primed Gloss is the meaning the learner goes on to
  learn.
- Study material now exists from unread text, so every surface that shows
  Study material must keep to "never shown from outside Read text"; the spec
  checks the Corpus page, a Book's detail page and the Study evidence page.
- A learner who reads out of order pays a second provider call for some primed
  words, as they would for any word met at another sentence first.
- A learner who does not read sees the same unretired Primer words on later
  days. That is repetition of words still ahead of them, and Got it retires a
  word they already know.
- Today gains a phase, and Done waits for its Primer batches to be taken or
  declined.
- The migration adds two tables and needs human review.

## Alternatives considered

- **Primer cards in FSRS.** Rejected: an FSRS memory without context would
  compete with the word's introduction, and the learner would accumulate
  reviews of words they have not read.
- **A dictionary gloss on the back.** Rejected: the learner may learn a sense
  the Book does not use, which defeats the purpose.
- **A separate Primer gloss from an upcoming sentence.** Rejected in favour of
  decision 6: it costs a provider call per word, needs its own prompt path and
  table, and can disagree with the Learned meaning.
- **A list of coming words on the Book page.** Rejected: it asks nothing of the
  learner, and recall is what makes the word stick. Explore and Boosts were
  earlier attempts at preparing for a Book that did not hold.
- **Primer cards in Keep going.** Rejected: Keep going comes after Done, where
  Fluency was, and most learners stop before it.
- **Priming under Maintaining.** Rejected for now: Maintaining means the learner
  has chosen not to take on new vocabulary work.
- **Words from every Started Book.** Rejected: priming is for the Book about to
  be opened, and other Books would dilute it.
- **Already known on the Primer card.** Rejected: it would claim knowledge
  without context; Got it at first showing retires the word instead.
- **Offering a word every day until met.** Rejected: a word the learner knows
  would return daily.
- **A log of every answer.** Rejected: only the first answer in a batch decides
  anything, and later answers only reorder the batch.

## Related

- [ADR 0133: Per-language card policy](0133-per-language-card-policy.md)
- [ADR 0134: Study is in-Mouseion vocabulary review](0134-study-in-mouseion-vocabulary-review.md) (amended)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0146: Learners can discard Study items](0146-learners-can-discard-study-items.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md) (amended)
- [ADR 0157: Mature reviews rotate contexts; Fluency retires](0157-mature-reviews-rotate-contexts.md)
- [ADR 0159: Study quotes only text the learner has read](0159-study-quotes-only-text-the-learner-has-read.md) (amended)
- [ADR 0160: Study frequency floor](0160-study-frequency-floor.md)
- [ADR 0169: Study preparation moves past a lemma mismatch](0169-study-preparation-moves-past-a-lemma-mismatch.md)
- [Study](../features/study.md)

## Amendment (2026-12-16): Report on a Primer card, and Discard only on its back

§5 is amended for [spec
#4119](https://github.com/justin-hayes/mouseion/issues/4119).

A Primer card's secondary actions move into the **More menu**, the one
disclosure every word card uses, shown only once the card's answer is shown:
on a Primer card, its revealed back. It offers **Discard** *word* (part of
speech) everywhere, then **Report**. Discard is offered once, in the menu, and
no longer on the front. Already known stays off the card.

§5's "Study reports are not offered, because there is no context to report on"
is withdrawn. The card's Gloss is the Gloss of the Study material the word will
be introduced with, so a wrong Gloss is worth reporting before that happens.
A report applies to the Primer material's occurrence:

- **Wrong word** opens a Wrong-word Study report on that occurrence. The word
  is held, which already ends its priming, and it is repaired as for any
  report ([ADR 0135](0135-study-reports.md) §2).
- **Unsuitable context** retires the Primer material's sentence for the word,
  as on an introducing sentence ([ADR 0135](0135-study-reports.md) §3), so
  the word is prepared again before it is shown or introduced.

Either way the card leaves the Primer session. The card still shows no
sentence (§5, §6). What Discard and each report kind do is unchanged, and
nothing stored changes.
