# ADR 0172: German Adjectival nouns are their own words

Status: **Accepted; lookup and forms line implemented by [#3572](https://github.com/justin-hayes/mouseion/issues/3572) ([#3575](https://github.com/justin-hayes/mouseion/issues/3575), [#3576](https://github.com/justin-hayes/mouseion/issues/3576)); collision recovery follows in [#3573](https://github.com/justin-hayes/mouseion/issues/3573)** · Date: 2026-12-09 · Author: Justin + OpenCode

Follows the analysis identity of
[ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md) and the
reviewed-table pattern of
[ADR 0113](0113-german-advmod-separable-verb-recovery.md). Keeps
[ADR 0081](0081-learner-owned-occurrence-lemma-corrections.md)'s and
[ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md)'s rule
that nothing proposes a learner's lemma in advance. Evidence:
[German adjectival-noun collisions](../evidence/german-adjectival-noun-collisions-2026-12-09.md).
It changes no Postgres schema and needs no migration.

## Context

An **Adjectival noun** is a German noun formed from an adjective that keeps
adjective endings: *der Reiche*, *ein Reicher*, *die Reichen* ("the rich").
Stanza handles one well and the dictionary handles it badly, and when its
spelling matches a real noun Stanza handles it badly too:

- **Collision.** When the adjective's stem is also a noun, Stanza gives the
  Adjectival noun that noun's lemma. In *Der ferne Spiegel*, `reich` `NOUN`
  holds 20 *the rich* tokens and 50 *empire* tokens; `arm` `NOUN` holds 60
  *the poor* and 27 *arm (body part)*. A Study card for *die Reichen* showed
  *das Reich*'s forms, and `arm` was in review as "poor person" while a third
  of its occurrences are arms.
- **No collision.** Otherwise Stanza gives every form the weak *-e* lemma
  (`adlige` for *Adlige*, *Adligen*, *Adliger*), which is the right identity.
- **Dictionary.** Kaikki splits each Adjectival noun into a masculine *-er*
  entry with the general meaning (*Reicher*: "rich person (male or of
  unspecified gender)") and a feminine *-e* entry ("female equivalent of
  Reicher"). A lookup of the *-e* lemma finds the feminine entry, so `adlige`
  gets "noblewoman", and the forms line built from either entry is wrong
  ("die Adlige, die Adlige"; "der Reicher, die Reiche").

## Decision

1. **Own identity.** An Adjectival noun is its own vocabulary identity
   (`NOUN`), separate from the adjective and from any noun spelled like it. It
   is not folded into the adjective: many have their own meaning (*der
   Geistliche*, "clergyman"; *der Abgeordnete*, "deputy"), and no source says
   which are transparent.
2. **Citation form.** The canonical lemma is the weak form, lower-cased:
   `reiche`, `arme`, `adlige`. That is what Stanza already produces without a
   collision, and Duden's citation form; *Reicher* would collide with the
   comparative *reicher* and rename existing identities.
3. **Lookup.** For a German `NOUN` whose *-e* entry is tagged `adjectival` and
   links to an *-er* entry — one of its adjectival senses' `form_of` names that
   entry, or its `forms` list it tagged `masculine`, both structured fields and
   never gloss text — the lookup uses the *-er* entry: its senses are the
   Meaning evidence and its gender is the word's. The female equivalent counts
   only when the linking *-e* entry is not tagged `rare` only, so the rare
   feminine *Beamte* links without one. A *-e* entry that does not link (*die
   Rechte*, "right hand or side") is used as it is. An *-er* entry with no
   linking *-e* entry gets a row under its lemma without the final *r*, unless
   that weak lemma has its own `adjectival` entry that does not link back
   (*Rechte*) or its own independent noun (*Taube*, "dove"; *Weise*, "way");
   those lemmas are looked up as today.
4. **Forms line.** An Adjectival noun's forms line is built from its lemma,
   not from Kaikki's article and plural fields: the weak singular with its
   article, the strong masculine after *ein*, and the weak plural, as in
   **"der/die Reiche, ein Reicher, die Reichen"**. "der/die" appears when
   Kaikki has the female equivalent, "der" alone when it does not (*der
   Beamte*, whose feminine is *Beamtin*).
5. **Collision recovery in the analysis.** The NLP producer's German
   normalization moves a token from a colliding noun's lemma to the Adjectival
   noun's lemma using a **reviewed table**, generated offline from Kaikki and
   checked by hand, as ADR 0113 does for separable verbs. A table row pairs a
   noun (*Reich*) with an Adjectival noun (*Reiche*) and carries the noun's
   gender and forms. A token moves only when its surface and preceding
   determiner rule out **every** reading as a form of the noun. The raw lemma
   is kept. The German normalization version moves on, so Books are offered an
   Analysis update (ADR 0107).
6. **Ambiguity stays with the analyzer.** A token the table cannot decide,
   such as the dative plural *den Armen* (the poor, or arms), keeps the
   analyzer's lemma; the learner corrects it with a Wrong-word report. No
   model or context rule decides identity at analysis time.
7. **Precision.** The table ships only with zero wrong moves on a hand-labelled
   sample; missed recoveries are acceptable.
8. **Existing Study progress is not moved.** After an Analysis update, a word
   whose introducing occurrence moved follows the existing path: it is
   re-introduced from another occurrence of its own identity with its progress
   kept, or withdrawn when none is left, and the Adjectival noun is planned as
   an ordinary New word. Progress still belongs to one vocabulary identity
   alone.
9. **German only.** Italian, French and Modern Greek Adjectival nouns (*i
   ricchi*, *les riches*, *οι πλούσιοι*) are out of scope until measured.

## Consequences

- *die Reichen* becomes a `reiche` card with "der/die Reiche, ein Reicher, die
  Reichen" and the meaning "rich person"; `reich` `NOUN` keeps only the empire.
- Decisions 3 and 4 fix the existing `adlige`, `geistliche`, `heilige` and
  `reisende` cards without reanalysis, and ship first.
- `arm`, in review as "poor person", is re-introduced as "arm" after the
  Analysis update, keeping a schedule earned under the other meaning; `arme`
  arrives as a New word. One review corrects the schedule if needed.
- Abstract neuter Adjectival nouns (*das Gute*) and feminine ones with their
  own meaning (*zur Rechten*) have no masculine *-er* entry; they are not in
  the first table, and they stay with the noun until a later table adds them.
- An Adjectival noun whose weak form is the colliding noun's own lemma (*der
  Weise*, "sage", against *die Weise*, "way": both `weise`) cannot be told
  apart by lemma; it is left out of the table rather than given a Lexical
  discriminator.
