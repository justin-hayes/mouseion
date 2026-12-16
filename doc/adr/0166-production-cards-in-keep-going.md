# ADR 0166: Production cards in Keep going

Status: **Accepted; implemented (#3505 and its tickets); §3 amended 2026-12-09 and 2026-12-16; §1 and §4 amended by [ADR 0192](0192-production-cards-activate-intermediate-vocabulary.md); §2 amended by [ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md)** · Date: 2026-12-08 · Author: Justin + OpenCode

Extends [ADR 0164](0164-keep-going-after-done.md). Leaves
[ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md)'s Mature
as the only claim of knowledge. The stored shape is settled here, before any
SQL is written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)). Evidence:
[Scheduling alternatives for an on-demand Study stream](../research/study-scheduling-alternatives.md),
Part 5.

## Context

Every Study card is a recognition card: the learner sees the word in a sentence
and recalls its meaning. Once a word is Mature, its reviews get easy, and an
easy success strengthens memory less than an effortful one. Recalling the word
itself from its meaning is a harder retrieval of the same knowledge.

The evidence is suggestive. Productive learning of word pairs gave larger gains
than receptive learning in most aspects tested, receptive ones included, except
receptive knowledge of meaning (Webb 2009, from the abstract). Unsuccessful
attempts followed by feedback do not harm later learning (Kornell, Hays & Bjork
2009). No study gives a recognition strength at which production starts to pay,
or a way to credit a production success to recognition. Anki keeps every card
type's memory separate.

[ADR 0029](0029-recognition-card-sentence-presentation.md) rejected cloze
cards, but for the Prepared deck, which ADR 0136 retired; it does not bind
Study. Keep going (ADR 0164) is where an optional, scored item can be added
without touching Today.

## Decision

1. **Production practice serves reading.** A Production card exists to make
   recognition of a word more durable, not to teach writing or speaking.
   Producing inflected forms is not part of this decision.

2. **Production cards appear only in Keep going.** Today stays recognition
   only: its due set, finish line, counts and batches are unchanged.

