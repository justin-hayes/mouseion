# ADR 0176: The learned-meaning agreement aligns only the target's own English words

Status: **Accepted; implemented for both contracts (#3596 and [#3597](https://github.com/justin-hayes/mouseion/issues/3597))** · Date: 2026-12-09 · Author: Justin + OpenCode

Amends [ADR 0174](0174-modern-contextual-gloss-target-only-alignment.md) §4's
carve-out for Review contexts and [ADR 0080](0080-llm-proposed-english-target-alignment.md)'s
alignment instruction for the learned-meaning agreement contracts. ADR 0080's
validation, its optional emphasis, its no-provider-markup rule and its rule that
old results are never rewritten stay in force. Decided in
[#3596](https://github.com/justin-hayes/mouseion/issues/3596), following the
[#3595 Review-context measurement](../evidence/german-review-context-alignment-width-2026-12-09.md).

## Context

Mature words' reviews are prepared from Review contexts, and Review contexts are
prepared by the learned-meaning agreement contracts, not the contextual-Gloss
contract (ADR 0157). The modern agreement contract (`fluency-agreement-v2`)
serves German, Italian, Modern Greek and French; the source-evidence variant
(`fluency-agreement-source-evidence-v2`) serves Ancient Greek and Latin. Both
prompts still asked for `sentence_translation_targets` that "identify only the
target word", ADR 0080's old shape. ADR 0174 §4 left them unchanged and named
itself incomplete on that point: a Mature word's reviews showed alignments under
the old rule while new Study material showed v22's narrower ones.

#3595 measured the modern contract on 50 German words and 53 provider answers in
real Review-context preparation. 51 alignments were tight, 2 over-wide (a passive
auxiliary for *verbreiten*, a neighbouring modifier for *kraft*), and there were
no misses and no empty alignments. The contract was already narrow, but the two
over-wide highlights were exactly the shapes #2779's rule removes.

## Decision

1. **Both agreement contracts adopt #2779's rule, worded as the modern
   contextual-Gloss contract words the rule.** `sentence_translation_targets`
   identifies only the English words that render the target itself, never its
   subject, object, complements or modifiers. Where the English renders the
   target with a function word, only that word is highlighted; the example is
   language-neutral ("with" for a participle meaning "having"), because the
   modern contract serves four languages. Articles are not forbidden. The
   instruction to return an empty array when no alignment is reliable is kept.
   The reason, Gloss and sentence-translation instructions and the payload
   fields are unchanged. The v22 prompt follows the rule with "Do not include
   the whole sentence or unrelated words."; the agreement prompts do not carry
   that sentence, because the alignment validator already rejects a
   whole-sentence excerpt and the change is scoped to the rule and the
   function-word sentence.
2. **The modern contract ships as `fluency-agreement-v3`; the source-evidence
   variant as `fluency-agreement-source-evidence-v3`.** The two contracts have
   separate version sequences, so each change is reviewed and recorded on its
   own.
3. **German's re-recorded provider assessment lands in the same change.** The
   record pins v3, keeps its field list and disposition, and names #3596. The
   gate fails closed on a version mismatch: if the prompt moved to v3 while the
   record still pinned v2, the gate would refuse v3 and Review-context
   preparation would stop, so prompt and record land together. The
   source-evidence variant keeps its own records, re-recorded under #3597.
4. **Only new Review contexts use v3. Existing contexts are not re-prepared.**
   No migration, backfill or invalidation follows the version change, and the
   Review-context worker does not compare a stored context's version with the
   current one. Re-preparing would re-run the whole agreement call to fix a
   highlight that always still contained the target's rendering, and could
   change an answer already stored as evidence.
5. **The validator is unchanged, and no length cap is added.** As in ADR 0174,
   two-word highlights are not reliably over-wide and a cap cannot stand in for
   the rule.

## Consequences

- The [v3 Review-context measurement](../evidence/german-review-context-alignment-width-v3-2026-12-09.md)
  ran v3 and v2 on the same 50 German words and sentences, on the same restored
  copy. Over-wide highlights went from #3595's 2 of 53 to 1 of 53; the miss rate
  and the empty-alignment rate stayed at zero under both versions. The run's
  single over-wide highlight (*kraft*) was shared with the v2 control. In five
  repeats *kraft* narrowed under v3 but not under v2, so the rule moves the
  modifier case at the margin rather than deterministically. The effect is
  small, as #3595 predicted.
- The modern agreement contract is shared by German, Italian, Modern Greek and
  French, but only German's payload assessment is recorded, so only German
  Review contexts are prepared under v3. No other language's assessment is
  recorded here, and recording one is out of scope for #3594.
- A Review context prepared before v3 keeps its v2 highlight until the next
  context for that word is prepared, so learners will see both widths for a
  while.
- The source-evidence variant's change landed in
  [#3597](https://github.com/justin-hayes/mouseion/issues/3597) and is verified
  by tests only: the deployment has no Greek or Latin Books to measure against.

## Alternatives considered

- **Change the wording without a new prompt version.** Rejected: the recorded
  assessment pins the prompt contract, and a silent wording change would send a
  different payload under a reviewed version.
- **German-only wording.** Rejected: the modern contract is shared, and #2779's
  rule is not specific to any language.
- **Re-prepare existing Review contexts under v3.** Rejected: it would re-run a
  whole agreement call to fix a highlight that already contained the target, and
  could change answers already stored as evidence.
- **A length cap in the validator.** Rejected: a two-word highlight can be tight
  ("an end") or over-wide ("armed forces"), so width alone cannot decide.
