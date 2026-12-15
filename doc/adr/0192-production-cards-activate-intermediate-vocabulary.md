# ADR 0192: Production cards activate intermediate vocabulary

Status: **Accepted; implementation follows [#4092](https://github.com/justin-hayes/mouseion/issues/4092)** · Date: 2026-12-15 · Author: Justin + OpenCode

Specified in [#4092](https://github.com/justin-hayes/mouseion/issues/4092).
Amends [ADR 0166](0166-production-cards-in-keep-going.md) §1 and §4, and
measures frequency as [ADR 0160](0160-study-frequency-floor.md) does. The
stored shape is settled here, before any SQL is written
([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

## Context

Production cards are meant to make words available for use: having met a word
in reading, the learner should be able to produce it. Under ADR 0166 §4 any
Mature word can get a Production card, and Keep going ranks candidates by
reading weight. In practice that means many Production cards for
high-frequency words the learner already uses without effort, which wastes
time, and an occasional card for a rare literary word whose production is hard
and rarely worth it.

The learner has no say. They cannot ask for production practice on a word they
want to use, and they cannot stop practice on a word that is not worth
producing. ADR 0166 §1 also states the wrong purpose: it says production
practice exists to make recognition more durable, "not to teach writing or
speaking", while the learner's goal is to activate intermediate vocabulary.

ADR 0160 already gives every word in a covered language a language frequency,
worked out from current evidence, and nothing stores it on the word. The same
measure can say which Mature words are intermediate.

## Decision

1. **Purpose.** Production practice activates vocabulary: it makes Mature
   words of intermediate frequency available for the learner to use. This
   amends ADR 0166 §1. Got it still means the learner recalled the word in any
   form, and nothing is typed (ADR 0166 §3).

2. **The Production band.** A word is in the **Production band** when its
   language frequency (ADR 0160: the summed wordfreq evidence for its canonical
   lemma and its distinct Corpus forms) is at least `ProductionBandLow`
   (Zipf 3.5) and below `ProductionBandHigh` (Zipf 5.0). These are named
   domain constants and provisional starting values. A language without
   frequency data has no band.

3. **Which words practise production.** A word practises production when it
   meets ADR 0166 §4's conditions (Mature, a word not an Idiom, not held,
   withdrawn, re-introducing or Discarded) and either:
   - the learner's latest **Production choice** for it is *include*; or
   - it has no Production choice and is in the Production band.

   A word whose latest choice is *exclude* never practises production. This
   amends ADR 0166 §4.

4. **Production choices.** The learner sets a choice for a word's vocabulary
   identity in one study language:
   - **Practise producing** (*include*) is offered on the answer side of a
     word's recognition card (introduction or review) whenever the word does
     not practise production.
   - **Don't practise producing** (*exclude*) is offered on a Production card's
     answer side, and on the recognition card's answer side when the word
     practises production. It has an immediate undo, which restores the
     previous choice.
   - The latest choice wins. A choice changes no Study progress or Production
     progress: a word that stops practising keeps its Production progress, and
     its due Production reviews are not served while it is excluded.

5. **Stored shape.** One forward-only, additive table, with no backfill
   (ADR 0038, ADR 0070):
   - **`study_production_choice`**, owned by the learner, one row per word. It
     holds the word's identity keyed as Study progress keys it (language,
     canonical lemma, UPOS, lexical discriminator), `choice` checked to
     `include` or `exclude`, and `chosen_at`, `created_at`, `updated_at`.
   - It has a unique index on the owner and identity, modelled on
     `study_discard`.
   - Setting a choice upserts the row. Undo writes the previous choice back, or
     deletes the row when there was none.

6. **Unchanged.** The rest of ADR 0166 stands: the sentence choice, the
   separate memory, no claim of knowledge, and the evidence measures. Keep
   going's scoring and its 10 first attempts a day stay until the blended daily
   session replaces Keep going (the next spec,
   [#4093](https://github.com/justin-hayes/mouseion/issues/4093)).

## Consequences

- By default Production cards go to Mature words between Zipf 3.5 and 5.0:
  very common words the learner already produces and rare words seldom worth
  producing are left out.
- The learner can add any word, however rare or common, and an *include* set
  before the word is Mature takes effect once it is Mature.
- Latin and Ancient Greek have no frequency data, so their words practise
  production only when the learner adds them.
- A word's band standing follows the Corpus and any confirmed Lemma
  correction, as the frequency floor does; a word that leaves the band stops
  getting Production cards unless the learner added it.
- Production candidate assembly reads the candidates' Corpus forms, one
  batched read, as the frequency floor does.
- Recognition, coverage, the Study evidence page and Production progress are
  untouched by a choice.
- The migration adds one table and needs human review.
- Language frequency sums the lemma and its Corpus forms, so a word's value
  sits above any single surface form's Zipf. The band edges should be checked
  against real Study words in the first week and moved if the band holds mostly
  words the learner finds trivial or too rare; moving them is a one-line change.

## Alternatives considered

- **Keep every Mature word eligible and only rank by reading weight.**
  Rejected: it spends most production time on words the learner already uses.
- **A band with no learner override.** Rejected: the band is a provisional
  guess, and the learner knows which words they want to use.
- **Learner choice with no default band.** Rejected: production would start
  only after the learner had chosen word by word. Languages without frequency
  data get exactly that behaviour.
- **Store a band flag on the word.** Rejected: like the frequency floor, the
  band is worked out from current evidence, so it follows Lemma corrections and
  new Corpus forms.
- **Delete Production progress when a word is excluded.** Rejected: adding the
  word back should resume where it was.
- **Production choices for Idioms.** Rejected: Idioms get no Production card
  (ADR 0166 §3).

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
- [ADR 0160: Study frequency floor](0160-study-frequency-floor.md)
- [ADR 0166: Production cards in Keep going](0166-production-cards-in-keep-going.md) (§1 and §4 amended)
- [Study](../features/study.md)
