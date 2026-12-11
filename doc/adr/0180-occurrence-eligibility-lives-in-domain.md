# ADR 0180: Occurrence eligibility lives in domain

Status: **Accepted; implementation follows [#3697](https://github.com/justin-hayes/mouseion/issues/3697)** · Date: 2026-12-11 · Author: Justin + OpenCode

Specified in [#3693](https://github.com/justin-hayes/mouseion/issues/3693) and
tracked by [#3696](https://github.com/justin-hayes/mouseion/issues/3696).

It amends [ADR 0087](0087-vocabulary-counts-come-only-from-selection.md)
Decision 1, which names `selection` as the only home of the vocabulary
eligibility rule. It updates the references to that home in
[ADR 0091](0091-go-package-layering.md) (Context) and
[ADR 0140](0140-classical-function-words-leave-vocabulary.md) (Decision). Those
ADRs are not edited; this one records the change.

## Context

The rule that decides whether an analyzed occurrence is an **Eligible
occurrence** has no single home that every module can reach.

- Three of its four checks live in `internal/lexical`: what counts as a lemma at
  all, admissible lemmas, and closed-list function words (ADR 0102, ADR 0140).
- The fourth check, the allowed parts of speech with the separable-particle
  dependency, and the composed predicate `selection.OccurrenceEligible` live in
  `internal/selection`. The allowed parts of speech are a mutable map on
  `SelectionConfig`, although every production caller passes
  `selection.DefaultConfig`; only two tests change it.
- `selection` imports `domain`, so `domain` cannot call the predicate. Domain's
  Screening keeps its own copy of the part-of-speech list, with a comment that
  it mirrors `selection` because importing it would create a cycle.

Anyone asking "which words count as vocabulary?" has to read three packages and
a copy. [ADR 0052](0052-domain-owns-evidence-classification.md) makes the
domain the owner of evidence classification and rejects a separate package for
pure derivations over domain facts; occurrence eligibility is such a
classification. [ADR 0091](0091-go-package-layering.md) §1 lets `domain` import
only the standard library and `canonicalization`. `lexical` imports only
`canonicalization`, so it can join `domain` without a cycle.

## Decision

1. **The rule lives only in `domain`.** `domain.OccurrenceEligible(language,
   lemma, upos, dependency)` is the one Go owner of occurrence eligibility. This
   replaces ADR 0087 Decision 1's "The rule lives only in `selection`". Every
   module that needs the rule calls it, including `domain` itself, `selection`,
   both store adapters and the Classical manifest gates.
2. **ADR 0087's constraints stand.** There is one Go owner. SQL may fetch
   persisted facts and may accept prefilters that Go supplies from the rule, such
   as the Upcoming text part-of-speech tags, but it never filters on vocabulary
   eligibility or derives an effective vocabulary identity. ADR 0087 Decisions
   2 to 4 (consumers read the projection, thresholds stay in `selection`, a rule
   change bumps the builder version) are unchanged.
3. **The rule is fixed, not configured.** The vocabulary parts of speech (NOUN,
   VERB, ADJ, ADV) are a fixed domain set, which `domain` exposes so callers can
   build prefilters. `SelectionConfig` loses its part-of-speech map. The four
   checks are unchanged: the dependency is not the separable-particle relation,
   the lemma is admissible, the trimmed and upper-cased part of speech is in the
   set, and the word is not a closed-list function word.
4. **`lexical` folds into `domain`.** Its lemma check, function-word lemmas,
   vocabulary stopwords and lemma admissibility move to `domain`, and the package
   is deleted. ADR 0140's mechanism (a canonical lemma plus part of speech ADV)
   is unchanged; where ADR 0140 names `lexical.IsVocabularyStopword` and the
   shared `OccurrenceEligible`, read domain's stopword check and
   `domain.OccurrenceEligible`.
5. **`selection` keeps projection.** Candidate aggregation, effective identities,
   coverage statistics, review impact and its thresholds stay in `selection`,
   which calls the domain rule. Where ADR 0091's Context says the eligibility
   rule lives only in `selection`, read `domain`. §6's "to `selection` for
   vocabulary counts (ADR 0087)" still holds.
6. **The rule judges analysis only.** It decides on language, lemma, part of
   speech and dependency. Lemma corrections and Occurrence exclusions (ADR 0081,
   ADR 0087), person names (ADR 0148) and speaker labels (ADR 0103) are separate
   decisions and stay outside it.

## Consequences

- One function answers "is this occurrence vocabulary?", and a new Study read
  reaches for `domain.OccurrenceEligible`.
- Domain's Screening part-of-speech copy and its test are deleted. Ineligible
  identities no longer reach Screening because both adapters filter occurrences,
  which the store contract scenarios of [#3692](https://github.com/justin-hayes/mouseion/issues/3692)
  prove.
- No caller can judge eligibility with a different part-of-speech map. The two
  tests that changed the map are rewritten: the PROPN selection test tests the
  PROPN fallback of ADR 0148, and the Latin admission test tests lemma
  admissibility through `domain`.
- The move changes no eligibility outcome, so the projection builder version
  does not move. The persistence guard that forbids eligibility predicates in
  SQL stays unchanged. There is no schema, migration or sqlc change.
- `domain` grows by the lemma and function-word lists. They remain code, so a
  change to them is a reviewed change (ADR 0140).

## Alternatives considered

- **Keep the rule in `selection`.** Rejected: `domain` cannot import
  `selection`, so the domain either keeps a copy of the part-of-speech list that
  can drift or cannot apply the rule at all.
- **A leaf `lexical` package owning the whole rule.** Rejected: ADR 0091 §1
  denies `domain` every internal package but `canonicalization`, so `domain`
  could not call it without amending that rule. It would also keep eligibility
  outside the domain that owns evidence classification (ADR 0052) and leave
  readers a second package to find; every caller already imports `domain`.

## Related

- [ADR 0052: The domain owns evidence classification](0052-domain-owns-evidence-classification.md)
- [ADR 0081: Learner-owned occurrence lemma corrections](0081-learner-owned-occurrence-lemma-corrections.md)
- [ADR 0087: Vocabulary counts come only from selection](0087-vocabulary-counts-come-only-from-selection.md)
- [ADR 0091: Go package layering](0091-go-package-layering.md)
- [ADR 0102: French language support](0102-french-language-support.md)
- [ADR 0103: Version source structure without rewriting frozen evidence](0103-source-structure-and-poetry-evidence.md)
- [ADR 0140: Ancient Greek and Latin function words leave vocabulary](0140-classical-function-words-leave-vocabulary.md)
- [ADR 0148: Named entities from the analysis](0148-named-entities-from-the-analysis.md)
