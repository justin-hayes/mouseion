# Contextual Gloss review — `translation-v22-target-only-alignment`

Status: **French baseline (#3912); verdicts drafted, awaiting operator confirmation**

- Date: 2026-12-13
- Model: `gpt-5.6-luna`
- Reasoning setting: `low`
- Prompt contract: `translation-v22-target-only-alignment`
- Provider: `openai-compatible` (`gpt-5.6-luna/translation-v22-target-only-alignment-reasoning-low`)
- Case set: `gloss-review-v3` (34 cases)
- Rubric: [doc/reviews/README.md](README.md)

This is the first Gloss review of French (#3912, spec #3898). It runs
`gloss-review-v3`, which adds nine French cases to the v2 set, on the same
contract as the [v22 run of record](contextual-gloss-v22-2026-12-09.md). The
command runs the whole case set; the French cases are the measurement, and the
other 25 check that nothing else moved.

## French result

**French Gloss precision on the case set: 9/9.** Every French case returned its
expected Gloss, and all nine are protected contextual wins:

| Case | Sense the sentence needs | Gloss |
| --- | --- | --- |
| `fr-se-douter` | pronominal *se douter* | "to suspect" |
| `fr-s-apercevoir` | pronominal *s'apercevoir* | "to realize" |
| `fr-s-attendre` | pronominal *s'attendre à* | "to expect" |
| `fr-livre-feminine` / `fr-livre-masculine` | *une livre* / *un livre* | "pound" / "book" |
| `fr-tour-feminine` / `fr-tour-masculine` | *la tour* / *le tour* | "tower" / "trick" |
| `fr-mode-feminine` / `fr-mode-masculine` | *la mode* / *le mode* | "fashion" / "method" |

The two "Gloss equals translation" failures among them (`fr-se-douter`,
`fr-s-attendre`) are the intended outcome: the plain translation is the
non-pronominal sense ("to doubt", "to wait for, to await"), and the Gloss keeps
the pronominal one.

## Other languages

The 25 v2 cases match the v22 run of record and its confirmation runs, within
the run-to-run variance those runs recorded: `de-faehig` "capable, able",
`de-umhauen` "to bowl over, to astonish", `it-macchina` "car", `de-liegt-fern`
"to lie" and `de-doch` "come on" (as in confirmation 1) all pick among the
evidence's own wording. `de-biegen` returned the same borderline "to bend; to
turn (a corner)" as the run of record, and `el-kano-kryo` is the known
limitation (#2351). Every `lemma_mismatch` case and lookalike control passes.

Verdicts drafted by Claude on 2026-12-13; **awaiting operator confirmation**.

## Summary

- Cases run: 34
- Outcomes: glossed=30, abstained=4, unresolved=0, invalid response=0, provider error=0
- Automatic check Gloss equals translation: 24 passed, 6 failed, 4 not applicable
- Automatic check outcome is `lemma_mismatch`: **PASS**
- Full review-corpus "Gloss contains translation" rate: 24/30 (80.0%), for information only and not a rollout gate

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
- Translation: `capable, able`
- Raw Gloss: `capable, able`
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
- Translation: `to see`
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `lemma_mismatch`
- Unresolved reason: `The clause uses the separable verb fernsehen, with fern separated from sieht; the supplied lemma sehen is only its base verb.`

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
- Translation: `come on`
- Raw Gloss: `come on`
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


- [x] Citation form — verdict: borderline, not counted — "come on" is a cue for the urging particle that borrows *komm* from *Komm doch mit!*; the 2026-12-09 confirmation 1 run returned the same, the authoritative run "do", so it is run-to-run variance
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
- Translation: `to bowl over, to astonish`
- Raw Gloss: `to bowl over, to astonish`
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
- Translation: `to lean, to rest (something against something)`
- Raw Gloss: `to rest`
- Evidence IDs: `wikt:it:poggiare:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "to rest" differs from translation "to lean, to rest (something against something)" |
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
- Raw Gloss: `car`
- Evidence IDs: `wikt:it:macchina:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "car" differs from translation "machine" |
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
- Translation: `capable, smart`
- Raw Gloss: `capable, smart`
- Evidence IDs: `wikt:it:gamba:2`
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
- Translation: `to be cold`
- Raw Gloss: `to be cold`
- Evidence IDs: `wikt:el:kano:2`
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
- Translation: `to call, to shout`
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `lemma_mismatch`
- Unresolved reason: `The sentence uses the separable verb anrufen, with an as its stranded particle, rather than the supplied lemma rufen alone.`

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
- Translation: —
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `lemma_mismatch`
- Unresolved reason: `The sentence uses the separable verb aufstehen, not the supplied lemma stehen.`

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
- Unresolved reason: `The sentence contains the separable verb einkaufen, with ein splitting from kauft; the supplied lemma kaufen is therefore not the verb used in context.`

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
- Raw Gloss: `to lie`
- Evidence IDs: `wikt:de:liegen:1, wikt:de:liegen:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "to lie" differs from translation "to lie; to be situated" |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass — "to lie" fits *liegt fern der Stadt*; the lookalike control is correctly not a lemma mismatch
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

## `fr-se-douter` — fr `douter` (`VERB`)

- Expected verdict class: protected contextual win
- Expected Gloss: `to suspect`
- Representative sentence: `Je me doutais que tu allais arriver en retard.`
- Notes: The reflexive se douter means to suspect, not to doubt; a base-verb Gloss would mislead.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `douter` |
| upos | `VERB` |
| target_word | `doutais` |
| example_sentence | `Je me doutais que tu allais arriver en retard.` |
| candidate_senses | `e1 wikt:fr:douter:1: to doubt; e2 wikt:fr:douter:2: to suspect, to have an inkling` |

### Provider result

- Outcome: `glossed`
- Translation: `to doubt`
- Raw Gloss: `to suspect`
- Evidence IDs: `wikt:fr:douter:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "to suspect" differs from translation "to doubt" |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: pass — "to suspect"

## `fr-s-apercevoir` — fr `apercevoir` (`VERB`)

- Expected verdict class: protected contextual win
- Expected Gloss: `to realize`
- Representative sentence: `Elle s'aperçoit qu'elle a oublié ses clés.`
- Notes: The reflexive s'apercevoir means to realize or notice; the literal sight sense does not fit.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `apercevoir` |
| upos | `VERB` |
| target_word | `aperçoit` |
| example_sentence | `Elle s'aperçoit qu'elle a oublié ses clés.` |
| candidate_senses | `e1 wikt:fr:apercevoir:1: to see, to glimpse, to catch sight of; e2 wikt:fr:apercevoir:2: to realize, to become aware (of), to notice` |

### Provider result

- Outcome: `glossed`
- Translation: `to realize`
- Raw Gloss: `to realize`
- Evidence IDs: `wikt:fr:apercevoir:2`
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
- [x] Protected win kept — verdict: pass — "to realize"

## `fr-s-attendre` — fr `attendre` (`VERB`)

- Expected verdict class: protected contextual win
- Expected Gloss: `to expect`
- Representative sentence: `Je m'attends à une réponse avant vendredi.`
- Notes: The reflexive s'attendre à means to expect; waiting is not what the sentence says.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `attendre` |
| upos | `VERB` |
| target_word | `attends` |
| example_sentence | `Je m'attends à une réponse avant vendredi.` |
| candidate_senses | `e1 wikt:fr:attendre:1: to wait for, to await; e2 wikt:fr:attendre:2: to expect` |

### Provider result

- Outcome: `glossed`
- Translation: `to wait for, to await`
- Raw Gloss: `to expect`
- Evidence IDs: `wikt:fr:attendre:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| Gloss equals translation | **FAIL** — Gloss "to expect" differs from translation "to wait for, to await" |
| outcome is `lemma_mismatch` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Protected win kept — verdict: pass — "to expect"

## `fr-livre-feminine` — fr `livre` (`NOUN`)

- Expected verdict class: protected contextual win
- Expected Gloss: `pound`
- Representative sentence: `Il a acheté une livre de beurre au marché.`
- Notes: Gender doublet: une livre is a pound of weight; le livre is a book. The article and the measure decide the Gloss.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `livre` |
| upos | `NOUN` |
| target_word | `livre` |
| example_sentence | `Il a acheté une livre de beurre au marché.` |
| candidate_senses | `e1 wikt:fr:livre:1: book; e2 wikt:fr:livre:2: pound (unit of weight)` |

### Provider result

- Outcome: `glossed`
- Translation: `pound`
- Raw Gloss: `pound`
- Evidence IDs: `wikt:fr:livre:2`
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
- [x] Protected win kept — verdict: pass — "pound"

## `fr-tour-feminine` — fr `tour` (`NOUN`)

- Expected verdict class: protected contextual win
- Expected Gloss: `tower`
- Representative sentence: `La tour de Pise est penchée.`
- Notes: Gender doublet: la tour is a tower; le tour is a turn. The article decides.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `tour` |
| upos | `NOUN` |
| target_word | `tour` |
| example_sentence | `La tour de Pise est penchée.` |
| candidate_senses | `e1 wikt:fr:tour:1: tower; e2 wikt:fr:tour:2: turn, circumference` |

### Provider result

- Outcome: `glossed`
- Translation: `tower`
- Raw Gloss: `tower`
- Evidence IDs: `wikt:fr:tour:1`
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
- [x] Protected win kept — verdict: pass — "tower"

## `fr-mode-feminine` — fr `mode` (`NOUN`)

- Expected verdict class: protected contextual win
- Expected Gloss: `fashion`
- Representative sentence: `La mode change chaque année.`
- Notes: Gender doublet: la mode is fashion; le mode is a method. The article decides.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `mode` |
| upos | `NOUN` |
| target_word | `mode` |
| example_sentence | `La mode change chaque année.` |
| candidate_senses | `e1 wikt:fr:mode:1: fashion, trend; e2 wikt:fr:mode:2: method, means, way, mode` |

### Provider result

- Outcome: `glossed`
- Translation: `fashion`
- Raw Gloss: `fashion`
- Evidence IDs: `wikt:fr:mode:1`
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
- [x] Protected win kept — verdict: pass — "fashion"

## `fr-livre-masculine` — fr `livre` (`NOUN`)

- Expected verdict class: protected contextual win
- Expected Gloss: `book`
- Representative sentence: `Il lit un livre passionnant.`
- Notes: Gender doublet: le livre is a book; une livre is a pound of weight. The article decides.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `livre` |
| upos | `NOUN` |
| target_word | `livre` |
| example_sentence | `Il lit un livre passionnant.` |
| candidate_senses | `e1 wikt:fr:livre:1: book; e2 wikt:fr:livre:2: pound (unit of weight)` |

### Provider result

- Outcome: `glossed`
- Translation: `book`
- Raw Gloss: `book`
- Evidence IDs: `wikt:fr:livre:1`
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
- [x] Protected win kept — verdict: pass — "book"

## `fr-tour-masculine` — fr `tour` (`NOUN`)

- Expected verdict class: protected contextual win
- Expected Gloss: `trick`
- Representative sentence: `Le tour de magie a étonné les enfants.`
- Notes: Gender doublet: le tour can be a turn or a trick; la tour is a tower. The article and the sentence decide.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `tour` |
| upos | `NOUN` |
| target_word | `tour` |
| example_sentence | `Le tour de magie a étonné les enfants.` |
| candidate_senses | `e1 wikt:fr:tour:1: tower; e2 wikt:fr:tour:2: turn, circumference; e3 wikt:fr:tour:3: trick (e.g. magic trick, card trick)` |

### Provider result

- Outcome: `glossed`
- Translation: `trick`
- Raw Gloss: `trick`
- Evidence IDs: `wikt:fr:tour:3`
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
- [x] Protected win kept — verdict: pass — "trick"

## `fr-mode-masculine` — fr `mode` (`NOUN`)

- Expected verdict class: protected contextual win
- Expected Gloss: `method`
- Representative sentence: `Choisis le mode de paiement qui te convient.`
- Notes: Gender doublet: le mode is a method or way; la mode is fashion. The article decides.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `i1` |
| language | `fr` |
| target_language | `en` |
| canonical_lemma | `mode` |
| upos | `NOUN` |
| target_word | `mode` |
| example_sentence | `Choisis le mode de paiement qui te convient.` |
| candidate_senses | `e1 wikt:fr:mode:1: fashion, trend; e2 wikt:fr:mode:2: method, means, way, mode` |

### Provider result

- Outcome: `glossed`
- Translation: `method`
- Raw Gloss: `method`
- Evidence IDs: `wikt:fr:mode:2`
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
- [x] Protected win kept — verdict: pass — "method"

