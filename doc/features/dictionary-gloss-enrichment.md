# Dictionary gloss and morphology enrichment (Wiktextract/Kaikki)

Status: **Implemented (dictionary index and provider)** · Extended by ADR 0068
(pronunciation, principal parts) and ADR 0069 (LLM sense selection and fallback
gloss) · Date: 2026-09-14 · Updated: 2026-12-04

This describes the dictionary provider. The Anki card contract, deck freeze and
dictionary-authored card meaning are retired with the Prepared deck (ADR 0136)
and are not described here. Study uses the
provider as evidence: the contextual Gloss is written by the LLM and cites
dictionary senses (see [contextual gloss preparation](contextual-gloss-preparation.md)),
and a language with source-evidence cards looks its entries up here
([Study](study.md)).

## Motivation

Mouseion needs English meaning evidence and morphology that are local,
deterministic and free of an external service. The `DictionaryLookup` seam
(`internal/enrichment/enrichment.go`) leaves the source open, and ADR 0007
deferred a built-in dictionary provider.

Open dictionary data solves this: Wiktionary extracted by Wiktextract and
published as Kaikki.org JSONL provides concise English glosses, senses with
tags/topics/examples, inflection forms, and IPA for German, Italian, Modern
Greek, French, and Ancient Greek, regenerated from Wiktionary dumps roughly
weekly.

## Goal

A built-in dictionary enrichment provider: a local lexical lookup over a
build-time-derived read-only SQLite index (the **dictionary index**) that
supplies per-candidate (i) a compact, context-ordered set of English glosses
and (ii) definitive morphology (gender, article, plural). German, Italian and
French are symmetric. The external LLM chooses the contextual Gloss over this
evidence.

## Scope

