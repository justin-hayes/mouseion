# ADR 0173: Modern-language Glosses receive the dictionary's senses

Status: **Accepted; implementation follows [#3581](https://github.com/justin-hayes/mouseion/issues/3581)** · Date: 2026-12-09 · Author: Justin + OpenCode

Amends [ADR 0079](0079-contextual-glosses-require-llm.md) (its meaning-evidence
clause now applies to Study material) and
[ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md) (which
moved Gloss preparation to Study material without that clause). Leaves
[ADR 0138](0138-study-for-source-evidence-languages.md) unchanged: the
source-evidence languages keep their Evidence-assisted provider pass. It
changes no Postgres schema and needs no migration.

## Context

ADR 0079 grounded each modern-language contextual Gloss in the dictionary: the
provider request carried a bounded set of Kaikki senses with stable evidence
IDs, and the model cited the senses its Gloss used, or said the Gloss came from
the sentence alone (`context_only`). The Prepared deck sent up to
`DefaultMaxCandidateSenses` (8) senses for every German, Italian, Modern Greek
and French word.

When Study replaced the Prepared deck (ADR 0136, PR #2803), Study material was
prepared from the language, lemma, part of speech, target word and sentence
only. ADR 0136 retired 0079's deck-preparation clauses but never said whether
the evidence clause went with them; no one decided to drop it. Since then the
modern-language Gloss has never seen a dictionary sense. In Study the lookup
only feeds the Forms line.

It mattered for German Adjectival nouns (ADR 0172, #3572): the lookup now
resolves *Adlige* to the gender-neutral *Adliger* entry ("noble, aristocrat"),
but the Gloss could not benefit.

## Decision

1. **Modern-language Study material sends the dictionary's senses.** When
   Study material is prepared for German, Italian, Modern Greek or French, the
   contextual Gloss request carries the word's candidate senses with their
   evidence IDs. The rollout may go one language at a time.
2. **The senses come from the shared dictionary lookup.** It is the lookup the
   Forms line uses, with each language's rules (the Adjectival-noun entry of
   ADR 0172, French prepositional adverbs, Greek normalization), so the Gloss
   and the Forms line never disagree about which entry a word is. It applies to
   every part of speech, not only those with a Forms line. The request carries
   the lookup's candidate senses in dictionary order across every entry it
   returns, homographs included, capped at `DefaultMaxCandidateSenses`, as the
   Prepared deck did.
3. **The senses are evidence, not a requirement.** The model cites the senses
   its Gloss uses or answers `context_only`; both are valid Glosses. Cited IDs
   are validated as today. Nothing new is stored: Study material records no
   citations and no dictionary pin, so a rebuilt index invalidates nothing.
4. **A missing entry never blocks a word.** When the lemma has no entry, or no
   dictionary index is configured or available, the request goes out without
   senses, as before. The word is not held, delayed or omitted, unlike a
   source-evidence word (ADR 0138).
5. **No new provider assessment.** Kaikki senses are public lexical evidence,
   which ADR 0079 already allows in this request; they add no learner, Book or
   reading data. The modern contextual Gloss payload stays unassessed, as it
   always has been.
6. **Only material prepared from now on.** New words, Study material refreshes
   and re-introductions after a correction send senses. Ready material is not
   re-prepared: that would change Learned meanings the learner has studied.
7. **Review contexts are unchanged.** The modern Learned-meaning agreement
   request compares meanings as text and keeps its assessed payload without
   senses.

## Consequences

- *Adlige*, *Geistliche* and other German Adjectival nouns get Glosses grounded
  in the gender-neutral meaning once their material is prepared or refreshed.
- Every modern-language request with an entry grows by up to eight short
  public senses.
- A homograph whose fitting sense lies past the cap is glossed from the
  sentence (`context_only`), as a word with no entry is.
- Existing Glosses improve only as their material is refreshed or the word is
  re-introduced.
- The implementation includes a before/after spot check of Adjectival nouns,
  homographs and words with no entry; it is not a gate on this decision.

## Alternatives considered

- **Measure first.** A before/after study across a German sample before
  deciding. Rejected: the Prepared deck sent the senses for months, and the
  Adjectival nouns are a concrete case they fix.
- **Record citations and a dictionary pin**, as source-evidence material does.
  Rejected: modern Learned meanings are compared as text, so nothing would read
  them, and they would need a migration and go stale with each index rebuild.
- **Require a cited sense**, as the Evidence-assisted provider pass does.
  Rejected: a word missing from Kaikki would lose its material, against ADR
  0079.
- **Assess the payload per language.** Rejected: it would hold every modern
  word behind new records to send data ADR 0079 already allows.
- **Send senses to the Review-context agreement too.** Deferred: it compares
  meanings, not entries, and would need a new assessment.
