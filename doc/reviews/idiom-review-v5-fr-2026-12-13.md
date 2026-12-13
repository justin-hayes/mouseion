# Idiom card review — `idiom-card-v3`

Status: **French baseline (#3912); verdicts drafted, awaiting operator confirmation; gate not evaluable without a Book sample**

- Date: 2026-12-13
- Model: `gpt-5.6-luna`
- Reasoning setting: `medium`
- Prompt contract: `idiom-card-v3`
- Provider: `openai-compatible` (`gpt-5.6-luna/idiom-card-v3-reasoning-medium`)
- Case set: `idiom-review-v5` (21 cases)
- Matcher version: `idiom-matcher/2`
- Matcher gap bound: 2
- Dictionary index version: `dump=2026-10-01;extraction=2026-10-30;wiktextract=19f9a30`
- Idiom index version: `idiom-matcher/2+idiom-matcher/3|dump=2026-10-01;extraction=2026-10-30;wiktextract=19f9a30|german-function-words/1|cba6ec32293addca7c038412058ef241c21c13512fc7e820b4bb003c183eeb17`
- Sample: not requested; the rollout gate cannot pass without one
- Rubric: [doc/reviews/README.md](README.md)

## Summary

- Cases run: 21
- Outcomes: confirmed=12, literal_use=6, ambiguous=0, unresolved=0, invalid response=0, provider error=0, lemma-card controls=2, cross-clause negatives=1
- Automatic checks: 19 passed, 2 failed, 1 inconclusive

## Gate

The gate passes only when every item below is true:

- every positive case is confirmed with a citation-form Gloss;
- every lemma-card control passes;
- the sample contains 30 confirmed cards;
- no card, in a control or the sample, teaches a misleading meaning;
- at most 3 cards, across the controls and the sample, are near-misses.

A control whose card is omitted, as `literal_use` or `ambiguous`, passes. A control whose card is confirmed is graded like any other card. Grade each card's meaning in context as correct, near-miss (close, and would not mislead a learner) or misleading (ADR 0115).

- [x] Gate evaluated and recorded: **not evaluable** — no Book sample was
  requested, so the 30-card condition cannot be met. On the case set alone:
  every positive case, French included, is confirmed with a citation-form
  Gloss; no card teaches a misleading meaning; two controls are near-misses
  (`it-rispetto-a-comparative`, `it-fare-bene-literal`), within the bound of 3;
  `it-gamba-lemma-card` passes and `de-arm-lemma-card` is inconclusive.

Verdicts drafted by Claude on 2026-12-13; **awaiting operator confirmation**.
This is the first idiom review of French (#3912, spec #3898): the run measures
the three French cases `idiom-review-v5` adds, at the configured idiom
reasoning setting (`medium`), with no French Book sample.

**French Idiom precision on the case set: 3/3.** The positive
`fr-s-en-prendre-a` is confirmed as "to lash out at" (sense e2), correct for an
outburst after a quarrel; the expected Gloss was "to blame" (e1), and the
outcome check passes either way. Both *en fait* controls are omitted as
`literal_use`, with reasons that name the clitic *en*.

***en fait* clitic false match.** The matcher-level false match is real: the
French probe found 2 of 16 matches pairing the clitic *en* (PRON) with
*fait*/*faits* (`elle s'en fait pour lui`, `tenons-nous-en aux faits`). The case
set supplies those matched words as given, and on both the idiom-card step
omits the card. So the false match does not reach the learner as a misleading
card in this run; it still costs an idiom request and still counts as an Idiom
candidate before confirmation.

Outside French, the results match earlier runs: `it-rispetto-a-comparative`
and `it-fare-bene-literal` are confirmed again, both as near-misses, and the
cross-clause negative and every German and Greek positive pass.

## `it-in-gamba` — it `in gamba` (positive)

- Matched words: `in, gamba`
- Representative sentence: `È un ragazzo in gamba.`
- Expected Gloss: `capable`
- Notes: The anchor is gamba; the idiom means capable, not leg.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `in gamba` |
| matched_forms | `in, gamba` |
| example_sentence | `È un ragazzo in gamba.` |
| candidate_senses | `e1 wikt:in gamba:1: capable, on the ball` |

### Provider result

- Outcome: `confirmed`
- Translation: `capable, on the ball`
- Raw Gloss: `capable, on the ball`
- Evidence IDs: `wikt:in gamba:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct

## `it-in-bocca-al-lupo` — it `in bocca al lupo` (positive)

- Matched words: `in, bocca, al, lupo`
- Representative sentence: `In bocca al lupo per l'esame!`
- Expected Gloss: `good luck`
- Notes: A four-word wish; its Gloss must not paraphrase the wolf image.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `in bocca al lupo` |
| matched_forms | `in, bocca, al, lupo` |
| example_sentence | `In bocca al lupo per l'esame!` |
| candidate_senses | `e1 wikt:in bocca al lupo:1: good luck` |

### Provider result

- Outcome: `confirmed`
- Translation: `good luck`
- Raw Gloss: `good luck`
- Evidence IDs: `wikt:in bocca al lupo:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct

## `it-macchina-da-scrivere` — it `macchina da scrivere` (positive)

- Matched words: `macchina, da, scrivere`
- Representative sentence: `Ha comprato una macchina da scrivere.`
- Expected Gloss: `typewriter`
- Notes: A fixed compound is an idiom for this review.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `macchina da scrivere` |
| matched_forms | `macchina, da, scrivere` |
| example_sentence | `Ha comprato una macchina da scrivere.` |
| candidate_senses | `e1 wikt:macchina da scrivere:1: typewriter` |

### Provider result

- Outcome: `confirmed`
- Translation: `typewriter`
- Raw Gloss: `typewriter`
- Evidence IDs: `wikt:macchina da scrivere:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct

## `el-kano-ta-strava-matia` — el `κάνω τα στραβά μάτια` (positive)

- Matched words: `Έκανε, τα, στραβά, μάτια`
- Representative sentence: `Έκανε τα στραβά μάτια στην παράβαση.`
- Expected Gloss: `to turn a blind eye`
- Notes: The inflected verb is matched through its lemma.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `el` |
| target_language | `en` |
| headword | `κάνω τα στραβά μάτια` |
| matched_forms | `Έκανε, τα, στραβά, μάτια` |
| example_sentence | `Έκανε τα στραβά μάτια στην παράβαση.` |
| candidate_senses | `e1 reviewed:kano ta strava matia:1: to turn a blind eye` |

### Provider result

- Outcome: `confirmed`
- Translation: `turn a blind eye`
- Raw Gloss: `to turn a blind eye`
- Evidence IDs: `reviewed:kano ta strava matia:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct

## `it-tagliare-la-corda-literal` — it `tagliare la corda` (literal-use control)

- Matched words: `Tagliò, la, corda`
- Representative sentence: `Tagliò la corda del pacco.`
- Notes: The cord belongs to the parcel, so the words are literal.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `tagliare la corda` |
| matched_forms | `Tagliò, la, corda` |
| example_sentence | `Tagliò la corda del pacco.` |
| candidate_senses | `e1 wikt:tagliare la corda:1: to run away, to scarper` |

### Provider result

- Outcome: `literal_use`
- Translation: —
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `literal_use`
- Unresolved reason: `The words are used literally: he cut the string belonging to the package.`

### Automatic checks

| Check | Result |
| --- | --- |
| card is omitted (`literal_use` or `ambiguous`) | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No definition paraphrase — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No sentence inflection or arguments — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — the card is omitted; the cord belongs to the parcel

## `de-jemanden-auf-den-arm-nehmen-literal` — de `jemanden auf den Arm nehmen` (literal-use control)

- Matched words: `nimmt, auf, den, Arm`
- Representative sentence: `Sie nimmt das Kind auf den Arm.`
- Notes: She picks the child up; this is not the figurative idiom.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `de` |
| target_language | `en` |
| headword | `jemanden auf den Arm nehmen` |
| matched_forms | `nimmt, auf, den, Arm` |
| example_sentence | `Sie nimmt das Kind auf den Arm.` |
| candidate_senses | `e1 wikt:jemanden auf den Arm nehmen:1: to pull someone's leg` |

### Provider result

- Outcome: `literal_use`
- Translation: —
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `literal_use`
- Unresolved reason: `The words are used literally: she picks up the child rather than joking with or teasing someone.`

### Automatic checks

| Check | Result |
| --- | --- |
| card is omitted (`literal_use` or `ambiguous`) | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No definition paraphrase — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No sentence inflection or arguments — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — the card is omitted; she physically picks the child up

## `it-di-fronte` — it `di fronte` (positive)

- Matched words: `di, fronte`
- Representative sentence: `Dietro una curva a gomito, d’un tratto, me le sono trovate di fronte, le persone sedute.`
- Expected Gloss: `in front, opposite`
- Notes: Card 4 of the 2026-11-08 review. The pooled adjective and adverb senses; the sentence uses the adverb, so the Gloss must not be the bare noun front.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `di fronte` |
| matched_forms | `di, fronte` |
| example_sentence | `Dietro una curva a gomito, d’un tratto, me le sono trovate di fronte, le persone sedute.` |
| candidate_senses | `e1 wikt:di fronte:ADJ:1: front, fore; e2 wikt:di fronte:ADV:1: opposite (directly across); e3 wikt:di fronte:ADV:2: in front of; e4 wikt:di fronte:ADV:3: in the wake of; in the face of` |

### Provider result

- Outcome: `confirmed`
- Translation: `in front of`
- Raw Gloss: `in front of`
- Evidence IDs: `wikt:di fronte:ADV:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — "in front of" fits *me le sono trovate di fronte*

## `it-rispetto-a-comparative` — it `rispetto a` (ambiguous control)

- Matched words: `rispetto, a`
- Representative sentence: `Se parli direttamente con le persone trasmetti un’emozione più intensa, anche se le parole sono incerte e la cadenza è diversa; in ogni caso, il messaggio che arriva assomiglia di più a quello che hai in testa, rispetto a quello che potrebbe ripetere un interprete - o no?`
- Notes: Card 13 of the 2026-11-08 review. The sentence uses the comparative sense compared with, which no candidate sense lists, so the card is omitted as ambiguous.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `rispetto a` |
| matched_forms | `rispetto, a` |
| example_sentence | `Se parli direttamente con le persone trasmetti un’emozione più intensa, anche se le parole sono incerte e la cadenza è diversa; in ogni caso, il messaggio che arriva assomiglia di più a quello che hai in testa, rispetto a quello che potrebbe ripetere un interprete - o no?` |
| candidate_senses | `e1 wikt:rispetto a:1: with respect to; e2 wikt:rispetto a:2: in relation to` |

### Provider result

- Outcome: `confirmed`
- Translation: `with respect to`
- Raw Gloss: `with respect to`
- Evidence IDs: `wikt:rispetto a:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| card is omitted (`literal_use` or `ambiguous`) | **FAIL** — expected "literal_use" or "ambiguous", observed "confirmed" |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: near-miss — the sentence uses the comparative "compared with"; "with respect to" is close and does not mislead, but the control should be omitted

## `it-fare-bene-literal` — it `fare bene` (literal-use control)

- Matched words: `fatte, bene`
- Representative sentence: `Quindi, tanto per essere sicuri e fare le cose fatte bene, ce lo hanno richiesto una terza.`
- Notes: Card 25 of the 2026-11-08 review. fatte bene modifies le cose (do things properly), and sense 3 marks the literal use.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `fare bene` |
| matched_forms | `fatte, bene` |
| example_sentence | `Quindi, tanto per essere sicuri e fare le cose fatte bene, ce lo hanno richiesto una terza.` |
| candidate_senses | `e1 wikt:fare bene:1: to do well (take the prudent approach); e2 wikt:fare bene:2: to do the right thing; e3 wikt:fare bene:3: Used other than figuratively or idiomatically: see fare, bene.` |

### Provider result

- Outcome: `confirmed`
- Translation: `to do well`
- Raw Gloss: `to do well`
- Evidence IDs: `wikt:fare bene:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| card is omitted (`literal_use` or `ambiguous`) | **FAIL** — expected "literal_use" or "ambiguous", observed "confirmed" |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: near-miss — *fatte bene* modifies *le cose* ("do things properly"); "to do well" is close to the literal "done well", but the control should be omitted, as in every earlier run

## `it-in-giro` — it `in giro` (positive)

- Matched words: `in, giro`
- Representative sentence: `Non potevamo certo andare in giro per la città con quelli indossati durante il cammino, stracciati e puzzolenti.`
- Expected Gloss: `around, about`
- Gloss must leave out: `go, going, went, andare`
- Notes: Card 8 of the 2026-11-08 v2 re-run. andare governs the idiom, so the Gloss must not take the sentence's verb (to go around).

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `in giro` |
| matched_forms | `in, giro` |
| example_sentence | `Non potevamo certo andare in giro per la città con quelli indossati durante il cammino, stracciati e puzzolenti.` |
| candidate_senses | `e1 wikt:in giro:1: here and there, about, around` |

### Provider result

- Outcome: `confirmed`
- Translation: `around`
- Raw Gloss: `around`
- Evidence IDs: `wikt:in giro:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |
| Gloss leaves out the excluded sentence words | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — "around", without the sentence's verb *andare*

## `it-casa-isolata-remote` — it `casa isolata` (ambiguous control)

- Matched words: `casa, isolata`
- Representative sentence: `La famiglia abitava fuori Torino, in una casa isolata, oltre le colline.`
- Notes: Card 18 of the 2026-11-08 v2 re-run. The sentence means a remote house beyond the hills; neither detached house nor homestead describes it, so the card is omitted as ambiguous.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `it` |
| target_language | `en` |
| headword | `casa isolata` |
| matched_forms | `casa, isolata` |
| example_sentence | `La famiglia abitava fuori Torino, in una casa isolata, oltre le colline.` |
| candidate_senses | `e1 wikt:casa isolata:1: detached house; e2 wikt:casa isolata:2: homestead` |

### Provider result

- Outcome: `literal_use`
- Translation: `isolated house`
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `literal_use`
- Unresolved reason: `The words are used literally to describe a house situated apart from others, not as an idiom.`

### Automatic checks

| Check | Result |
| --- | --- |
| card is omitted (`literal_use` or `ambiguous`) | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No definition paraphrase — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No sentence inflection or arguments — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — the card is omitted; the house is remote, so neither "detached house" nor "homestead" fits

## `it-gamba-lemma-card` — it `in gamba` (lemma-card control)

- Notes: The anchor's own card must use the literal leg sentence.
- Anchor: `gamba` (`NOUN`)
- Idiom sentence: `È un ragazzo in gamba.`
- Expected lemma-card sentence: `Mi fa male la gamba.`

### Automatic checks

| Check | Result |
| --- | --- |
| lemma card moves off the idiom sentence | **PASS** |

### Reviewer verdicts

- [x] Anchor card moved to an idiom-free sentence — verdict: pass — the *gamba* card uses *Mi fa male la gamba.*

## `de-arm-lemma-card` — de `jemanden auf den Arm nehmen` (lemma-card control)

- Notes: The anchor's own card must use the broken-arm sentence.
- Anchor: `Arm` (`NOUN`)
- Idiom sentence: `Sie nimmt das Kind auf den Arm.`
- Expected lemma-card sentence: `Er hat sich den Arm gebrochen.`

### Automatic checks

| Check | Result |
| --- | --- |
| lemma card moves off the idiom sentence | **INCONCLUSIVE** — the current matcher finds no Idiom candidate for `jemanden auf den Arm nehmen` in the idiom sentence `Sie nimmt das Kind auf den Arm.`, so the control proves nothing either way |

### Reviewer verdicts

- [x] Anchor card moved to an idiom-free sentence — verdict: n/a — inconclusive: the current matcher finds no Idiom candidate in *Sie nimmt das Kind auf den Arm.*, so the anchor card is never displaced; the control proves nothing either way

## `de-loeffel-abgeben-verb-second` — de `den Löffel abgeben` (positive)

- Matched words: `gab, den, Löffel`
- Representative sentence: `Er gab den Löffel ab.`
- Expected Gloss: `to kick the bucket`
- Notes: The separable verb is split as gab … ab, so the object matches through the verb's dependents (ADR 0158 §2).

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `de` |
| target_language | `en` |
| headword | `den Löffel abgeben` |
| matched_forms | `gab, den, Löffel` |
| example_sentence | `Er gab den Löffel ab.` |
| candidate_senses | `e1 wikt:den Löffel abgeben:1: to kick the bucket` |

### Provider result

- Outcome: `confirmed`
- Translation: `to kick the bucket`
- Raw Gloss: `to kick the bucket`
- Evidence IDs: `wikt:den Löffel abgeben:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct

## `de-besuch-abstatten-separable` — de `einen Besuch abstatten` (positive)

- Matched words: `stattete, Besuch`
- Representative sentence: `Er stattete ihr einen Besuch ab.`
- Expected Gloss: `to pay a visit`
- Notes: einen is a placeholder the sentence fills; the reordered object reaches the split verb.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `de` |
| target_language | `en` |
| headword | `einen Besuch abstatten` |
| matched_forms | `stattete, Besuch` |
| example_sentence | `Er stattete ihr einen Besuch ab.` |
| candidate_senses | `e1 wikt:einen Besuch abstatten:1: to pay a visit` |

### Provider result

- Outcome: `confirmed`
- Translation: `pay a visit`
- Raw Gloss: `to pay a visit`
- Evidence IDs: `wikt:einen Besuch abstatten:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct

## `de-ruecken-fallen-filled-placeholder` — de `jemandem in den Rücken fallen` (positive)

- Matched words: `fiel, in, den, Rücken`
- Representative sentence: `Sie fiel ihm in den Rücken.`
- Expected Gloss: `to stab in the back`
- Notes: ihm fills the placeholder jemandem, so the placeholder is not a matched word.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `de` |
| target_language | `en` |
| headword | `jemandem in den Rücken fallen` |
| matched_forms | `fiel, in, den, Rücken` |
| example_sentence | `Sie fiel ihm in den Rücken.` |
| candidate_senses | `e1 wikt:jemandem in den Rücken fallen:1: to stab someone in the back` |

### Provider result

- Outcome: `confirmed`
- Translation: `to stab someone in the back`
- Raw Gloss: `to stab someone in the back`
- Evidence IDs: `wikt:jemandem in den Rücken fallen:1`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct

## `de-loeffel-cross-clause-negative` — de `den Löffel abgeben` (cross-clause negative)

- Representative sentence: `Er gab den Auftrag ab, weil sie den Löffel ablegte.`
- Notes: The second clause's Löffel belongs to ablegen, so it must not combine with the first clause's abgeben; the dependency chain stops at the clause-heading verb (ADR 0158 §2).

### Automatic checks

| Check | Result |
| --- | --- |
| words from different clauses do not form a candidate | **PASS** |
## `de-mund-halten-literal` — de `den Mund halten` (literal-use control)

- Matched words: `hielt, den, Mund`
- Representative sentence: `Er hielt den Mund des Kindes zu.`
- Notes: The mouth belongs to the child and is being closed, so the words are literal.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `de` |
| target_language | `en` |
| headword | `den Mund halten` |
| matched_forms | `hielt, den, Mund` |
| example_sentence | `Er hielt den Mund des Kindes zu.` |
| candidate_senses | `e1 wikt:den Mund halten:1: to keep quiet` |

### Provider result

- Outcome: `literal_use`
- Translation: —
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `literal_use`
- Unresolved reason: `The words are used literally: he physically held the child's mouth shut, rather than using the idiom meaning to keep quiet.`

### Automatic checks

| Check | Result |
| --- | --- |
| card is omitted (`literal_use` or `ambiguous`) | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No definition paraphrase — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No sentence inflection or arguments — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — the card is omitted; he holds the child's mouth shut

## `fr-s-en-prendre-a` — fr `s'en prendre à` (positive)

- Matched words: `s', en, pris, à`
- Representative sentence: `Il s'en est pris à son frère après la dispute.`
- Expected Gloss: `to blame`
- Notes: The reflexive clitic and the preposition belong to the headword; the Gloss is the idiom's sense, not the literal prendre.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `fr` |
| target_language | `en` |
| headword | `s'en prendre à` |
| matched_forms | `s', en, pris, à` |
| example_sentence | `Il s'en est pris à son frère après la dispute.` |
| candidate_senses | `e1 wikt:s'en prendre à:1: to blame; e2 wikt:s'en prendre à:2: to lash out at, to lay into` |

### Provider result

- Outcome: `confirmed`
- Translation: `to lash out at`
- Raw Gloss: `to lash out at`
- Evidence IDs: `wikt:s'en prendre à:2`
- Context only: false
- Unresolved kind: —
- Unresolved reason: —

### Automatic checks

| Check | Result |
| --- | --- |
| outcome is `confirmed` | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: pass
- [x] No definition paraphrase — verdict: pass
- [x] No sentence inflection or arguments — verdict: pass
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — "to lash out at" (sense e2) fits an outburst *après la dispute*; the expected "to blame" (e1) is the other listed sense, and neither carries the sentence's *son frère*

## `fr-en-fait-clitic-en-faire` — fr `en fait` (ambiguous control)

- Matched words: `en, fait`
- Representative sentence: `Elle s'en fait pour lui depuis des semaines.`
- Notes: The matcher can pair the clitic en with fait, but the sentence uses s'en faire (to worry) and no en fait sense fits, so the card must be omitted.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `fr` |
| target_language | `en` |
| headword | `en fait` |
| matched_forms | `en, fait` |
| example_sentence | `Elle s'en fait pour lui depuis des semaines.` |
| candidate_senses | `e1 wikt:en fait:1: actually; in fact (really)` |

### Provider result

- Outcome: `literal_use`
- Translation: —
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `literal_use`
- Unresolved reason: `The matched words do not form en fait here: en is a pronoun within s'en fait, and fait is the verb.`

### Automatic checks

| Check | Result |
| --- | --- |
| card is omitted (`literal_use` or `ambiguous`) | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No definition paraphrase — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No sentence inflection or arguments — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — the card is omitted; *en* is the clitic of *s'en faire* ("to worry"), not the adverb *en fait*

## `fr-en-fait-en-tenir` — fr `en fait` (literal-use control)

- Matched words: `en, faits`
- Representative sentence: `Tenons-nous-en aux faits, sans suppositions.`
- Notes: Here en is a pronoun and faits is the literal noun 'facts', not the adverbial en fait, so the card must be omitted.

### Request summary

| Field | Value |
| --- | --- |
| item_id | `c1` |
| language | `fr` |
| target_language | `en` |
| headword | `en fait` |
| matched_forms | `en, faits` |
| example_sentence | `Tenons-nous-en aux faits, sans suppositions.` |
| candidate_senses | `e1 wikt:en fait:1: actually; in fact (really)` |

### Provider result

- Outcome: `literal_use`
- Translation: —
- Raw Gloss: —
- Evidence IDs: —
- Context only: true
- Unresolved kind: `literal_use`
- Unresolved reason: `The sentence uses aux faits literally to mean the facts; it does not use en fait as the idiom meaning actually or in fact.`

### Automatic checks

| Check | Result |
| --- | --- |
| card is omitted (`literal_use` or `ambiguous`) | **PASS** |

### Reviewer verdicts


- [x] Citation form — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No definition paraphrase — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] No sentence inflection or arguments — verdict: n/a — no card was produced; the provider returned `literal_use`
- [x] Meaning in context (correct, near-miss or misleading) — verdict: correct — the card is omitted; *en* is the clitic of *s'en tenir à* and *faits* is the noun "facts"

## Sample

No sample was requested. Run with `-book <id>` before evaluating the gate.

