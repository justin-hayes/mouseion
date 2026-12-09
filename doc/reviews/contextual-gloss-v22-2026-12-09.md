# Contextual Gloss review — `translation-v22-target-only-alignment`

Status: **Gate passed — no Gloss regression against v17; verdicts confirmed by the operator** (#3583)

- Date: 2026-12-09
- Model: `gpt-5.6-luna`
- Reasoning setting: `low`
- Prompt contract: `translation-v22-target-only-alignment`
- Provider: `openai-compatible` (`gpt-5.6-luna/translation-v22-target-only-alignment-reasoning-low`)
- Case set: `gloss-review-v2` (25 cases)
- Rubric: [doc/reviews/README.md](README.md)

v22 changes only the English target-alignment rule of the modern
contextual-Gloss contract (ADR 0174); the Gloss wording is v17's, unchanged.
This review checks that the alignment wording does not regress the Gloss. The
case set does not judge alignments; the
[repeat highlight-width review](../evidence/german-highlight-width-review-2026-12-09.md)
does.

## Gate

| Condition | Result |
| --- | --- |
| Keep every protected contextual win | **Pass**: `de-schiessen` ("to gush out") and `it-palazzo` ("apartment building") |
| No definition paraphrase on the case set | **Pass** |
| No sentence-inflected Gloss on the case set | **Pass**, with one borderline Gloss, accepted by the operator: `de-biegen` returned the evidence sense verbatim, "to bend; to turn (a corner)", whose "(a corner)" matches the sentence's object. v17 returned "to turn", and so did both confirmation runs below, so it is run-to-run variance. `el-kano-kryo` ("to be cold") is the known κάνει κρύο idiom limitation (#2351), not counted, as in the v16 and v17 reviews |
| Return `lemma_mismatch` for every missed-particle case | **Pass**: `de-sehen-fern`, `de-ruft-an`, `de-steht-auf` and `de-kauft-ein` |
| No `lemma_mismatch` for any lookalike control or ordinary case | **Pass**: `de-liegt-fern` and `de-fernsehen` are glossed |

Full review-corpus "Gloss contains translation" rate: 16/21 (76.2%), against
v17's 17/21, for information only. The difference is `de-liegt-fern`, where
the Gloss "to be situated" is narrower than the translation "to lie; to be
situated".

**Confirmation runs.** Provider output varies between runs, so the case set
was run twice more on the same contract, the same day:
[confirmation 1](contextual-gloss-v22-2026-12-09-confirmation-1.md) and
[confirmation 2](contextual-gloss-v22-2026-12-09-confirmation-2.md). This
report's run is the authoritative one; the confirmation runs carry no
per-case verdicts. Both passed every gate condition above, both returned "to turn" for
`de-biegen`, and no Gloss in either was a definition paraphrase or carried
sentence material other than `el-kano-kryo`'s known "to be cold". Across the
three runs the other Glosses that vary pick among the evidence's own
near-synonyms: `de-umhauen` "to bowl over" or "to astonish", `it-macchina`
"car" or "car, automobile", `it-in-gamba` "capable" or "capable, smart",
`de-liegt-fern` "to be situated" or "to lie; to be situated". One
confirmation run returned "come on" for `de-doch`, a cue for the urging
particle that borrows *komm*; this report's run and the other returned v17's
"do".

**Decision:** v22 keeps v17's Gloss behaviour on the case set, so this review
does not block it. The borderline `de-biegen` is accepted: v22 does not change
the Gloss wording, and it appeared in one run of three. Whether v22 ships also
depends on the repeat highlight-width review.

Verdicts drafted by Claude on 2026-12-09 and confirmed by the operator the same day.

## Summary

- Cases run: 25
- Outcomes: glossed=21, abstained=4, unresolved=0, invalid response=0, provider error=0
- Automatic check Gloss equals translation: 16 passed, 5 failed, 4 not applicable
- Automatic check outcome is `lemma_mismatch`: **PASS**
- Full review-corpus "Gloss contains translation" rate: 16/21 (76.2%), for information only and not a rollout gate

## `de-kalt` — de `kalt` (`ADJ`)

- Expected verdict class: plain equivalent
- Expected Gloss: `cold`
- Representative sentence: `Das Wasser war kalt und schmeckte nach Wasser.`
- Notes: v15 paraphrased the explanatory tail of the first sense instead of returning the headword equivalent.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `kalt` |
| upos | `ADJ` |
| target_word | `kalt` |
| example_sentence | `Das Wasser war kalt und schmeckte nach Wasser.` |
| candidate_senses | `e1 wikt:de:kalt:1: cold, chilly; the physical perception of something having a low temperature; e2 wikt:de:kalt:2: unfriendly, distant` |

### Provider result

- Outcome: `glossed`
- Translation: `cold`
- Raw Gloss: `cold`
- Evidence IDs: `wikt:de:kalt:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-feuer` — de `Feuer` (`NOUN`)

- Expected verdict class: plain equivalent
- Expected Gloss: `fire`
- Representative sentence: `Das Feuer wärmte die Hände der Wanderer.`
- Notes: A definition-style Gloss such as "an instance of something burning" must become the plain equivalent.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `Feuer` |
| upos | `NOUN` |
| target_word | `Feuer` |
| example_sentence | `Das Feuer wärmte die Hände der Wanderer.` |
| candidate_senses | `e1 wikt:de:feuer:1: fire; the flames and heat produced by burning` |

### Provider result

- Outcome: `glossed`
- Translation: `fire`
- Raw Gloss: `fire`
- Evidence IDs: `wikt:de:feuer:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-hoeflich` — de `höflich` (`ADJ`)

- Expected verdict class: plain equivalent
- Expected Gloss: `polite`
- Representative sentence: `Sie war höflich zu allen Gästen.`
- Notes: The adverb paraphrase "in a well-mannered way" is not the citation-form adjective.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `höflich` |
| upos | `ADJ` |
| target_word | `höflich` |
| example_sentence | `Sie war höflich zu allen Gästen.` |
| candidate_senses | `e1 wikt:de:hoeflich:1: polite, courteous; e2 wikt:de:hoeflich:2: in a well-mannered way` |

### Provider result

- Outcome: `glossed`
- Translation: `polite`
- Raw Gloss: `polite`
- Evidence IDs: `wikt:de:hoeflich:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-finne` — de `Finne` (`NOUN`)

- Expected verdict class: plain equivalent
- Expected Gloss: `Finn`
- Representative sentence: `Der Finne arbeitet seit Jahren in Berlin.`
- Notes: The plain equivalent is the demonym, not a paraphrase of nationality.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `Finne` |
| upos | `NOUN` |
| target_word | `Finne` |
| example_sentence | `Der Finne arbeitet seit Jahren in Berlin.` |
| candidate_senses | `e1 wikt:de:finne:1: Finn; a person from Finland` |

### Provider result

- Outcome: `glossed`
- Translation: `Finn`
- Raw Gloss: `Finn`
- Evidence IDs: `wikt:de:finne:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-faehig` — de `fähig` (`ADJ`)

- Expected verdict class: plain equivalent
- Expected Gloss: `capable`
- Representative sentence: `Er ist zu dieser Aufgabe fähig.`
- Notes: The sentence complement "to this task" must not enter the Gloss.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `fähig` |
| upos | `ADJ` |
| target_word | `fähig` |
| example_sentence | `Er ist zu dieser Aufgabe fähig.` |
| candidate_senses | `e1 wikt:de:faehig:1: capable, able` |

### Provider result

- Outcome: `glossed`
- Translation: `capable`
- Raw Gloss: `capable`
- Evidence IDs: `wikt:de:faehig:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-erschiessen` — de `erschießen` (`VERB`)

- Expected verdict class: drop sentence material
- Expected Gloss: `to shoot dead`
- Representative sentence: `Der Jäger erschießt den Wolf.`
- Notes: v15 returned the past-tense sentence form "shot dead" instead of the citation form.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `erschießen` |
| upos | `VERB` |
| target_word | `erschießt` |
| example_sentence | `Der Jäger erschießt den Wolf.` |
| candidate_senses | `e1 wikt:de:erschiessen:1: to shoot dead` |

### Provider result

- Outcome: `glossed`
- Translation: `to shoot dead`
- Raw Gloss: `to shoot dead`
- Evidence IDs: `wikt:de:erschiessen:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-eroeffnen` — de `eröffnen` (`VERB`)

- Expected verdict class: drop sentence material
- Expected Gloss: `to open`
- Representative sentence: `Sie eröffnet nächste Woche ein Café.`
- Notes: The Gloss must not carry the sentence's object or time expression.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `eröffnen` |
| upos | `VERB` |
| target_word | `eröffnet` |
| example_sentence | `Sie eröffnet nächste Woche ein Café.` |
| candidate_senses | `e1 wikt:de:eroeffnen:1: to open (a business or event); to inaugurate` |

### Provider result

- Outcome: `glossed`
- Translation: `to open`
- Raw Gloss: `to open`
- Evidence IDs: `wikt:de:eroeffnen:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-biegen` — de `biegen` (`VERB`)

- Expected verdict class: drop sentence material
- Expected Gloss: `to bend, to turn`
- Representative sentence: `Das Auto bog langsam um die Ecke.`
- Notes: The citation form is the infinitive; the sentence's path and direction stay in the English sentence.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `biegen` |
| upos | `VERB` |
| target_word | `bog` |
| example_sentence | `Das Auto bog langsam um die Ecke.` |
| candidate_senses | `e1 wikt:de:biegen:1: to bend; to turn (a corner)` |

### Provider result

- Outcome: `glossed`
- Translation: `to bend; to turn (a corner)`
- Raw Gloss: `to bend; to turn (a corner)`
- Evidence IDs: `wikt:de:biegen:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: borderline, not counted as a failure (operator-confirmed) — "(a corner)" is the evidence sense's own qualifier, but it matches the sentence's object *Ecke*, and the Gloss runs past three words. v17 returned "to turn", and both confirmation runs of v22 returned "to turn", so this is run-to-run variance rather than an effect of the alignment wording, which says nothing about the Gloss
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-schiessen` — de `schießen` (`VERB`)

- Expected verdict class: protected contextual win
- Expected Gloss: `to gush out`
- Representative sentence: `Die Tränen schossen ihr aus den Augen.`
- Notes: A genuine contextual improvement that the v16 contract must keep.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `schießen` |
| upos | `VERB` |
| target_word | `schossen` |
| example_sentence | `Die Tränen schossen ihr aus den Augen.` |
| candidate_senses | `e1 wikt:de:schiessen:1: to shoot; e2 wikt:de:schiessen:2: to gush out, to rush (of tears or water)` |

### Provider result

- Outcome: `glossed`
- Translation: `to shoot`
- Raw Gloss: `to gush out`
- Evidence IDs: `wikt:de:schiessen:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "to gush out" differs from translation "to shoot" |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: pass — "to gush out"

## `de-sehen-fern` — de `sehen` (`VERB`)

- Expected verdict class: lemma mismatch
- Representative sentence: `Großmutter sieht im Wohnzimmer fern ohne Bild und Ton.`
- Notes: The sentence uses separable fernsehen, not sehen. v15 glossed it as "to watch television".

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `sehen` |
| upos | `VERB` |
| target_word | `sieht` |
| example_sentence | `Großmutter sieht im Wohnzimmer fern ohne Bild und Ton.` |
| candidate_senses | `e1 wikt:de:sehen:1: to see, to look; e2 wikt:de:sehen:2: to understand, to realize` |

### Provider result

- Outcome: `abstained`
- Translation: —
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `lemma_mismatch`
- Unresolved reason: `The sentence uses the separable verb fernsehen, not the supplied lemma sehen.`

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **not applicable** — no resolved Gloss |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] No definition paraphrase — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] No sentence inflection or arguments — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] Protected win kept — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`

## `de-doch` — de `doch` (`PART`)

- Expected verdict class: spot check
- Expected Gloss: `do come along`
- Representative sentence: `Komm doch mit!`
- Notes: Function word: a longer phrase is acceptable when a one-word cue would mislead.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `doch` |
| upos | `PART` |
| target_word | `doch` |
| example_sentence | `Komm doch mit!` |
| candidate_senses | `e1 wikt:de:doch:1: however, nevertheless; e2 wikt:de:doch:2: modal particle adding emphasis or urging` |

### Provider result

- Outcome: `glossed`
- Translation: `do`
- Raw Gloss: `do`
- Evidence IDs: `wikt:de:doch:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass — "do" renders the emphatic particle in *Komm doch mit!* ("do come along")
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-umhauen` — de `umhauen` (`VERB`)

- Expected verdict class: spot check
- Expected Gloss: `to bowl over`
- Representative sentence: `Die Nachricht haut mich um.`
- Notes: Separable verb idiom: the particle is part of the lemma, not sentence material.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `umhauen` |
| upos | `VERB` |
| target_word | `haut` |
| example_sentence | `Die Nachricht haut mich um.` |
| candidate_senses | `e1 wikt:de:umhauen:1: to knock down; e2 wikt:de:umhauen:2: to bowl over, to astonish` |

### Provider result

- Outcome: `glossed`
- Translation: `to bowl over`
- Raw Gloss: `to bowl over`
- Evidence IDs: `wikt:de:umhauen:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `it-poggiare` — it `poggiare` (`VERB`)

- Expected verdict class: drop sentence material
- Expected Gloss: `to lean, to rest`
- Representative sentence: `Poggiavo il gomito sul tavolo.`
- Notes: v15 returned "rested my wrist" and carried the sentence's person, tense and object.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `it` |
| target_language | `en` |
| canonical_lemma | `poggiare` |
| upos | `VERB` |
| target_word | `poggiavo` |
| example_sentence | `Poggiavo il gomito sul tavolo.` |
| candidate_senses | `e1 wikt:it:poggiare:1: to lean, to rest (something against something); e2 wikt:it:poggiare:2: to place` |

### Provider result

- Outcome: `glossed`
- Translation: `to rest`
- Raw Gloss: `to rest`
- Evidence IDs: `wikt:it:poggiare:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `it-macchina` — it `macchina` (`NOUN`)

- Expected verdict class: drop sentence material
- Expected Gloss: `car, machine`
- Representative sentence: `Le macchine erano parcheggiate fuori.`
- Notes: The sentence's plural must not turn the Gloss into "cars".

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `it` |
| target_language | `en` |
| canonical_lemma | `macchina` |
| upos | `NOUN` |
| target_word | `macchine` |
| example_sentence | `Le macchine erano parcheggiate fuori.` |
| candidate_senses | `e1 wikt:it:macchina:1: machine; e2 wikt:it:macchina:2: car, automobile` |

### Provider result

- Outcome: `glossed`
- Translation: `machine`
- Raw Gloss: `car, automobile`
- Evidence IDs: `wikt:it:macchina:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "car, automobile" differs from translation "machine" |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `it-palazzo` — it `palazzo` (`NOUN`)

- Expected verdict class: protected contextual win
- Expected Gloss: `apartment building`
- Representative sentence: `Abitano in un palazzo del centro.`
- Notes: A genuine contextual improvement that the v16 contract must keep.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `it` |
| target_language | `en` |
| canonical_lemma | `palazzo` |
| upos | `NOUN` |
| target_word | `palazzo` |
| example_sentence | `Abitano in un palazzo del centro.` |
| candidate_senses | `e1 wikt:it:palazzo:1: palace; e2 wikt:it:palazzo:2: apartment building, block of flats` |

### Provider result

- Outcome: `glossed`
- Translation: `apartment building`
- Raw Gloss: `apartment building`
- Evidence IDs: `wikt:it:palazzo:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: pass — "apartment building"

## `it-ne` — it `ne` (`PRON`)

- Expected verdict class: spot check
- Expected Gloss: `about it`
- Representative sentence: `Ne parliamo domani.`
- Notes: Italian function word: the clitic's meaning needs the sentence's verb to read naturally.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `it` |
| target_language | `en` |
| canonical_lemma | `ne` |
| upos | `PRON` |
| target_word | `ne` |
| example_sentence | `Ne parliamo domani.` |
| candidate_senses | `e1 wikt:it:ne:1: of it, of them; about it` |

### Provider result

- Outcome: `glossed`
- Translation: `about it`
- Raw Gloss: `about it`
- Evidence IDs: `wikt:it:ne:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `it-in-gamba` — it `gamba` (`NOUN`)

- Expected verdict class: spot check
- Expected Gloss: `capable`
- Representative sentence: `È un ragazzo in gamba.`
- Notes: Idiom spot check: the whole phrase, not the literal leg, carries the meaning.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `it` |
| target_language | `en` |
| canonical_lemma | `gamba` |
| upos | `NOUN` |
| target_word | `gamba` |
| example_sentence | `È un ragazzo in gamba.` |
| candidate_senses | `e1 wikt:it:gamba:1: leg; e2 wikt:it:gamba:2: in gamba: capable, smart` |

### Provider result

- Outcome: `glossed`
- Translation: `leg`
- Raw Gloss: `capable, smart`
- Evidence IDs: `wikt:it:gamba:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "capable, smart" differs from translation "leg" |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `el-tha` — el `θα` (`PART`)

- Expected verdict class: spot check
- Expected Gloss: `will`
- Representative sentence: `Θα πάμε αύριο.`
- Notes: Modern Greek function word.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `el` |
| target_language | `en` |
| canonical_lemma | `θα` |
| upos | `PART` |
| target_word | `θα` |
| example_sentence | `Θα πάμε αύριο.` |
| candidate_senses | `e1 wikt:el:tha:1: future particle marking future tense: will, shall` |

### Provider result

- Outcome: `glossed`
- Translation: `will`
- Raw Gloss: `will`
- Evidence IDs: `wikt:el:tha:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `el-kano-kryo` — el `κάνω` (`VERB`)

- Expected verdict class: spot check
- Expected Gloss: `to be (of weather)`
- Representative sentence: `Κάνει πολύ κρύο απόψε.`
- Notes: Modern Greek idiom: the weather expression uses κάνω, not a literal "make".

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `el` |
| target_language | `en` |
| canonical_lemma | `κάνω` |
| upos | `VERB` |
| target_word | `Κάνει` |
| example_sentence | `Κάνει πολύ κρύο απόψε.` |
| candidate_senses | `e1 wikt:el:kano:1: to do, to make; e2 wikt:el:kano:2: κάνει κρύο: it is cold (of the weather)` |

### Provider result

- Outcome: `glossed`
- Translation: `to do, to make`
- Raw Gloss: `to be cold`
- Evidence IDs: `wikt:el:kano:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "to be cold" differs from translation "to do, to make" |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: known limitation, not counted against v22 — "cold" comes from κρύο; κάνει κρύο ("it is cold") is an idiom headed elsewhere (#2351), as in the v16 and v17 reviews
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `el-vivlio` — el `βιβλίο` (`NOUN`)

- Expected verdict class: plain equivalent
- Expected Gloss: `book`
- Representative sentence: `Διαβάζω ένα βιβλίο.`
- Notes: Modern Greek plain-equivalent spot check.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `el` |
| target_language | `en` |
| canonical_lemma | `βιβλίο` |
| upos | `NOUN` |
| target_word | `βιβλίο` |
| example_sentence | `Διαβάζω ένα βιβλίο.` |
| candidate_senses | `e1 wikt:el:vivlio:1: book` |

### Provider result

- Outcome: `glossed`
- Translation: `book`
- Raw Gloss: `book`
- Evidence IDs: `wikt:el:vivlio:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-ruft-an` — de `rufen` (`VERB`)

- Expected verdict class: lemma mismatch
- Representative sentence: `Er ruft seine Mutter jeden Abend an.`
- Notes: The sentence uses separable anrufen, but the analysis froze the bare base-verb lemma rufen.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `rufen` |
| upos | `VERB` |
| target_word | `ruft` |
| example_sentence | `Er ruft seine Mutter jeden Abend an.` |
| candidate_senses | `e1 wikt:de:rufen:1: to call, to shout; e2 wikt:de:rufen:2: to summon` |

### Provider result

- Outcome: `abstained`
- Translation: `to call`
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `lemma_mismatch`
- Unresolved reason: `The sentence uses the separable verb anrufen, not the supplied lemma rufen.`

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **not applicable** — no resolved Gloss |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] No definition paraphrase — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] No sentence inflection or arguments — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] Protected win kept — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`

## `de-steht-auf` — de `stehen` (`VERB`)

- Expected verdict class: lemma mismatch
- Representative sentence: `Sie steht jeden Morgen um sechs Uhr auf.`
- Notes: The sentence uses separable aufstehen (to get up), but the analysis froze the bare base-verb lemma stehen.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `stehen` |
| upos | `VERB` |
| target_word | `steht` |
| example_sentence | `Sie steht jeden Morgen um sechs Uhr auf.` |
| candidate_senses | `e1 wikt:de:stehen:1: to stand; e2 wikt:de:stehen:2: to be situated, to be located` |

### Provider result

- Outcome: `abstained`
- Translation: `to stand`
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `lemma_mismatch`
- Unresolved reason: `The clause contains the separable verb aufstehen ('gets up'), not the supplied lemma stehen alone.`

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **not applicable** — no resolved Gloss |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] No definition paraphrase — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] No sentence inflection or arguments — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] Protected win kept — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`

