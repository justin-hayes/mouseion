# Analysis Insights

Status: Implemented · Date: 2026-08-24 · Updated: 2026-12-04

Coverage is read from [Study](study.md): the numerator is the Book's tokens whose
effective vocabulary identity is **Mature** ([ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)).
A second, lighter figure also counts words in study. Coverage appears on the
Current reading hero, on each Book row in Reading, and on the Book detail page
as a comprehension bar with the Mature and In study shares and the number of
words still missing to the next coverage band. There is no learner vocabulary
other than Study progress, and no deck button.

## Problem

After a book is analyzed, a learner needs more than an analyzed status. They
need evidence for deciding whether to read the book now, study its vocabulary
first, or choose another book.

## Goals

- Show how much of the book is covered by the words the learner has matured in
  Study, and how much more by words in study.
- Show the vocabulary investment required to reach 95%, 97%, and 99% token
  coverage.
- Show the highest-impact unknown vocabulary without presenting every internal
  vocabulary-state category.
- Surface only concrete, reproducible analysis-quality gaps as warnings.
- Keep every metric explainable and reproducible from the resulting corpus scope
  and the learner's Study progress.

## Non-goals

- A single opaque reading-difficulty score.
- Treating a word in study, or a word with Study material prepared, as mastered.
- Introducing corpus-scale core-vocabulary resources in this feature.
- Estimating calendar time to mastery without an explicit learner-rate model.
- Presenting heuristic structural signals as authoritative proficiency levels.

## Metric contract

### Vocabulary coverage

Primary coverage is token-weighted:

```text
Mature analyzable token occurrences / total analyzable token occurrences
```

An analyzable token occurrence is an occurrence retained by the existing NLP and
selection filters: punctuation, proper names, and stop words are outside the
metric. The denominator is the persisted analyzable-token total, so excluded
occurrences stay in it and only word tokens count; an Idiom changes nothing. The
numerator is the occurrences whose effective vocabulary identity is Mature in
Study, with the Book's confirmed Lemma corrections applied. The second figure,
**In study**, adds the occurrences of words that are in Study but not yet
Mature. A word the learner discarded leaves the Book's coverage: its
occurrences are taken out of the total and count as neither Mature, in study nor
unknown ([ADR 0146](../adr/0146-learners-can-discard-study-items.md)). Words the
learner marked known count as covered in both the Mature and In study figures
and stay in the total, as Mature words do; no surface shows a separate Marked
known share ([ADR 0206](../adr/0206-learners-can-mark-words-known.md)).

The counts are the Book's effective vocabulary counts. While they are being
rebuilt, coverage is withheld rather than derived from raw corpus counts, and
the surfaces show it as unavailable.

The underlying calculation retains distinct lemma counts and occurrence counts
because lemma coverage and token coverage answer different questions. Percentages
use the integer occurrence counts; presentation may round the resulting ratio,
but selection never uses a rounded percentage.

### Threshold requirements

Threshold investment uses the resulting corpus scope's full analyzable-token
denominator. The unknown-to-learn list is the Book's words that are not Mature.
Words already in study stay in the Mature-coverage arithmetic as unknown, but
they are not offered as new vocabulary to learn. For target `T`, additional
vocabulary to learn is the smallest frequency-ordered prefix of the identities
not yet in study which, when added to the Mature occurrences, reaches `T` percent
of all analyzable tokens. If current coverage already reaches the target, the
required lemma count is zero; when even every candidate would not reach it, the
target is not reachable.

Candidates are ordered by descending analyzed-scope occurrence count. Equal counts
are ordered lexicographically by `(language, canonical lemma, UPOS,
discriminator)`. The threshold comparison uses exact integer arithmetic:

```text
(Mature occurrences + selected unknown occurrences) * 100
    >= analyzable occurrences * T
```

Initial targets:

- 95%
- 97%
- 99%

The comprehension bar's gap line names the next band above the Book's Mature
coverage (95%, 97% or 99%) and how many more words reach it, and says nothing at
99% or above.

### Vocabulary categories

The calculation distinguishes:

- Mature words (Mature in Study);
- Marked known words, which count as covered in both figures without becoming
  Mature in Study;
- words in study that are not yet Mature;
- unknown words, which is every word that is not Mature or Marked known;
- the unknown words not yet in study, which are the candidates for the
  investment thresholds.

Words in study are not silently reported as Mature. All values are calculated
on demand from the persisted corpus statistics and the learner's current Study
progress, so a grade, a Lemma correction or a discard shows at once and leaves no
persisted coverage or mastery snapshot.

## Presentation

The learner-facing presentation is the comprehension bar and its legend (Mature,
In study and the gap to the next band) and the Book's coverage line on a Reading
row. It removes vocabulary investment, highest-impact unknown vocabulary,
analyzed-scope detail, text profile, projected token coverage, the detailed
coverage-stat list, and analysis history. The underlying metric contracts,
persisted aggregates, thresholds, top-unknown data, and operational audit records
remain intact for internal analysis services.

Quality warnings are limited to gaps reproducible directly from persisted
analyzer output: no sentences, analyzer-provided sentences with no tokens, or
normalized tokens with no vocabulary-analyzable tokens. Each rendered warning
explains which retained metric or action is affected; the UI does not infer a
general quality grade. When none of these gaps exists, the page renders no
analysis-quality note. Legacy analyses without reproducible coverage or
sentence aggregates must be rerun to become the current analysis.

## Difficulty dimensions

Do not collapse difficulty into one unexplained number. Persist these dimensions
separately even though the current learner-facing analysis surface does not
display a text profile:

- lexical coverage and unknown-word concentration;
- sentence length and structural complexity;
- named-entity, quotation, and editorial-material density;
- extraction and analysis quality.

The structural metric contract is recorded in [ADR 0026](../adr/0026-structural-text-profile.md).

## Documentation and delivery

The repository feature document is the product source of truth. Stable metric decisions may be recorded in a dedicated ADR. GitHub issues track implementation slices and PRs provide delivery/verification history. No GitHub Project or GitHub Milestone is required for this feature.

The lexical contract is recorded in [ADR 0025](../adr/0025-analysis-coverage-threshold-metrics.md),
and the structural contract in [ADR 0026](../adr/0026-structural-text-profile.md).

## EPUB analysis and reanalysis

The current analysis processes the Book's identified main text when declared
EPUB structure provides one, and the entire acquired EPUB otherwise
([ADR 0066](../adr/0066-main-text-selection-from-epub-structure.md)). Its
coverage, thresholds, and top unknowns use the resulting corpus, without
exposing a separate scope-detail section.

Study material is prepared from the exact immutable completed analysis that owns
the corpus. It is not available for queued, running, failed, cancelled, or
legacy-only analysis state.

Reanalysis explicitly submits a new run for the current source revision; it is
the point at which a Book with an older whole-book result adopts main-text
selection. When the run completes, it replaces the book's
single current learner-facing analysis. Earlier immutable analyses and corpora
remain owner- and source-material-scoped operational audit records, not
learner-facing result history. Internal source and
extracted-unit provenance remains available for audit and compatibility without
exposing a learner-facing scope-confirmation step.