- Every new table row needs a code change and review.

## Alternatives considered

- **Fold Adjectival nouns into the adjective** (`die Reichen` counts toward
  `reich` `ADJ`). Rejected: lexicalized meanings such as *der Geistliche* would
  be taught as the adjective, and the existing `adlige` item would merge.
- **Cite the strong masculine (`reicher`).** Rejected: renames existing
  identities and collides with the comparative.
- **A general ending rule with no table.** Rejected: *Festen* and *Rechten* are
  real dative plurals of *Fest* and *Recht*.
- **Decide identity when Study reads it, in Go.** Rejected: an identity change
  made outside the analysis and outside a learner's correction is a machine
  verdict ADR 0081 rules out, and the Concordance and coverage would disagree
  with Study.
- **Let a model decide ambiguous tokens during analysis.** Rejected for the
  same reason, and because analysis must not need a model.
- **Move Study progress to the new identity during the update.** Rejected:
  progress would cross identities for the first time, to save one review.

## References

- [German adjectival-noun collisions, 2026-12-09](../evidence/german-adjectival-noun-collisions-2026-12-09.md)
- [ADR 0107: Analysis pipeline identity and learner-confirmed Analysis updates](0107-analysis-pipeline-identity-and-analysis-updates.md)
- [ADR 0113: Recover German separable verbs whose particle is parsed as an adverb](0113-german-advmod-separable-verb-recovery.md)
- [ADR 0135: Study reports](0135-study-reports.md)