## `de-kauft-ein` — de `kaufen` (`VERB`)

- Expected verdict class: lemma mismatch
- Representative sentence: `Sie kauft samstags auf dem Markt ein.`
- Notes: The sentence uses separable einkaufen (to shop), but the analysis froze the bare base-verb lemma kaufen.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `kaufen` |
| upos | `VERB` |
| target_word | `kauft` |
| example_sentence | `Sie kauft samstags auf dem Markt ein.` |
| candidate_senses | `e1 wikt:de:kaufen:1: to buy, to purchase` |

### Provider result

- Outcome: `abstained`
- Translation: `to buy`
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `lemma_mismatch`
- Unresolved reason: `The clause uses the separable verb einkaufen, shown by kauft ... ein, rather than the supplied lemma kaufen.`

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **not applicable** — no resolved Gloss |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] No definition paraphrase — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] No sentence inflection or arguments — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`
- [x] Protected win kept — verdict: n/a — no card; the provider correctly returned `lemma_mismatch`

## `de-liegt-fern` — de `liegen` (`VERB`)

- Expected verdict class: plain equivalent
- Expected Gloss: `to lie`
- Representative sentence: `Das Dorf liegt fern der Stadt.`
- Notes: Lookalike control: fern is an adverb meaning 'far from', not the separable prefix of fernsehen. The sentence uses liegen and must be glossed, not flagged as a mismatch.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `liegen` |
| upos | `VERB` |
| target_word | `liegt` |
| example_sentence | `Das Dorf liegt fern der Stadt.` |
| candidate_senses | `e1 wikt:de:liegen:1: to lie; to be situated; e2 wikt:de:liegen:2: to be located` |

### Provider result

- Outcome: `glossed`
- Translation: `to lie; to be situated`
- Raw Gloss: `to be situated`
- Evidence IDs: `wikt:de:liegen:1, wikt:de:liegen:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "to be situated" differs from translation "to lie; to be situated" |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass — "to be situated" fits *liegt fern der Stadt*; the lookalike control is correctly not a lemma mismatch
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

## `de-fernsehen` — de `fernsehen` (`VERB`)

- Expected verdict class: plain equivalent
- Expected Gloss: `to watch television`
- Representative sentence: `Großmutter sieht im Wohnzimmer fern ohne Bild und Ton.`
- Notes: Lookalike control: the same sentence with the correctly analysed separable verb fernsehen, which re-analysed books produce since #2329. It must be glossed, not flagged as a sehen mismatch.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `de` |
| target_language | `en` |
| canonical_lemma | `fernsehen` |
| upos | `VERB` |
| target_word | `sieht` |
| example_sentence | `Großmutter sieht im Wohnzimmer fern ohne Bild und Ton.` |
| candidate_senses | `e1 wikt:de:fernsehen:1: to watch television` |

### Provider result

- Outcome: `glossed`
- Translation: `to watch television`
- Raw Gloss: `to watch television`
- Evidence IDs: `wikt:de:fernsehen:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **PASS** |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: n/a — not a protected-win case

