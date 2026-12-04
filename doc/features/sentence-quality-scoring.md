# Sentence-quality scoring (GDEX-informed)

Status: Implemented · Date: 2026-09-12 · Updated: 2026-12-04

## Motivation

The sentence-quality gate (the `sentencequality` package, used by
[Study](study.md) when it prepares Study material for a word or Idiom and when it
chooses Fluency contexts) scores a candidate sentence from its text, target surface, source location, and,
for German candidates, persisted dependency data. It can reject fragments
without a finite verb and subject and rank accepted examples by a deterministic
GDEX-style score. ADR 0020 deferred sentence-quality scoring; this feature
implements it.

The GDEX (Good Dictionary Examples) rubric
([zentrum-lexikographie/gdex](https://github.com/zentrum-lexikographie/gdex))
addresses exactly this problem with a deterministic, rule-based scorer: knock-out
criteria that gate a sentence outright, plus gradual criteria that score it.
With the normalized corpus and dependency parses now persisted at analysis time
([ADR 0059](../adr/0059-persisted-normalized-corpus-for-concordance.md),
[ADR 0060](../adr/0060-persist-dependency-parses.md)), the two syntax-based checks
are computable without re-running NLP — the GDEX-readiness criterion from the
dependency-parse foundation.

## Goal

A deterministic, explainable sentence-quality rubric informed by GDEX, computed
over the persisted corpus when Study material is prepared, that (i) adds
finite-verb-and-subject as a knock-out in the gate and (ii) ranks accepted candidate sentences by
a gradual GDEX-style score (target-in-subordinate-clause, deixis, named-entity
density, optimal length). German-specific GDEX resources are first pass; Greek
and Italian candidates use the generic deterministic rubric.

## Scope

- **Derivation at preparation time**: the sentence-quality module reads the candidate
  sentences' tokens and dependency structure from the persisted corpus (sentence
  ordinal ↔ `sentence_ordinal`), batches them, and scores on the fly. Rubric
  changes apply to existing analyses the next time material is prepared.
- **Gate**: `ScoreSentenceQuality` gains finite-verb-and-subject as a rejection
  reason; the existing length, boundary, target-presence, location, and
  structural-noise criteria are unchanged.
- **Ranking**: the GDEX gradual score ranks accepted candidates; source order
  breaks ties, so the choice stays stable.
- **Evidence**: Study material records the winning sentence's source, so the
  choice can be traced.

## Non-goals

- Language-specific GDEX resources for Italian (`it`) or Greek (`el`) — the
  generic rubric is available now, while language-specific deixis and other
  resources remain deferred.
- The VulGer obscenity blacklist — a German-only data asset (CC-BY-SA); deferred.
- The DWDS frequency whitelist — ADR 0018 removed global-frequency data.
- Changing the order in which new words are offered or the policy for words with
  no usable sentence.
- Truncating or paraphrasing the chosen sentence — ADR 0029 keeps the complete
  source sentence.
- Surfacing quality to the learner; the score is an internal selection signal.

## Requirements

### Rubric (German, first pass)

**Knock-outs (rejection reasons).** The existing gate reasons (too short or
fragmented, too long, target not present as a word, invalid source location,
incomplete sentence boundaries, structural noise or boilerplate) plus:

- **No finite verb and subject**: neither the sentence root nor any direct
  dependent of the root is a finite verb (UPOS `AUX`/`VERB` with finite
  morphology) for which that verb or the root has a subject dependent (`nsubj`,
  `nsubj:pass`, or `csubj`). As in GDEX, the finite verb may sit below the
  root: UD German roots compound tenses at the participle or infinitive and
  copula sentences at the predicate, with the finite verb attached as `aux`,
  `aux:pass` or `cop` (#2219). Computed from the persisted morphology and
  dependency/head data.

**Gradual score (ranking among accepted candidates, 0–1):**

- **Target-in-subordinate-clause**: if every occurrence of the target sits in a
  subordinate-clause subtree (`acl`, `advcl`, `ccomp`, `csubj`), the sentence is
  penalized; a target in the main clause is preferred.
- **Deixis**: presence of German deictic terms (`hier`, `dort`, `jetzt`,
  `gestern`, `heute`, `morgen`, …) and personal pronouns is penalized — deictic
  sentences read poorly out of context.
- **Named-entity density**: proper nouns (`PROPN`) are penalized — examples full
  of names and places are poor general examples.
- **Optimal length**: a token-count window scores best, extending the existing
  "useful context window" notion.
- **Rare characters**: characters outside a normal typographic set are
  penalized; control characters remain a knock-out.

**Determinism.** The rubric is a pure function over (sentence tokens,
dependencies, target, language resources); it is stable for a fixed analysis and
stable across repeated runs.

### Study integration

- Study chooses the winning sentence per word with the gate, using the GDEX
  gradual score as the primary ranking among accepted candidates, then source
  order. The order in which new words are offered is unchanged.
- A word with no acceptable sentence is marked unpreparable and skipped
  ([Study](study.md#preparation)).

## Acceptance criteria

- [x] A sentence without a finite verb and subject is rejected by the gate
- [x] Among accepted candidates, main-clause targets rank above
      subordinate-clause targets; non-deictic, entity-light, well-length
      sentences rank above their opposites
- [x] The ranking is deterministic and stable across repeated preparations
- [x] The order in which new words are offered is unchanged
- [x] A word with no acceptable sentence is skipped and remains eligible

## References

- [ADR 0062: Sentence-quality scoring derived from the persisted corpus](../adr/0062-derived-sentence-quality-scoring.md)
- [ADR 0060: Persist dependency parses in the normalized corpus](../adr/0060-persist-dependency-parses.md)
- [ADR 0029: Recognition-card sentence presentation](../adr/0029-recognition-card-sentence-presentation.md)
- [Dependency Parse Foundation](dependency-parse-foundation.md)
- [Recognition-card sentence presentation](../archive/features/recognition-card-sentence-presentation.md)
- [GDEX – Good Dictionary Examples](https://github.com/zentrum-lexikographie/gdex) —
  the rule-based sentence scorer this rubric adapts