- **Index as a build artifact**: a `make` target using the Python standard
  library downloader
  derives a compact per-language SQLite file from the raw Wiktextract JSONL
  (enwiktionary `de`/`it`/`el`/`fr`/`grc` entries — English glosses), capturing the dump and
  extraction date as `provider_version` and the source file's sha256 as
  `source_sha256`. Not the deprecated per-language
  downloads; not a Postgres import. See the [operator refresh instructions](../operations.md#dictionary-index).
- **In-process Go provider**: the index is read at startup via pure-Go
  `modernc.org/sqlite` (no CGO); a local lexical-provider implementation
  resolves glosses and morphology from it. No new gRPC service; the NLP service
  is untouched (ADR 0023 scope unchanged).
- **Sense set**: a compact ordered sense set — top-N senses (default three),
  each gloss truncated to a token budget (≤ 10 tokens). The set is the floor;
  context ranking only reorders it.
- **Sense ordering without an LLM**: a deterministic context score (simplified
  Lesk): overlap between the sentence context (content words ±5 around the
  bolded target, plus its dependency relations) and each sense's context words
  (gloss tokens, example-sentence tokens, topic/category labels). Fixed-phrase
  senses ("zu Hause", "a casa") get a large boost when the chunk appears.
  Tie or low score → Wiktionary primary sense (sense #1).
- **Morphology**: gender/article (der/die/das; il/lo/la; ο/η/το) and plural
  from the ranked top sense's forms. French gender is recorded on NOUN rows
  only, an invariable head yields the literal plural `invariable`, and a noun's
  article is resolved from its gender and aspirated-h evidence (ADR 0102). The index records the aspirated-h
  evidence Wiktionary provides in its `h_status` column; its absence is unknown,
  never mute.
- **Pronunciation**: the entry's IPA, normalized in the derivation step toward a
  standard phonemic `/…/` form (optional segments and regional variants
  discarded), carried as the entry's IPA, absent when Wiktionary has none. French keeps the optional schwa `(ə)` verbatim and accepts untagged
  transcriptions and those tagged France, Europe or Paris, omitting IPA when
  only other regional tags exist. See
  [ADR 0068](../adr/0068-recognition-card-meaning-and-form-presentation.md).
- **Principal parts**: a German verb's third-person singular present, preterite, and
  past participle (`geht · ging · gegangen`) from the Wiktextract headword
  summary and carried as the entry's principal parts. An Italian verb's
  first-person singular present, first-person singular past historic and past
  participle, then its auxiliary (`vado · andai · andato · essere`), come from
  the entry's tagged `forms` only. A form tagged uncommon, archaic, obsolete,
  rare, dated, poetic, literary, dialectal or regional is a variant and never
  chosen. All three verb forms are required, or nothing is stored; per slot
  the first remaining form wins (`vedo · vidi · visto`, not `veduto`). The
  auxiliary is optional: every auxiliary not tagged `also` is kept, joined
  with `/` (`passo · passai · passato · essere/avere`). Wiktionary's stress and vowel-quality accents are removed
  (`vàdo` → `vado`), keeping an accent on the final vowel (`andò`); a
  placeholder form (`-`) counts as missing. A French verb's past participle and
  the auxiliary its conjugation table names (`venu · être`, `pris · avoir`;
  both when the table names both) come from the entry's tagged `forms` and its
  compound-tense head (`avoir + past participle`); both parts are required.
  Greek verbs have none, and no conjugation summary is invented. Form
  coverage is partial, so the field may be absent. See
  [ADR 0068](../adr/0068-recognition-card-meaning-and-form-presentation.md).

## Non-goals

- Frequency data — absent from Kaikki; ADR 0018 removed global frequency.
- Native-language definitions (de/it *edition* extracts) — a separate later
  phase.
- Audio — the index carries no media. IPA pronunciation is now in scope
  ([ADR 0068](../adr/0068-recognition-card-meaning-and-form-presentation.md)).
- LLM sense selection and fallback gloss — a separate feature
  ([llm-sense-selection.md](llm-sense-selection.md), ADR 0069).
- Example-sentence backfill for lemmas whose best sentence fails the quality
  gate.
- A dictionary gRPC service, or Postgres storage of raw dictionary data (ADR
  0018 precedent).
- Changing representative-sentence selection.

## Requirements

### Index derivation

- Derived from the raw Wiktextract JSONL (enwiktionary `de`/`it`/`el`/`fr`/`grc`,
  `lang_code` filter), not the deprecated post-processed per-language downloads.
- Regenerated by a `make` target from the weekly Kaikki dumps; the build
  records the dump date, extraction date, wiktextract commit and the source
  file's sha256, plus an index format version.
- Read-only SQLite, mmap-friendly, loadable at startup; lookups keyed by
  normalized lemma (Unicode lowercase + German post-1996 canonicalization and
  the per-language canonical profiles, matching the vocabulary identity).
- French (`fr`) entries follow ADR 0102: English glosses, gender on NOUN rows,
  plural or `invariable`, aspirated-h evidence, region-filtered IPA, and a
  verb's past participle and auxiliary from its tagged forms, with no
  conjugation summary.
- Ancient Greek (`grc`) entries are stored one row per source entry, never
  merged by key, with the NFC source headword, mapped UPOS, etymology number,
  senses, and no normalization key. A separate `greek_noun_forms` table holds
  each noun's head-template genitive and gender for the Study forms line
  ([ADR 0168](../adr/0168-ancient-greek-noun-forms-line.md)), and a
  `greek_verb_forms` table each verb's principal parts
  ([ADR 0170](../adr/0170-ancient-greek-verb-principal-parts.md)) and a
  `greek_adjective_forms` table each adjective's feminine and neuter
  ([ADR 0171](../adr/0171-ancient-greek-adjective-forms-line.md)). The server computes
  `ancient-greek/1` keys when it opens the index and reports `grc` as
  unavailable on an index older than the Ancient Greek format. Matching is on
  key and part of speech; the lexical discriminator is never used and every
  matching entry is returned. An entry with no mapped part of speech is weaker
  lemma-only evidence. Source headwords whose key is not admissible are skipped
  and counted.
- License: CC BY-SA 4.0 / GFDL dual; attribution notice retained with the
  index.

### Sense set

- Default rendering is a compact ordered sense set (top-N ≤ 3, ≤ 10 tokens per
  gloss); the set is never empty when the index has the lemma.
- Ordering is the deterministic context score above; primary-sense fallback on
  tie/low score.
- The context-aware LLM chooses the contextual Gloss over a bounded candidate
  sense set, or supplies a fallback gloss. See
  [contextual-gloss-preparation.md](contextual-gloss-preparation.md),
  [llm-sense-selection.md](llm-sense-selection.md) and
  [ADR 0069](../adr/0069-llm-sense-selection-and-fallback-gloss.md).

### Morphology

- Gender/article and plural for nouns resolved from the ranked top sense's
  forms. French records gender on NOUN rows only and leaves the article to the
  consumer (ADR 0102).
- The article is a genuine nominative definite article (`der`/`die`/`das`;
  `il`/`lo`/`la`/`l'`; `ο`/`η`/`το`) or empty: `article_for` must not accept a
  form that is also tagged plural or otherwise inflected. See
  [ADR 0067](../adr/0067-recognition-card-morphology-presentation.md).
- A lemma the index does not hold is a normal result (`found=false`) that never
  blocks preparation.

### Provenance

- The index `provider_version` (dump/extraction date) identifies the dictionary
  a result came from; Study records the dictionary pin a no-dictionary-entry
  omission was made against and tries the word again when the pin changes.
- The dictionary is local and deterministic, so it does not depend on the
  configured translation provider.

## Acceptance criteria

- [x] A lemma the index holds resolves a populated, ordered sense set
      deterministically, with no LLM configured
- [x] The sense set is never empty for an indexed lemma
- [x] Sense ordering is deterministic and stable across repeated lookups
- [x] A fixed-phrase sense ranks first when the sentence contains the phrase
      ("zu Hause", "a casa")
- [x] German, Italian, and Modern Greek nouns resolve gender/article/plural from
      the index
- [x] No dictionary data in Postgres; no new service; NLP service unchanged
- [x] Attribution notice retained per CC BY-SA / GFDL
- [x] A form tagged plural is never accepted as a noun's article
- [x] IPA is normalized in the derivation; an absent IPA is a valid entry
- [x] Italian verbs with tagged forms carry principal parts and the auxiliary;
      one missing a verb form, or with no tagged forms, carries none
- [x] German verbs carry principal parts; Greek verbs do not use the Germanic
      extractor, and an absent value is a valid entry

## References

- [ADR 0064: Built-in dictionary enrichment provider](../adr/0064-dictionary-enrichment-provider.md)
- [ADR 0007: Enrichment providers, caching, and privacy](../adr/0007-enrichment-providers-caching-privacy.md)
- [ADR 0018: Remove global frequency dataset (DWDS) import](../adr/0018-remove-dwds-frequency.md)
- [ADR 0021: Contextual sentence translation cache](../adr/0021-contextual-translation-cache.md)
- [ADR 0029: Recognition-card sentence presentation](../adr/0029-recognition-card-sentence-presentation.md)
- [Kaikki.org](https://kaikki.org/) — Wiktextract extraction of Wiktionary, JSONL dumps
- [Wiktextract](https://github.com/tatuylonen/wiktextract) — the extractor
