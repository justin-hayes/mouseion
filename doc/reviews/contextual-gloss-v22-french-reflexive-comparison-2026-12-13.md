# French reflexive-sense Gloss preference — evidence (ADR 0187 §4)

Status: **Not adopted — the French Gloss set does not improve**

- Date: 2026-12-13
- Model: `gpt-5.6-luna`
- Reasoning setting: `low`
- Prompt contract: `translation-v22-target-only-alignment`
- Case set: `gloss-review-v3` (34 cases; the nine French cases are the
  measurement)
- Without the preference: the Spec A baseline
  [contextual-gloss-v22-french-2026-12-13.md](contextual-gloss-v22-french-2026-12-13.md)
- With the preference:
  [contextual-gloss-v22-french-reflexive-preference-2026-12-13.md](contextual-gloss-v22-french-reflexive-preference-2026-12-13.md)
- Experiment code: commit `292f5a4c8`, reverted in commit `33c2c1d9a`

## Decision

ADR 0187 §4 ships only if the French gloss review set shows that the
reflexive-sense preference improves the Gloss. It does not.

Without the preference, all three reflexive cases already return the right
reflexive Gloss: *douter* → "to suspect", *apercevoir* → "to realize",
*attendre* → "to expect". With the preference they return the same Glosses.
The other six French cases are unchanged. There is no headroom for the
preference to improve, so it is not adopted and production sense order stays
unchanged.

## Case-by-case comparison

| Case | Expected Gloss | Without Gloss | With Gloss | Without translation | With translation |
| --- | --- | --- | --- | --- | --- |
| `fr-se-douter` | to suspect | to suspect | to suspect | to doubt | to suspect |
| `fr-s-apercevoir` | to realize | to realize | to realize | to realize | realizes |
| `fr-s-attendre` | to expect | to expect | to expect | to wait for, to await | to expect |
| `fr-livre-feminine` | pound | pound | pound | pound | pound |
| `fr-livre-masculine` | book | book | book | book | book |
| `fr-tour-feminine` | tower | tower | tower | tower | tower |
| `fr-tour-masculine` | trick | trick | trick | trick | trick |
| `fr-mode-feminine` | fashion | fashion | fashion | fashion | fashion |
| `fr-mode-masculine` | method | method | method | method | method |

French Gloss precision is 9/9 without the preference and 9/9 with it. The
three reflexive cases therefore do not improve; the six gender-doublet cases
are unchanged.

## What the preference changed

The experiment applied the production evidence-order step
(`enrichment.PreferReflexiveSenses`) to the frozen case evidence before the
request, so each reflexive sense was sent first:

- `fr-se-douter`: "to suspect" moved before "to doubt";
- `fr-s-apercevoir`: "to realize" moved before "to see, to glimpse";
- `fr-s-attendre`: "to expect" moved before "to wait for, to await".

The provider's Glosses did not change. Its plain translations followed the
reordered first sense in two cases (`douter`: "to doubt" → "to suspect";
`attendre`: "to wait for, to await" → "to expect"), and `apercevoir` returned
the finite form "realizes". `fr-se-douter` and `fr-s-attendre` therefore now
pass the automatic "Gloss equals translation" check, but that is not a Gloss
improvement: the Gloss was already the reflexive sense, and the plain
translation narrowed to match it. The other 25 cases show the run-to-run
variance the v22 reviews record (`de-biegen`, `de-doch`, `de-umhauen` and
`el-kano-kryo` all pick differently worded evidence); none is a French case
and none bears on this decision.

## Measurement limitation

The review command's frozen evidence normally bypasses the dictionary lookup
that orders Gloss evidence. The with-preference run therefore applied the
production ordering to the frozen evidence in `cmd/glossreview`; that
harness-only change was part of experiment commit `292f5a4c8` and is reverted
with it. The hunk was:

```go
evidence := enrichment.PreferReflexiveSenses(enrichment.LexicalLookupRequest{
	Language:               c.Language,
	TargetWord:             c.TargetForm,
	RepresentativeSentence: c.Sentence,
}, c.Evidence)
// CandidateSenses: evidence
```

`PreferReflexiveSenses` was the production evidence-order step: it stably
moved the senses tagged `reflexive` ahead of the others for a French request
whose verb carries a reflexive clitic. The experiment's tests covered both the
reflexive and the no-clitic cases. The committed with-preference report prints
the frozen evidence's dictionary order in its `candidate_senses` row, not the
order the request sent.

Because the preference is not adopted, the final tree keeps no ordering tests
or ordering code, per the ticket's not-adopted branch. The experiment's tests
are in commit `292f5a4c8` and are reverted with it; the comparison above is
the surviving evidence.

## Checks

- The experiment's ordering tests passed before the revert:
  `go test ./internal/enrichment/ ./internal/dictionary/ ./internal/study/ ./cmd/glossreview/`.
- The French golden targets this ticket owns (op-09, op-10 and the `attendait`
  target in entry `sb-06`; the brief calls it `sb-07`, but the sentence
  "Personne ne s'y attendait" is in `sb-06` in the corpus) keep their current
  expectations and drop `pending_policy`; `make french-golden` passes on the
  merged tree.