3. **A Production card is a sentence cloze over a sentence Study has shown.**
   The **Before the answer** and **After the answer** presentation below is
   superseded by the
   [2026-12-09 amendment](#amendment-2026-12-09-one-face-and-the-english-target-alignment);
   the rest of this decision stands. **Not offered** is superseded by the
   [2026-12-16 amendment](#amendment-2026-12-16-the-more-menu).
   - **Before the answer:** a sentence Study has shown for the word, its Study
     material or a used Review context, with every part of the word blanked (a
     separable verb or multiword token included). Above it is the sentence's
     translation, and below it the word's part of speech.
   - **Sentence choice:** the sentence used least recently for production
     comes first, avoiding the one shown in the word's latest recognition
     review. A sentence with no translation is never used.
   - **Answer:** the learner recalls the word, shows the answer and grades
     **Again** or **Got it**. Got it means they recalled the word; its exact
     form is not required, and nothing is typed.
   - **After the answer:** the sentence with the word marked, its Gloss,
     citation headword and forms line.
   - **Not offered:** Already known, Discard and the Study reports, which
     belong to the word's recognition card. Idioms get no Production card.

4. **Only Mature words get Production cards**, in every Study language. A word
   that stops being Mature, or is held, withdrawn or Discarded, gets none until
   it is eligible again, and keeps its Production progress.

5. **Production progress is a separate memory.** A word's **Production
   progress** is its own FSRS state, created by its first production attempt,
   with the same scheduler, parameters and two grades as Study progress. A
   production grade never changes Study progress, and a recognition grade
   never changes Production progress.

6. **Production never claims knowledge.** No production result makes a word
   Mature, ends its maturity, or changes coverage, the comprehension bar or
   the Study evidence page. Mature stays a recognition fact (ADR 0136).

7. **Keep going scores production like its other items** (ADR 0164
   decision 2):
   - A **production review** of a word with Production progress scores the
     FSRS gain on the log scale times the reading weight, per
     `KeepGoingProductionSeconds` (12, provisional), under the 0.97 recall
     floor.
   - A **first production attempt** at a Mature word scores its reading weight
     times `KeepGoingFirstProductionGain`, per its own seconds plus a charge
     for its future production reviews. Both values come from an offline
     simulation like the one that set the new-word charge, recorded in the
     specification.
   - **Cap:** at most `KeepGoingFirstProductionsPerDay` (10, provisional)
     first production attempts a Study day.
   - **Repeats:** a production Again repeats within Keep going, as other Keep
     going items do.
   - **Header and reason:** a Production card uses Keep going's header and End
     session, and its reason follows the Early-review reason rules.

8. **The stored shape is settled here.** The migration is additive, with no
   backfill, and forward-only in production (ADR 0038, ADR 0070):
   - **`study_production_progress`**, owned by the learner, one row per word:
     - `owner_id` and `id`, keyed `(owner_id, id)`;
     - `progress_id`, unique per owner, with a foreign key to
       `study_progress(owner_id, id)` that cascades on delete;
     - the FSRS state, mirroring Study progress: `state`, `due`, `stability`,
       `difficulty`, `scheduled_days`, `reps`, `lapses`, `remaining_steps`,
       `last_review`;
     - `created_at` and `updated_at`.

     It is **words only**, because Idioms get no Production card.
   - **`study_production_review_log`**, append-only like `study_review_log`:
     - `owner_id`, `id` and `production_id`, with a foreign key to the
       production row;
     - `grade`, checked to `again` or `got-it`;
     - `reviewed_at` and `study_day`;
     - `state_before` and `state_after` as JSON objects, so the history can be
       replayed;
     - the sentence used, recorded as the review log records it: `material_id`
       (the word's Study material, always set), `context_kind`
       (`introducing` or `review-context`) and `review_context_id`, under the
       same check that a `review-context` row names its Review context and an
       `introducing` row names none;
     - `created_at`.

     The least recently used sentence is worked out from this log.
   - No existing table or column changes. Nothing that reads Study progress or
     the review log reads these tables, so the forecast, Today, coverage and
     the evidence page stay recognition-only by construction.

9. **Whether production helps reading is judged on evidence.** The
   measures, both worked out from existing data:
   - the Again rate on Mature recognition reviews, for words with production
     practice against comparable Mature words without it;
   - Lookups per 100 Encounters for the same two groups.

   They join the signals of the Keep going review (#3503) once Production
   cards ship. Neither changes anything automatically.

## Consequences

- A learner in Keep going gets harder tests of words they already recognise,
  chosen by the same per-second score as Early reviews.
- Recognition scheduling, the finish line, coverage and the evidence page are
  unaffected, whatever happens to production.
- Every Mature word can gain a second memory, so the cap and the score's charge
  bound the extra workload.
- A familiar sentence makes the cloze easier than a fresh one would; rotation
  and the translation cue limit how much the learner can lean on remembering
  one sentence.
- Without the Wrong-word report, a bad cloze is reported on the word's next
  recognition card.
- The migration adds two tables and needs human review.

## Alternatives considered

- **Productive ability as the goal.** Rejected: Mouseion is a reading
  environment, and the goal keeps every choice measurable against reading.
- **Typed answers checked by Study.** Deferred: Study is phone-first, Greek
  needs its own keyboard, and the evidence's point is the retrieval attempt,
  which self-grading keeps.
- **Multiple choice.** Rejected: it is recognition again.
- **Production cards in Today.** Rejected for now: it changes the finish line
  and due counts; #3503 can reopen it.
- **Meaning to word without a sentence.** Rejected: it removes the reading
  context the goal rests on.
- **A cloze with the lemma given, producing the inflected form.** Deferred: it
  practises morphology rather than vocabulary, and no study compares it with
  an unhinted cloze. It could be a later card kind.
- **One shared memory.** Rejected: FSRS assumes one forgetting curve per
  prompt, and a hard production failure would lapse a word the learner
  recognises.
- **Separate memory with partial credit to recognition.** Rejected: no
  validated weighting exists.
- **Widen Study progress and the review log with a card kind.** Rejected: every
  query over words, the due counts, the forecast and the evidence page's Again
  rate would need a filter. Separate tables keep recognition untouched.
- **A fresh Read-text sentence for each cloze.** Rejected: it needs a provider
  call per card and puts an unfamiliar sentence on top of a harder task.
- **Production cards for words not yet Mature.** Rejected: production is meant
  to make secured recognition more durable, and early attempts would compete
  with learning repeats.

## Related

- [ADR 0029: Recognition-card sentence presentation](0029-recognition-card-sentence-presentation.md)
  (retired with the Prepared deck)
- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0157: Mature reviews rotate contexts](0157-mature-reviews-rotate-contexts.md)
- [ADR 0164: Keep going after Done](0164-keep-going-after-done.md) (extended)
- [Study](../features/study.md)
- [Scheduling alternatives for an on-demand Study stream](../research/study-scheduling-alternatives.md)

## Amendment (2026-12-09): one face, and the English target alignment

§3 is amended for [spec
#3582](https://github.com/justin-hayes/mouseion/issues/3582).

Before the answer the card reads top to bottom as the kind heading, any reason
line, the sentence with every part of the word blanked, the sentence's English
translation and the word's part of speech. The translation is the cue: its
**English target alignment** takes the same In-study tint as the blanked target,
so it points at the meaning to produce without giving the German away; an
absent or invalid alignment stays plain and italic.

The answer is rendered into the same face. On Show answer each blank fills in
place with the word exactly as the sentence uses it, marked like the recognition
card's target, and the sentence is not repeated. The part-of-speech hint becomes
the headword row ("headword / POS · forms"), and the Gloss follows beneath it.
There is no back panel, divider or second sentence. The reveal script hides the
blanks the answer fills and moves focus to the revealed answer; without the
script the server renders the same revealed card, and Show answer's address
names the answer region so the browser's focus navigation starts there. The
grades stay outside the face, as before.

## Amendment (2026-12-16): the More menu

§3 is amended for [spec
#4119](https://github.com/justin-hayes/mouseion/issues/4119).

§3's **Not offered** is replaced by the **More menu**, the one disclosure every
word card uses for its secondary actions. Once its answer is shown, a
Production card offers, in this order:

1. the production choice ([ADR 0192](0192-production-cards-activate-intermediate-vocabulary.md));
2. **Discard** *word* (part of speech) everywhere;
3. **Report**, as **Wrong word** or **Unsuitable context**.

Before the answer is shown the menu is not offered. Already known is still not
offered, and Idioms still get no Production card.

- **Discard** is the existing Discard by vocabulary identity
  ([ADR 0146](0146-learners-can-discard-study-items.md)), with the same undo.
  The word's daily-plan entries leave with reason `discarded`.
- **Report** applies to the sentence the card showed: the word's Study material
  or a used Review context. A **Wrong-word** report holds the word. An
  **Unsuitable-context** report on a Review context retires that context, as
  on a Mature review; on the Study material it re-introduces the word, as on
  an introduction. A retired sentence is not used for production again.
- **The Production entry** leaves the daily plan with its existing reason
  (`held` or `reintroduced`), and the word keeps its Production progress
  (§5), as §4 already decides for a held or Discarded word.

What Discard and each report kind do is unchanged
([ADR 0135](0135-study-reports.md)), and nothing stored changes. The
Consequences line "Without the Wrong-word report, a bad cloze is reported on
the word's next recognition card" no longer holds: a bad cloze is reported on
the Production card itself.
