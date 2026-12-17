# ADR 0148: Named entities from the analysis

Status: **Accepted; implemented (#3084, #3134); decision 5's Named-entity check amended by [ADR 0198](0198-a-card-anchors-on-its-own-occurrence.md)** · Date: 2026-11-30 ·
Author: Justin + OpenCode

Tracked by [#3041](https://github.com/justin-hayes/mouseion/issues/3041).
The probe in decision 4 is recorded in
[ner-probe.md](../evidence/ner-probe.md). Amends
[ADR 0005](0005-vocabulary-identity-normalization-ranking.md) (proper-noun
exclusion), [ADR 0060](0060-persist-dependency-parses.md) (its rejection of
optional capabilities) and [ADR 0102](0102-french-language-support.md) (its
exclusion of NER). Relies on
[ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md) for how
existing Books receive entities.

## Context

Mouseion is growing from a vocabulary tool into a reading and study platform
for philology and digital humanities. Names matter to both. Learners are
offered name homographs such as *Rosa*, *Wolf* or *Bach* as vocabulary when the
tagger calls them nouns. Readers of long works want to know who and where. Today
the only signal is the `PROPN` part of speech, one word at a time:

- Vocabulary admission excludes `PROPN` by part of speech (ADR 0005), so a
  person's name tagged `NOUN` is admitted, and multi-word names such as
  *Palazzo Madama* are not seen as one name.
- GDEX's "named-entity density" counts `PROPN` words.
- The baseline schema has a `corpus_tokens.named_entity` column, but nothing
  has ever written or read it. ADR 0060 mentioned `ner` as an optional
  processor and rejected optional capabilities. ADR 0102 excluded NER for
  French.

Stanza 1.15.0's pinned manifest has NER for German (`germeval2014`, also
`conll03` and transformer variants), Italian (`fbk`, `fbk_bert`) and French
(`wikinergold_charlm`, `wikinergold_camembert-large`), and none for Modern
Greek. Imported Ancient Greek and Latin analyses carry no entities.

## Decision

1. **A Named entity is a typed span.** The analysis records each Named entity as
   a span of one or more words in one sentence, with one of four types:
   person, place, organisation or other. Each model's labels map onto these
   (`PER`→person, `LOC`→place, `ORG`→organisation, `OTH` and `MISC`→other).
   The analysis run records the model's original label set in its provenance.
2. **Spans have their own table.** Entities are stored in a span table keyed by
   analysis run and sentence, holding the first and last word ordinal and the
   type, as unprinted syntax nodes and Multiword tokens are. The never-written
   `corpus_tokens.named_entity` column is dropped in a separate migration.
3. **NER is a per-language capability.** The NLP service runs `ner` for German,
   Italian and French and advertises it in that language's capabilities.
   Modern Greek and imported analyses have no entities. Every consumer falls
   back to `PROPN` where a run has no entities, and no learner-facing surface
   mentions missing entities unless it lists entities. This reverses ADR 0060's
   rejection of optional capabilities for NER only; `depparse` stays required.
4. **CPU models, measured first.** The packages are German `germeval2014`,
   Italian `fbk` and French `wikinergold_charlm`, pinned and checksummed like
   the French pipeline (ADR 0102). The probe in
   [ner-probe.md](../evidence/ner-probe.md) recorded each model's load time,
   memory and per-sentence latency, and a hand-checked precision sample on
   literary text: German 88.5%, Italian 84.3% and French 81.6%. All three are
   adopted. Italian and French fall below the probe's own 85% floor, but their
   person-entity errors are few and narrow: sentence-initial interjections,
   *Dio*/*Dieu* and a nationality. Each one costs a single occurrence of
   vocabulary evidence, and an Occurrence exclusion still fixes it. The
   transformer variants need a GPU the deployment lacks. A transformer variant
   may replace a package later as a pipeline-identity change.
5. **Person names are not vocabulary evidence.** A word inside a person entity
   is not vocabulary evidence, whatever its part of speech. Words inside place,
   organisation and other entities stay vocabulary evidence, since *palazzo* or
   *Haus* in a name is still a word worth learning. A word inside any entity is
   never chosen as a representative sentence's target. Where a run has no
   entities, the `PROPN` exclusion applies as before.

   > **Amended by [ADR 0198](0198-a-card-anchors-on-its-own-occurrence.md)
   > (2026-12-17).** The card bolded the first match of the target's surface,
   > so Study also vetoed a sentence when that first-match anchor lay inside a
   > Named entity, even when the scored occurrence did not. A card now anchors
   > on its own occurrence. The Named-entity check uses that occurrence's own
   > anchor: its word, or its Multiword token's written form. The first-match
   > veto is retired. A name elsewhere in the sentence that shares the
   > target's surface no longer rejects the sentence. Implementation follows.
6. **GDEX moves to entities.** Where entities exist, GDEX's named-entity
   density counts each entity span once, so a multi-word name counts once, plus
   every `PROPN` word outside any span, so a name the model missed still
   counts. A run without entities therefore counts `PROPN` words exactly as
   before. The change ships with a before-and-after measurement. Speaker
   attribution does not change: speaker labels come from source structure (ADR
   0103), not from a part-of-speech test, so there is no `PROPN` check for
   entities to replace.
7. **Existing Books are updated by Analysis update.** Adding NER changes
   vocabulary evidence, so the German, Italian and French normalization
   versions are raised. Books are offered a learner-confirmed Analysis update
   (ADR 0107); nothing is reanalysed automatically.
8. **Not yet.** Learners cannot correct a Named entity; an Occurrence exclusion
   or Lemma correction still fixes a single word. Entity indices and a
   Concordance filter by entity type are a later spec, built on decision 2's
   storage.

## Consequences

- ADR 0005's "exclude proper nouns (UPOS `PROPN`/NER)" now means decision 5.
- Analysis of German, Italian and French takes longer and the NLP image holds
  three more models; decision 4's probe records how much.
- Modern Greek learners keep the `PROPN` behaviour until a Greek NER model is
  adopted.
- The Idiom rule "a Named entity is never an idiom" can use entity spans
  instead of capitalisation and `PROPN`.
- The never-written `corpus_tokens.named_entity` column is dropped in a guarded
  migration (ADR 0038). The guard raises rather than silently discard any value
  a hand-written or pre-release database holds. If it blocks an upgrade, the
  operator stops before the drop, keeps a backup that includes `corpus_tokens`,
  inspects the non-null rows, preserves the values elsewhere if they matter, and
  re-runs the migration. The down migration restores only an empty column, so
  the backup is the only recovery of the discarded values.

## Alternatives considered

- **Per-token BIOES tags in `corpus_tokens.named_entity`.** Rejected: every
  consumer would rebuild spans, and the column's shape invites one tag per
  word without a span identity.
- **Exclude every word inside any entity from vocabulary.** Rejected: place and
  organisation names often contain common words a learner benefits from.
- **Transformer NER packages.** Deferred: the BERT, Electra and CamemBERT
  variants cost much more CPU time and memory and need a GPU the deployment
  lacks; decision 4's probe found the charlm models good enough on fiction.
- **Modern Greek NER from another toolkit.** Deferred: gr-nlp-toolkit and
  spaCy `el_core_news` both offer Greek NER and are candidates to evaluate
  against the research in
  [modern-greek-nlp.md](../research/modern-greek-nlp.md).
- **Recognising speaker labels from person entities.** Rejected for now:
  speaker labels come from EPUB markup and imported structure, so nothing
  tests a label's part of speech. Guessing labels from unmarked text would be
  a new feature with its own spec.
- **Other Stanza processors.** Deferred, each for its own reason:
  - *Constituency parsing* exists only for German and Italian, is costly, and
    dependency parses already answer the syntax queries Mouseion makes.
  - *Coreference* exists only for German and French, as an optional
    transformer model that is slow on CPU.
  - *Sentiment* exists only for German, trained on tweets, and does not suit
    literary text.
  - *Language identification* could mark embedded foreign passages, such as
    French dialogue or Latin quotations, so they stay out of vocabulary. It is
    worth a separate decision when a Book shows the problem.
