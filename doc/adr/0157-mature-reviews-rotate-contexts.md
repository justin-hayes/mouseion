# ADR 0157: Mature reviews rotate contexts; Fluency retires

Status: **Accepted; D1 and D2 implemented 2026-12-07
([#3305](https://github.com/justin-hayes/mouseion/issues/3305)): the §8 seed
pass ran ([#3438](https://github.com/justin-hayes/mouseion/issues/3438)) and
migration 139 dropped the three Fluency tables and the Review-context seed
reference, so Today no longer has an ungraded Fluency round; §5 amended by ADR
0159; §8 and §15 amended 2026-12-06; decision 4 amended by ADR
0165; §10 amended 2026-12-09 and 2026-12-24; §11 amended 2026-12-14; §10's
Lookup-as-form-source line corrected by
[ADR 0194](0194-lookups-are-evidence-only.md) §5; §16 stands** · Date: 2026-12-04 ·
Author: Justin + OpenCode

Decided in [#3149](https://github.com/justin-hayes/mouseion/issues/3149),
specified in [#3281](https://github.com/justin-hayes/mouseion/issues/3281), with
D1 implemented in tickets #3283–#3294 and D2 in #3295.
Amends [ADR 0134](0134-study-in-mouseion-vocabulary-review.md) §6–7 and
closes [Study open question
5](../features/study.md#open-questions) by choice. The stored shape is settled
here, before any SQL is written (ADR 0038, ADR 0070).

## Context

ADR 0134 §6 gives every word one introducing sentence, and that sentence
carries all of its reviews. Section 7 puts variety in Fluency instead: ungraded,
optional, and after Today's reviews and new words. Most learners stop before
Fluency, and nothing they do there reaches the schedule.

After a few months a Mature word is often recognised because the learner
remembers the sentence, not the word. They answer Got it on a card they have
seen a dozen times, then reach for the dictionary when the same word turns up
in another form in their Book. Study open question 5 asked whether Today's
Mature reviews should rotate sentences, but it waited on a Fluency evidence
rule that needs data Fluency rarely gathers.

Mouseion already knows the facts that make rotation possible: which forms of a
word the learner has met while reading (Encounters), which forms are coming up
in a Started Book's unread text, and which sentences pass the quality gate. It
can use them to give a Mature word a fresh sentence without a new provider
cost for reading evidence it already holds.

Reading is the learner's practice at using the language in unfamiliar
contexts. Study should check that practice, not run a second, optional practice
beside it.

## Decision

1. **Reading is the fluency practice; Today checks it.** Reading is where the
   learner meets words in fresh sentences at their own pace. Today's Mature
   reviews prove that the transfer happened, by showing the word in a different
   sentence. This closes open question 5 by choice rather than by the earlier
   evidence rule: the rule waited for Fluency to gather data that most learners
   never produced, and reading already produces the evidence rotation needs.
   Fluency keeps working unchanged until D2 retires it; it is no longer the
   place variety lives.

2. **Mature reviews rotate; learning reviews do not.** A review rotates when
   the word is Mature at the moment of the review: its scheduling state before
   the review has an interval of at least 21 days (`IsStudyMature`). Learning
   and relearning reviews, including a same-day repeat after Again, keep the
   introducing sentence. A lapse needs no special rule: the word is relearning
   below 21 days, and the next review after it re-matures rotates again. Only
   words rotate; an Idiom keeps its one sentence. Rotation applies in every
   language Study serves, including the source-evidence languages, whose
   contexts use the Evidence-assisted pass and carry their cited senses.
   Review contexts are prepared in every Study status, because reviews still
   fall due under Maintaining and Paused.

3. **A Mature review uses the oldest ready, unused, still-valid Review
   context.** A Review context is a study context other than the word's Study
   material that agrees with its Learned meaning. It is **used** once a graded
   review has shown it, and it is never shown in a review again. With none
   ready, the review uses the introducing sentence: a review never waits for
   preparation, is never blocked, and is never delayed. The card, Gloss,
   translation and scheduling are otherwise unchanged.

4. **Preparation chooses contexts in four steps.** Candidates are the word's
   other occurrences in the Corpus. They must have the word's effective
   vocabulary identity, pass the same sentence-quality gate as Study material,
   lie outside named entities and speaker labels, and lie outside any Idiom the
   material avoids today. They must not be the Study material's sentence, a
   sentence already used or assessed for the word, or a sentence retired by an
   Unsuitable-context report. Preparation ranks them, in order:

   1. a form met in an Encounter that Study has not shown, with the sentence of
      the latest such Encounter first;
   2. a form in the Upcoming text of any Started Book of the language that
      Study has not shown, never taken from that unread part;
   3. any form other than the form in the introducing sentence;
   4. a different sentence in the introducing form.

   A form is the occurrence's written surface, case-folded, with its
   morphological features and separable split, as Fluency records it. **Forms
   Study has shown** is Spec A's definition (#3273) extended with the forms of
   used Review contexts, so the evidence page and this ranking agree. The
   Encounter read and Forms Study has shown carry only the written surface, so
   steps 1 and the shown check match on the case-folded surface; the Upcoming
   set carries full forms, so step 2 matches surface, features and split. Ties
   within a step follow Fluency's ranking: the higher sentence quality, then a
   deterministic order.

5. **No sentence comes from the unread part of a Started Book.** The no-spoiler
   rule of ADR 0156 §8 applies to a Review context at every step. A form may
   come from Upcoming text, but its sentence must come from elsewhere. A word
   whose only passing sentences are ahead simply has no ready context and uses
   its introducing sentence until one appears; it is not marked exhausted for
   that reason.

6. **Each candidate is checked against the Learned meaning.** A candidate gets
   its own Gloss and translation, through the same agreement check Fluency uses
   (the Evidence-assisted pass for source-evidence languages, with cited
   senses). A disagreeing candidate is kept, with its reason, Gloss and
   translation, as evidence of the word's other meanings; it is never shown.
   Candidates are assessed in rank order until one agrees.

7. **Review contexts are prepared one ahead.** A word in study, Mature, not
   held and not Discarded, whose next review is due by the end of the next
   Study day, and that has no ready unused Review context, gets one prepared.
   Planning runs when Today is opened, at the Study day rollover, after a
   graded Mature review uses a context, and when a Book's analysis is
   published. It is coalesced like existing Study planning, runs in every Study
   status, and is limited per run like Fluency's preparation. A review never
   waits for it.

8. **Existing agreeing Fluency contexts seed Review contexts.** Before asking a
   provider, preparation takes an agreeing Fluency context that is still valid
   (its sentence unchanged, not retired, and agreeing with the current Learned
   meaning) and not yet seeded, and copies it as a Review context without a
   provider call. It ranks by the same four steps. The copy's `created_at` is
   when it was seeded, not the Fluency context's time, so the meaning-change
   check in decision 10 judges it against the meaning current at seeding.
   Seeding happens at runtime only; there is no data migration.

9. **A word whose Corpus is exhausted is not scanned again.** A scan that finds
   no unassessed candidate records that the word's Corpus is exhausted. The
   word is not scanned again until the language's Corpus changes (the same
   triggers Fluency's scan uses) or the word lapses and re-matures. A word
   with no passing sentence left therefore does not loop preparation.

10. **Only the events that change what a Review context means invalidate it.**
    A used Review context stays as history, because the review log references
    the sentence the learner saw. An unused agreeing Review context is no
    longer used, and is removed so its occurrence can be assessed again, when:

    - its sentence is no longer the sentence holding its token in the Book's
      current analysis; or
    - the word's Learned meaning changed after the context was created.

    The second check compares the context's `created_at` with the later of the
    word's `study_progress.meaning_refreshed_at` (set when a Study material
    refresh changed the Gloss) and `study_progress.corrected_at` (set when a
    correction re-introduced the word). A missing time is the Unix epoch, so
    only a context created after both events survives. This is the comparison
    Fluency's `meaningStale` makes, extended with `corrected_at`: a corrected
    re-introduction changes `learned_meaning` and `corrected_at` without
    setting `meaning_refreshed_at`, and must invalidate a context judged
    against the earlier meaning. No new column records the meaning a context
    was judged against; the two existing event times are the record. A
    disagreeing context is evidence, never a candidate, and is kept.
    Preparation reads Lookups only as a form source; nothing changes a due
    time.

11. **The card places the sentence after the answer.** A Mature review with a
    Review context shows its sentence with the target marked. After the answer
    it shows that context's Gloss, translation and citation headword. Beside
    "Met N× in your reading · last <age>" it says "From *Title*", the source
    Book's title carrying its language. A review with the introducing sentence
    is unchanged. Nothing marks a form as new; the card tests recognition
    without a hint.

    **Amendment (#3200):** every card whose sentence comes from a Book shows
    the same "From *Title*" line, whether it is a New word, a review with the
    introducing sentence, a Review context or a Fluency card. A card whose
    Book cannot be named shows no line.

    **Amendment (2026-12-14, [#4073](https://github.com/justin-hayes/mouseion/issues/4073)):**
    a Mature review with a Review context shows the word's Learned meaning as
    its Gloss, the same Gloss its reviews with the introducing sentence show,
    not the context's own Gloss. The sentence translation, the highlighted
    words, the citation headword and the "From *Title*" line are unchanged and
    still come from the Review context. The context's Gloss is still prepared
    and stored: the agreement check (§6) returns it, and §13 requires it on an
    agreeing row. It is kept as agreement evidence and is no longer shown on
    the card.

    A Review context is shown only after the agreement check rules that its
    sentence uses the Learned meaning, so the Learned meaning is the right
    answer. The context's Gloss is a second, differently worded cue for the
    same sense. It comes from the learned-meaning agreement prompt, which has
    no citation-form rule, so it often reads as shaped by its sentence rather
    than as a dictionary entry, and it varies from one rotation to the next.
    Showing the Learned meaning makes the Gloss consistent by construction. It
    applies at once to every prepared context, Fluency-seeded ones included,
    and needs no backfill, new column or provider call. §10 already removes
    unused contexts when the Learned meaning changes, so the meaning shown is
    always the one the context was checked against.

    Adding citation-form rules to the agreement prompt was considered and not
    chosen: it narrows the drift but does not remove it, and it reaches only
    newly prepared contexts.

12. **Study reports keep their meaning on a rotating card.** Unsuitable context
    retires that sentence for the word across Study material, Fluency context
    and Review context. For an introducing card the word is re-introduced from
    another context; for a Review context the word's Study material is
    unaffected, nothing is re-introduced, and the next Mature review uses the
    next Review context. Wrong word holds the word and opens remediation on the
    Review context's occurrence, exactly as today. Discard works as on any
    review. Grading, FSRS, the finish line and the backlog brake are unchanged.

13. **The stored shape is settled here.** The migration is additive, with no
    backfill and forward-only in production (ADR 0038, ADR 0070). Its shape
    matches the spec:

    - **`study_review_context`**, owned by the learner and belonging to the
      word's Study progress. It is **words only**: it has no `item_kind` column,
      and preparation never selects an Idiom, so no Idiom's progress row is
      referenced. It carries the source occurrence as plain data, as Fluency
      contexts do, so a replaced analysis never deletes a shown sentence:
      `owner_id`, `progress_id`, `book_id`, `analysis_run_id`,
      `corpus_id`, `sentence_ordinal`, `token_ordinal`, `sentence`,
      `target_word`. It carries the assessment: `agreement`
      (`agrees`/`disagrees`) and `reason` with Fluency's word vocabulary
      (`same-meaning`, `different-meaning`, `idiomatic`, `not-this-lemma`,
      `undefendable`; only `same-meaning` agrees, and an Idiom's
      `literal-use`/`ambiguous` reasons are not used because Idioms do not
      rotate), `gloss`, `sentence_translation`,
      `sentence_translation_targets`, and for source-evidence languages
      `cited_sense_ids`, `cited_entry_ids` and `dictionary_pin`. It carries the
      chosen form (`form_surface`, `form_features`, `form_split`), the step that
      chose it (`ranking_step`, 1–4), whether it was seeded
      (`seeded_from_fluency_context_id`, null when it was assessed), and
      `created_at`. An agreeing row always carries a Gloss and translation. Its
      key is `(owner_id, id)`, with a foreign key to `study_progress(owner_id,
      id)`; a unique index on `(owner_id, progress_id, analysis_run_id,
      sentence_ordinal, token_ordinal)` makes an occurrence assessed once per
      word; `seeded_from_fluency_context_id` references
      `study_fluency_context(owner_id, id)` and is unique, so one Fluency
      context seeds at most one Review context. An index on `(owner_id,
      progress_id, created_at)` orders the word's contexts.
    - **`study_review_context_scan`**, as the Fluency scan table: one row per
      exhausted word, keyed `(owner_id, progress_id)`, with `exhausted_at` and
      foreign keys to `users` and `study_progress` that both cascade on delete.
      A later scan replaces the time; the row stops applying when the Corpus
      changes or the word lapses after it.
    - **`study_review_log`** gains two nullable columns. `context_kind` is
      `introducing` or `review-context`; `review_context_id` references
      `study_review_context(owner_id, id)` and is set exactly when the kind is
      `review-context`. Both are NULL for reviews logged before D1, so the
      evidence page counts only reviews since rotation began without a stored
      start date. The log stays append-only. Its existing `material_id` keeps
      its meaning and stays required: a Review-context review still belongs to
      the word's current Study material.

14. **The Study evidence page shows whether rotation works.** Its first table's
    "forms Study has shown" now includes the forms of used Review contexts. A
    second table shows the Again rate on Mature reviews, with one row for
    reviews with a Review context and one for reviews with the introducing
    sentence, each with reviews, Again and Again rate. Only reviews with
    `context_kind` set and Mature before the review are counted. Readiness, the
    share of those Mature reviews that used a Review context, is shown with the
    count. The page shows the measure but does not state the D2 gate.

15. **D2 retires Fluency behind a gate agreed before the evidence.** Fluency,
    its contexts, responses, weights and scans stay unchanged until D1 has run
    for at least 4 weeks and, across at least 100 Mature reviews, a Review
    context was ready at least 80% of the time. The Again rate with a Review
    context is shown beside the introducing sentence's but does not gate
    retirement; it is evidence the learner and the next decision read. D2
    evaluates the gate and retires Fluency, its tables and its glossary terms
    in a later change.

16. **Open question 7 gets new evidence sources and no new card.** The question
    of progress per meaning now draws on Review contexts that disagree with
    the Learned meaning and on Lookups of Mature words. Disagreeing Review
    contexts are kept with their reason, Gloss and translation; nothing shows
    them, and there is no "this word also means…" card. Progress per meaning is
    considered only after an ADR settles a stable meaning identity, because a
    Learned meaning is a Gloss, not an identity. Until then Study progress
    belongs to the vocabulary identity alone.

## Consequences

- A Mature word is reviewed in a sentence the learner has not seen it in
  before, so Got it means they recognised the word rather than the card. A
  word that still fails shows up as Again on a Review context instead of
  hiding behind a memorised sentence.
- Learning stays stable: a word below 21 days, including after a lapse, keeps
  its introducing sentence. Rotation resumes when the word re-matures.
- A word with one form still rotates: the fourth step uses another sentence in
  that form.
- Preparation is paid shortly before it is needed, one context ahead, and
  existing agreeing Fluency contexts seed the first contexts for free. A word
  with no usable sentence costs one scan and then waits.
- Nothing spoils a Book: no Review context comes from the unread part of a
  Started Book, including a form drawn from Upcoming text.
- The evidence page can show whether rotation reduces Again on Mature words and
  whether contexts are ready, which is the gate D2 waits on.
- The transition adds stored state but changes no existing row: pre-D1 reviews
  keep NULL context columns, and Fluency keeps its own tables until D2.
- A later meaning change drops only unused contexts; what the learner was shown
  stays in the append-only review log.

## Alternatives considered

- **Keep one sentence for every review and wait for Fluency's evidence rule.**
  Rejected: the rule needed data Fluency rarely gathered, and most learners
  never reached it. Reading already provides the evidence rotation needs, and
  waiting leaves the memorised-sentence problem in place.
- **Rotate every review, learning ones included.** Rejected: early reviews need
  a stable context while the word settles, and a lapse should return to the
  familiar sentence. Rotation starts at Maturity.
- **Rotate Idioms too.** Rejected: an Idiom is learned as its one fixed
  wording; another sentence would test a different expression, not the same
  Idiom.
- **Require a different form.** Rejected: many adverbs, prepositions and nouns
  in Italian and French have one form, so they would never rotate and would
  hold the D2 readiness measure down for reasons unrelated to preparation. The
  fourth step gives them a different sentence in the same form.
- **Prepare a Review context when the card is shown.** Rejected: a page
  request would call a provider, and the learner would wait. One-ahead
  preparation keeps the card instant.
- **Use a Review context from the unread part.** Rejected: it spoils the page
  ahead. A form may be drawn from Upcoming text, but its sentence comes from
  elsewhere.
- **Show only the Review context's Gloss without checking it.** Rejected:
  rotation must never test a meaning the learner did not learn. The Gloss check
  is the same one Fluency uses, and a disagreement is evidence, not a card.
- **Store the Learned meaning alongside each Review context.** Rejected: the
  two event times already record when the meaning changed; a stored copy would
  duplicate `study_progress.learned_meaning` and could agree with neither
  event. The comparison is the same shape Fluency already uses.
- **Add a "this word also means…" card now.** Rejected in this change: it
  needs a stable meaning identity first. Disagreeing Review contexts and
  Mature Lookups are collected as evidence for that later decision.
- **Retire Fluency with D1.** Rejected: the gate was agreed before the
  evidence, and Fluency's own evidence and practice must keep working until the
  gate is met.

## Related

- [ADR 0134: Study is in-Mouseion vocabulary review, separate from
  Known](0134-study-in-mouseion-vocabulary-review.md) (§6–7 amended)
- [ADR 0135: Study reports hold a word or replace its context](0135-study-reports.md)
- [ADR 0137: Idioms are Study items](0137-idioms-are-study-items.md)
- [ADR 0138: Study for source-evidence languages](0138-study-for-source-evidence-languages.md)
- [ADR 0154: Study material follows its occurrence across Analysis
  updates](0154-study-material-follows-its-occurrence-across-analysis-updates.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
  (Upcoming text, the no-spoiler rule and forms Study has shown)
- [Study](../features/study.md)

## Amendment (2026-12-05)

[ADR 0159](0159-study-quotes-only-text-the-learner-has-read.md) amends §5: the
no-spoiler boundary is no longer the unread part of a Started Book but Read
text, the sentences a Book's counting Read spans cover entirely, in every
bucket. A Review context never comes from outside its Book's Read text at any
step, so a form may still come from Upcoming text but its sentence must come
from elsewhere. A word whose only passing sentences are outside Read text simply
has no ready context and uses its introducing sentence until one appears; it is
not marked exhausted for that reason.

## Amendment (2026-12-06): D2 proceeds without the gate

§15 is amended: D2 retires Fluency without waiting for the readiness gate. The
gate was agreed before the evidence, and this amendment withdraws it
deliberately rather than letting it lapse ([#3297](https://github.com/justin-hayes/mouseion/issues/3297)
records the figures on that date).

The gate guarded one risk: that Review contexts are rarely ready, so Mature
reviews fall back to the introducing sentence and lose variety. Keeping Fluency
does not remedy that risk for a learner who does not use Fluency, and the
learner who agreed the gate does not. A low readiness share is fixed in Review
context preparation either way. The evidence would also arrive late and say
little: D1 shipped on 2026-12-05, so the first qualifying window closes in
January, and most early Mature reviews are words answered Already known, all
due within a few days of each other. Waiting keeps Fluency's provider calls and
the Fluency rules in Discard, Study reports and Study material refresh.

The Study evidence page keeps its readiness line and Again-rate table, now as
measures of Review context preparation, with no decision attached.

§8 is amended so that dropping the Fluency tables loses no context that could
still be seeded. Before D2 removes seeding, every agreeing Fluency context that
§8 would accept, with its sentence in Read text (ADR 0159), is copied as a
Review context in one pass, not one ahead (§7)
([#3438](https://github.com/justin-hayes/mouseion/issues/3438), released ahead
of D2). Seeding stays a runtime pass,
not a data migration. Each copy keeps the ranking step §4 gives it, and a
word's copies are used in rank order. Copies a later meaning change
invalidates are removed under §10 as any unused context would be. A Fluency
context whose sentence is outside Read text when the pass last runs is lost
with the tables, as an accepted loss.

## Amendment (2026-12-09): a token that no longer identifies the word

§10 is amended with a third event that invalidates an unused agreeing Review
context ([#3571](https://github.com/justin-hayes/mouseion/issues/3571)): its
token in the Book's current analysis no longer identifies the word. That happens
when the token is excluded, or when its effective lemma or part of speech no
longer matches the word's Study item, through a Lemma correction, an Occurrence
exclusion or an Analysis update that re-lemmatizes it. The context is removed on
read, freeing its occurrence, as Study material is treated (ADR 0154).

The check is `domain.StudyOccurrenceIdentifies`, the rule Study material uses,
so an Idiom's context is removed only when its token is excluded. The token's
identity is read as Study material reads it: a decision on the current
analysis's token overrides the analyzer's lemma, and a decision on a shared span
applies to its first word only (ADR 0150), so a context on a later word of the
span is judged by that word. A used context stays as history, and a
disagreeing context stays as evidence, as before.

Before this, only a re-introduction cleared such a context, indirectly, by
advancing `corrected_at`. A Lemma correction that left the word's Study material
alone, or a withdrawal, advanced nothing, so the context stayed and could be
shown with its marked word belonging to another word.

## Amendment (2026-12-24): an occurrence that is not an Eligible occurrence

§10 is amended with a fourth event that invalidates an unused agreeing Review
context (spec [#4401](https://github.com/justin-hayes/mouseion/issues/4401)):
its current token is not an Eligible occurrence. That happens when
[ADR 0180](0180-occurrence-eligibility-lives-in-domain.md) §1's
`domain.OccurrenceEligible` rejects the token's language, effective lemma, part
of speech and dependency, such as when it is a Separable particle. The context
is removed on read, freeing its occurrence, as Study material is treated (ADR
0154). The check sits beside `domain.StudyOccurrenceIdentifies`, which keeps
its meaning and signature: a token can still identify the word and yet not be
an Eligible occurrence. A used context stays as history, and a disagreeing
context stays as evidence, as before.
