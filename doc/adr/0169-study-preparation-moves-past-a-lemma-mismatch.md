# ADR 0169: Study preparation moves past a lemma mismatch

Status: **Accepted; implemented (#2723)** · Date: 2026-12-08 · Author: Justin + OpenCode

Amends [ADR 0112](0112-gloss-is-lemma-sense-in-citation-form.md)'s
`lemma_mismatch` clause ("A `lemma_mismatch` card is omitted, like an
`ambiguous` one") as it applies to Study material. Decided in
[#2723](https://github.com/justin-hayes/mouseion/issues/2723), where the stored
shape was settled before any SQL was written (ADR 0038, ADR 0070). ADR 0112's
response contract is unchanged: the provider still returns `lemma_mismatch`
when the sentence evidently uses a different lexeme than the target lemma.

## Context

ADR 0112 omitted a `lemma_mismatch` card from its Prepared deck. ADR 0136
retired the Prepared deck; contextual Glosses now feed Study material, which is
prepared from a word's Representative sentence. Study kept the omission: any
unresolved answer made the whole word unpreparable after one sentence.

A `lemma_mismatch` answer is evidence about one sentence, not about the word.
The *fernsehen* case is typical: the analyzer gives one occurrence of `sehen`
the wrong lemma, while the word's other sentences use `sehen` as it is. Giving
up on the word costs it every one of those sentences.

ADR 0136 also retired Lemma review, Lemma review flags and Lemma suggestions.
Nothing flags an occurrence in advance, and a wrong vocabulary identity is
fixed only from a Wrong-word Study report.

## Decision

1. **A `lemma_mismatch` answer moves preparation to the word's next sentence**,
   in the existing order: the met sentence first, then the tier Book's, then
   the Corpus's best, with the sentence-quality gate, the Idiom-avoiding
   search where the language's switch is on, Read text, and the learner's
   retired contexts all applied as before.
2. **One preparation makes at most three provider calls.** When every sentence
   is rejected, or the three calls are spent, the word is unpreparable for its
   meaning, as a single rejection made it before. It is tried again when its
   evidence changes, as any unpreparable word is.
3. **A rejected sentence is never sent again for the word in the same analysis
   run.** Each rejection is stored in `study_lemma_mismatch`: the word's full
   vocabulary identity and the rejected occurrence (Book, analysis run, corpus,
   sentence and token), keyed by both, deleted with its owner or its run. It is
   matched by run and sentence, as a retired context is. It is not carried
   across an Analysis update: a new run is new evidence and may give the
   sentence another lemma. So a River retry, a later attempt, a
   re-introduction or a refresh never pays for the same rejection twice, and a
   later attempt starts past the sentences already rejected.
4. **A refresh does not move on.** It is prepared from its pinned occurrence
   ([ADR 0154](0154-study-material-follows-its-occurrence-across-analysis-updates.md)); a rejection is stored and the refresh fails as before, and a
   pinned sentence already rejected is not sent.
5. **The rejection is evidence for preparation only.** It flags no occurrence,
   changes no vocabulary identity and is never shown to the learner. A wrong
   word is still repaired from a Wrong-word Study report.
6. **Unchanged:** every other unresolved answer still makes the word
   unpreparable after one sentence; Idiom material keeps its own contract
   ([ADR 0137](0137-idioms-are-study-items.md)); source-evidence languages' evidence-assisted pass carries no
   unresolved kind ([ADR 0138](0138-study-for-source-evidence-languages.md)).

## Alternatives considered

- **Keep the omission.** Simple, but a single analyzer error on one sentence
  costs the word all its other sentences.
- **Remember rejections only for one preparation.** No migration, but a River
  retry after a provider failure, a re-introduction after an Unsuitable-context
  report, or a refresh pinned to the sentence would send it again.
- **Flag the occurrence for the learner.** Retired with Lemma review by
  ADR 0136.

## Consequences

- A word whose sentences keep being rejected costs up to three provider calls
  per preparation instead of one, still inside the demand-led window.
- One additive table, `study_lemma_mismatch` (migration 000144), with no
  backfill. Dropping it loses only which sentences were rejected, so such a
  sentence may be asked once more.
- `doc/features/study.md` and `doc/features/contextual-gloss-preparation.md`
  describe the behaviour.

## Related

- [ADR 0112: The Gloss is the lemma's sense in citation form](0112-gloss-is-lemma-sense-in-citation-form.md)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [Study specification](../features/study.md)
