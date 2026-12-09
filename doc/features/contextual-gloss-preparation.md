# Contextual gloss preparation

Status: **Implemented; target-only alignment v22 reviewed, verdicts awaiting operator confirmation** · Date: 2026-09-27 · Scope revised: 2026-12-09 · Decisions:
[ADR 0079](../adr/0079-contextual-glosses-require-llm.md),
[ADR 0112](../adr/0112-gloss-is-lemma-sense-in-citation-form.md),
[ADR 0174](../adr/0174-modern-contextual-gloss-target-only-alignment.md)

The FreeDict/PanLex source expansion in the original plan was canceled
(#1263–#1265). The implemented path uses the existing Wiktionary/Kaikki index
and sentence context.

The Gloss contract was revised by #2325 (ADR 0112) after prompt
`translation-v15-short-handles` produced definition paraphrases ("having a low
temperature" for *kalt*), sentence-inflected Glosses ("rested my wrist" for
*poggiare*), and Glosses of the wrong word ("to watch television" for *sehen* in
a *fernsehen* sentence). The citation-form rules, the `lemma_mismatch` outcome
and the review gate below are implemented. #3583 (ADR 0174) then tightened the
English target alignment; the current prompt is
`translation-v22-target-only-alignment`.

## Motivation and goal

The earlier pipeline froze a Wiktionary-derived sense list, optionally
let the LLM select senses, and used the LLM to write a fallback only when no
sense fit. This could leave an ambiguous list instead of a simple answer to
"what does this word mean *here*?" Prepare each word's Study material with a
short English **Gloss**: the equivalent of the target lemma, in the sense its
sentence uses, in citation form, alongside the existing whole-sentence English
translation. A few comma-separated near-synonyms are useful; unrelated senses
and gratuitous length are not. A longer phrase is acceptable where a
one-to-three-word cue would mislead, especially for function words or idioms.

## Scope and behavior

- The configured OpenAI-compatible LLM is required for every word's Study
  material. There is no per-submission consent or decline path. If no provider
  is configured, the preparation job waits and tries again later; it is never
  recorded as an omission and never produces a local-only result. Reading never
  depends on successful preparation.
- Preserve the existing per-item call, which translates the complete
  representative sentence and target as needed. Ask it additionally for one
  contextual gloss, supporting evidence IDs (or context-only inference), and
  an explicit unresolved outcome when it cannot give a defensible meaning.
  Do not add a second gloss-only call. Continue sending only the target lemma,
  tested form, one sentence, and public lexical candidates; no whole Book,
  title, learner metadata, or reading history.
- Write the Gloss in citation form, following the conventions of the lemma
  translation (the response's `translation` field, the lemma's plain English
  equivalent): verbs as "to …",
  nouns singular without an article, adjectives in their base form. The Gloss equals the lemma translation unless the sentence
  clearly uses a different or narrower sense (*palazzo* → "apartment
  building"). Never return a definition-style paraphrase when a short
  equivalent exists, and never carry the sentence's inflection, number or
  arguments; those stay in the highlighted English sentence. Study shows the
  Gloss as the word's meaning.
- Classify every unresolved outcome with an `unresolved_kind` of `ambiguous`
  or `lemma_mismatch` (an Idiom's pass also uses `literal_use`). The kind is
  empty when a Gloss is resolved and required when the Gloss is empty. Return
  `lemma_mismatch` when the sentence evidently uses a different lexeme than the
  supplied lemma, such as a separable verb whose particle analysis missed or an
  idiom headed elsewhere. Any other unresolved word is omitted from Study with
  the meaning reason. A `lemma_mismatch` answer instead moves Study material
  preparation to the word's next sentence, at most three provider calls per
  preparation, and the word is omitted with the meaning reason only once no
  sentence is left or the calls are spent (ADR 0169, `doc/features/study.md`).
  Nothing is flagged for review, and nothing proposes a lemma. A wrong word is
  fixed only from a Wrong-word Study report. An unknown kind is an invalid
  response. The contract itself needs no schema change; the rejected sentences
  Study preparation remembers are stored in `study_lemma_mismatch` (#2723).
- The English target alignment (`sentence_translation_targets`) names only the
  English words that render the target itself, never its subject, object,
  complements or modifiers; where English renders the target with a function
  word, only that word. Articles English needs are allowed, and the array is
  empty when no alignment is reliable (ADR 0174, adopting #2779's Greek and
  Latin rule). The validator checks only that the alignment is safe, not its
  width.
- The prompt contract has its own version, so cached results from an earlier
  version are never reused. A new version does not re-prepare existing Study
  material: rows prepared under an earlier version keep their Gloss and
  alignment until their next preparation (ADR 0174). The evidence-assisted passes for Ancient Greek and
  Latin have their own prompt versions.
- Collect local English meaning evidence for `de`, `it`, `el`, and `fr` from the
  Wiktionary/Kaikki index. Gather a **bounded** candidate payload for the target
  lemma/POS, labeling a missing-POS match as weaker. Retain stable candidate
  IDs, source, origin, version, and sense text for the call. A word the
  dictionary has no entry for is omitted, and tried again when the dictionary
  pin changes.
- Do not import FreeDict or PanLex as part of this feature. Overlap, mixed
  source terms, and provenance handling add complexity without an established
  improvement in contextual gloss quality. Reconsider another source only
  after a comparative quality sample and a separate rights review.
  Do not move raw dictionary datasets into application-state Postgres or add a
  runtime dictionary service merely to support this feature.
- Validate response shape, English text/markup/length bounds, and referenced
  candidate IDs; validation does not claim to verify meaning. The LLM may infer
  a gloss from sentence context when no supplied meaning fits, and must record
  that distinction. A response that supplies a resolved gloss and also a stray
  unresolved reason is accepted as resolved; the stray reason is discarded and
  never stored, cached, or rendered, and the same applies to a stray
  `unresolved_kind`. If meaning is still uncertain, omit the
  word rather than guessing. A malformed/invalid provider outcome or transport
  failure fails the job and River retries it, with no dictionary-only fallback.
  A valid outcome with an unresolved gloss omits only that word.
- Omitting a word's Study material changes no Study progress or reading
  history.
- Review every new prompt contract version before rollout. An operator command
  (`cmd/glossreview`), never run in CI, sends a frozen, versioned review case set through the real
  codec and the configured provider at the deployed model and reasoning
  setting, sending only what preparation sends. It writes a dated Markdown
  report under `doc/reviews/` with the date, model, reasoning setting, prompt
  contract version, and each case's request summary, Gloss, lemma translation,
  automatic checks ("Gloss equals translation", "outcome is
  `lemma_mismatch`") and a blank reviewer verdict. The seed cases come from
  v15: plain-equivalent cases (*kalt*, *Feuer*, *höflich*, *Finne*, *fähig*),
  sentence-material cases (*erschießen*, *poggiare*, *eröffnen*, *biegen*,
  *macchina*), protected wins (*palazzo*, *schießen*), the *sehen*/*fernsehen*
  mismatch, and function-word, idiom, Italian and Modern Greek spot checks.
  The rubric checks citation form, no definition paraphrase, no sentence
  inflection or arguments, mismatch detected, and protected win kept. The
  corpus-wide rate of Glosses containing the lemma translation is reported for
  information only.

## Non-goals

- Automatic migration of old Study material: it is replaced only by a Study
  material refresh after an Analysis update.
- A learner opt-out, a separate gloss provider, or a deterministic dictionary
  fallback when the LLM is unavailable.
- Marking a context-inferred gloss on the Study card or changing the card front,
  representative-sentence selection, or morphology/IPA presentation.
- Multi-source dictionary imports or a redistributed combined dataset.
- Fixing the German separable-particle misparse in analysis, or turning a
  `lemma_mismatch` into an automatic correction.
- Dropping the lemma `translation` field or changing the configured model or its
  reasoning setting.

## Acceptance criteria

- [x] Every preparation of a word's Study material uses the LLM without a
      consent checkbox; Reading works when preparation cannot. Provider failures
      never yield a dictionary-only result.
- [x] One call per item returns whole-sentence translation and one brief,
      context-specific gloss; one meaning rather than a concatenated sense list.
- [x] Candidate evidence includes source/version, candidate IDs and text;
      bounded retrieval can expose a relevant sense without implying additional
      independent source confirmation.
- [x] References to unknown candidate IDs and malformed/unsupported gloss
      responses are rejected; a valid unresolved item is omitted.
- [x] Glosses are citation-form equivalents of the lemma's sense: verbs as
      "to …", nouns singular without an article, adjectives in base form; equal
      to the lemma translation unless the sense differs; no definition paraphrase;
      no sentence inflection, number or arguments (#2325).
- [x] An unresolved response omits the word with the meaning reason;
      malformed `unresolved_kind` values are rejected and a stray kind beside a
      resolved Gloss is discarded (#2325).
- [x] A `lemma_mismatch` response moves Study material preparation to the
      word's next sentence, and the rejected sentence is never sent again for
      the word in the same analysis run; the meaning omission applies once no
      sentence is left or three provider calls are spent (#2723).
- [x] The prompt contract version is bumped from
      `translation-v15-short-handles`, and the encoded request states the
      citation-form rule, the gloss/translation relationship and the
      `lemma_mismatch` instruction (#2325).
- [x] Review gate: an operator review command runs the frozen case set and
      rubric against the configured provider, outside CI, and its dated report
      is committed under `doc/reviews/`. The new prompt version ships only when
      it keeps every protected win (*palazzo* → "apartment building",
      *schießen* → "to gush out"), produces no definition paraphrase and no
      sentence-inflected Gloss, and returns `lemma_mismatch` for the
      *fernsehen* case. This replaces the original reviewed-sample criterion,
      which was never completed (#2325). v17 passed in the
      [2026-11-09 re-run](../reviews/contextual-gloss-v17-2026-11-09-rerun.md)
      (#2354).
- [x] The English target alignment covers only the target's own words, under
      `translation-v22-target-only-alignment`; existing Study material is not
      re-prepared (#3583, ADR 0174). v22 passed the
      [Gloss review](../reviews/contextual-gloss-v22-2026-12-09.md) on drafted
      verdicts awaiting operator confirmation, and the
      [German highlight-width review](../evidence/german-highlight-width-review-2026-12-09.md)
      found over-wide highlights falling from 5 to 0 of 50 on the same words,
      with the miss rate unchanged; its main run stored 2 empty highlights
      against 0, which repeat runs attribute to variance.

## Sources and prior contracts

- [ADR 0064: Built-in dictionary enrichment provider](../adr/0064-dictionary-enrichment-provider.md)
- [ADR 0069: LLM sense selection and fallback gloss](../adr/0069-llm-sense-selection-and-fallback-gloss.md)
- [ADR 0071: Deck specification versus presentation](../adr/0071-decouple-deck-data-from-presentation.md)
