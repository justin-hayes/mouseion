# German separable-verb lemmatization

Status: Implemented · Date: 2026-09-12 · Updated: 2026-12-23

## Motivation

German separable verbs (trennbare Verben) surface in two forms: attached
(`aufgestanden`, `aufzustehen`) and separated (`ich stehe auf`), where the
particle moves to clause-final position. The Stanza German lemmatizer emits
only the base lemma for separated forms (`stehe` → `stehen`, particle `auf` as
its own token) — a known gap ([stanza#1549](https://github.com/stanfordnlp/stanza/issues/1549)).
Under [ADR 0005](../adr/0005-vocabulary-identity-normalization-ranking.md)
vocabulary identity is the canonical lemma, so the learning identity is wrong:
the learner studies *stehen* (to stand) instead of *aufstehen* (to get up).

Dependency parsing is now always-on ([ADR 0060](../adr/0060-persist-dependency-parses.md)),
which makes the separated particle identifiable: it is a `compound:prt`
dependent of the verb, and the full lemma is recoverable deterministically as
**particle lemma + verb lemma**. This is also a known fix for the Stanza gap.

A second, related defect: roughly a third of separable particles are tagged
`ADV`, which falls inside the content-word allowlist, so a particle such as
*auf* can surface as its own vocabulary candidate from a book full of
*steht auf*.

A third defect survives both rules: Stanza sometimes attaches the particle as
an ordinary adverb (`advmod`) rather than `compound:prt`. *Großmutter sieht im
Wohnzimmer fern ohne Bild und Ton.* is analysed as `sieht` → *sehen* plus
`fern` → *fern* (`ADV`, `advmod`, head `sieht`), so the learner gets a *sehen*
card whose sentence means "watches television". The dependency relation alone
cannot separate such a particle from a true adverb such as *fern* meaning
"far" (*Das Dorf liegt fern der Stadt.*).

## Goal

In the NLP producer, separable particles are reattached to German verb lemmas so
the canonical lemma of a separated form is the full lexeme (`aufstehen`), while
the raw lemma stays the analyzer's base form (`stehen`). Separable particles are
also excluded from content-word candidates. Unit and end-to-end fixtures cover
the reattachment and exclusion rules. A committed real-corpus report records
the observed reattachments and spot-check rows in
[`doc/evidence/german-separable-verb-precision.md`](../evidence/german-separable-verb-precision.md).

## Scope

- German (`de`) only, first pass.
- Rule: a verb token with a `compound:prt` dependent whose particle surface is
  in the curated separable-prefix set gets `canonical_lemma` =
  particle lemma + verb lemma, normalized by the existing German post-1996
  profile; the profile version bumps.
- ADVMod recovery: a clause-final `ADV`/`advmod` dependent is reattached only
  when the pair of particle surface and base verb lemma appears in an explicit,
  reviewed evidence table (for example the dictionary headword *fernsehen*).
  The table, not the dependency relation, is the guard.
- `raw_lemma` is untouched.
- Selection excludes tokens whose dependency relation is `compound:prt`, and a
  recovered `advmod` particle is treated as one of those components.
- Validation: unit fixtures (attached, separated, multiple particles,
  false-positive traps, `advmod` recovery and its negative cases), an
  end-to-end analysis test, and a real-corpus precision measurement.

## Non-goals

- Italian pronominal verbs (`alzarsi`) — future; the clitic signal is weaker
  and UD lemma policy keeps the clitic out of the verb lemma.
- German inherently reflexive verbs (`sich erholen`) — future; whether `sich`
  is part of the learner's lemma is a separate decision.
- Light-verb constructions (`Rad fahren`) — not reliably detectable from
  dependency structure alone.
- Lexicon-based validation — no external lexicon (ADR 0018).
- Changing the raw analyzer lemma.
- Reworking learner-facing surfaces: this producer change only fixes
  `canonical_lemma` and candidate exclusion. Card presentation of the full
  lemma (bolding every component) is defined by
  [ADR 0067](../adr/0067-recognition-card-morphology-presentation.md).

## Requirements

### Rule

For each sentence, for each verb token `V`, consider its children `D` with
dependency relation `compound:prt` and surface in the curated prefix set. If
any, `canonical_lemma(V)` becomes the normalized concatenation of the particle
lemma(s) and the verb lemma. Multiple particles concatenate in surface order.
If the particle's surface is not in the prefix set, no reattachment — the
deprel alone is not sufficient.

The correction runs on whole sentences in the producer; sentences never span
analysis chunks, so the `compound:prt` context is always intact.

### Guard: curated prefix set

A closed-class list of German separable prefixes (for example `ab`, `an`,
`auf`, `aus`, `bei`, `ein`, `mit`, `nach`, `vor`, `zu`, `weg`, `her`, `hin`,
`durch`, `um`, `über`, `unter`, `los`, `fest`, `zurück`, `zusammen`,
`weiter`, ...). It lives beside the German normalization table in the NLP
producer and is the guard against free-adverb and prepositional homographs.

*umhin* (*Die Kirche kam nicht umhin, …*, *Ich kann nicht umhin, …*) is in
the set: Stanza tags it `ADV`/`compound:prt`, so *kommen* and *können* become
*umhinkommen* and *umhinkönnen*. Where Stanza tags it `advmod` instead, the
reviewed evidence table below holds the same two pairs. The German
normalization version moved from 12 to 13, so Books analysed earlier are
offered an Analysis update where eligible (ADR 0107); an update can end a Study report
(ADR 0135). A past-tense *konnte … nicht umhin* that Stanza tags `AUX` is
not reattached.

A particle that precedes its head verb with a conjunction, subordinator or
punctuation between them (*… König durch und rief*) belongs to an earlier verb
and is not reattached (ADR 0182, #3709). The German normalization version
moved from 14 to 15 for this.

A particle that closes a circumposition (*von … her*, *aus … heraus*,
*über … hinweg*) and a predicative adjective after *haben*, *sein*, *werden*
or *bleiben* are not reattached (ADR 0183, #3707). The German normalization
version moved from 15 to 16 for this.

The set also holds `heran`, `hervor`, `herbei`, `herüber`, `hinüber`, `umher`,
`dar`, `statt`, `teil` and `wider`: *herantreten*, *hervortreten*,
*herbeieilen*, *herüberkommen*, *hinüberblicken*, *umherreisen*, *darstellen*,
*stattfinden*, *teilnehmen* and *widerspiegeln* reattach when Stanza tags the
particle `compound:prt` (`statt` is tagged `ADP`, the rest `ADV`). A
prepositional or adverbial homograph such as *statt eines Autos*, *statt zu
arbeiten* or *wider besseres Wissen* keeps the base verb. The German
normalization version moved from 16 to 17, so Books analysed earlier are
offered an Analysis update where eligible (ADR 0107); an update can end an
open Study report (ADR 0135).

### ADVMod recovery

When Stanza tags a separated particle as an adverb, the verb token keeps the
base lemma unless the particle is known evidence for a separable verb. The
recovery requires all of:

- the particle is `ADV` with dependency `advmod` and its head is the verb,
- it follows the verb and has no dependents of its own (the particle's
  clause-final position; material in the Nachfeld may still follow it),
- the pair (particle surface, base verb canonical lemma) is in the reviewed
  evidence table, which names the combined lemma.

The producer keeps the analyzer's `advmod` relation in its artifact so the
precision measurement can count the recovery. The Go analyzer boundary
normalizes a recovered particle to `compound:prt`, exactly like a particle
Stanza tagged itself, so selection, lemma review, and card presentation treat
it as a component of the verb's full lemma: it neither becomes its own
vocabulary candidate nor disappears from the bolded target (ADR 0067). A true
adverb of the base verb, or a particle-homograph adverb whose verb is not in
the table, keeps the base verb lemma. The precision measurement counts each
recovery separately from the existing `compound:prt` observations.

### Normalization

Reattachment happens as part of `canonical_lemma` derivation; the result passes
through the existing German post-1996 profile (lowercase, explicit historical
equivalences). The German normalization profile version bumps so the stored
profile field distinguishes the rule set. Only new analyses are affected
(environments are recreated from the current baseline rather than upgrading
prior analysis data).

### Selection

A token whose dependency relation is `compound:prt` is never a content-word
candidate: a separable particle is a component of the verb's full lemma, not
its own word.

### Validation

- **Fixtures**: sentences covering attached forms (`aufgestanden`), separated
  forms (`ich stehe auf`), multiple particles, and false-positive traps
  (`Die Tür ist auf` — predicative; `auf dem Berg` — prepositional; `nach wie
  vor` — fixed phrase). Assert the persisted `canonical_lemma`.
- **ADVMod fixtures**: *sieht … fern* recovers *fernsehen*; *Das Dorf liegt
  fern der Stadt.*, pre-verbal *fern*, and particle-homograph adverbs such as
  *fest* and *weg* keep the base verb lemma. Card bolding covers the recovered
  particle as a second target span.
- **End-to-end analysis test**: a completed analysis persists the full lexeme
  as `canonical_lemma` with `raw_lemma` unchanged.

## Acceptance criteria

- [x] A separated form persists `canonical_lemma` = full lexeme (`aufstehen`)
      with `raw_lemma` = base (`stehen`)
- [x] Attached forms are unchanged (already the full lexeme)
- [x] False-positive traps do not reattach (surface not in the prefix set, or
      deprel not `compound:prt`)
- [x] Separable particles are excluded from content-word candidates
- [x] The German normalization profile version reflects the change; only new
      analyses are affected
- [x] The precision evidence report records the reattachment count and
      spot-check rows for false-positive review
- [x] An `advmod` particle with reviewed evidence recovers the full lexeme, is
      excluded from candidates, and is bolded on the card
- [x] True adverbial uses and particle-homograph adverbs keep the base verb
      lemma
- [x] The precision evidence report counts `advmod` recoveries alongside the
      skipped-particle observations
- [x] Existing analyses change only when re-analysed; no backfill is part of
      the change

## References

- [ADR 0061: German separable-verb lemmatization from dependency data](../adr/0061-german-separable-verb-lemmatization.md)
- [ADR 0113: Recover German separable verbs whose particle is parsed as an adverb](../adr/0113-german-advmod-separable-verb-recovery.md)
- [ADR 0182: A German particle before its verb across a conjunction is not reattached](../adr/0182-german-particle-before-its-verb-across-a-conjunction-is-not-reattached.md)
- [ADR 0183: Guard German separable-verb reattachment against circumpositions and predicative adjectives](../adr/0183-german-separable-verb-reattachment-guards.md)
- [ADR 0060: Persist dependency parses in the normalized corpus](../adr/0060-persist-dependency-parses.md)
- [ADR 0005: Vocabulary identity, normalization, and initial ranking defaults](../adr/0005-vocabulary-identity-normalization-ranking.md)
- [Dependency Parse Foundation](dependency-parse-foundation.md)
- Stanza issue [#1549](https://github.com/stanfordnlp/stanza/issues/1549);
  UD [compound:prt](https://universaldependencies.org/u/dep/compound-prt.html)
