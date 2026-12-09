# ADR 0174: The modern contextual Gloss aligns only the target's own English words

Status: **Accepted; implemented (#3583)**; amended by [ADR 0176](0176-learned-meaning-agreement-target-only-alignment.md) (the learned-meaning agreement aligns only the target's own words) · Date: 2026-12-09 · Author: Justin + OpenCode

Amends [ADR 0080](0080-llm-proposed-english-target-alignment.md)'s provider
instruction for the modern contextual-Gloss contract. ADR 0080's validation,
its optional emphasis, its no-provider-markup rule and its rule that old
results are never rewritten stay in force. Decided in
[#3583](https://github.com/justin-hayes/mouseion/issues/3583), following the
[#2800 German review](../evidence/german-highlight-width-review-2026-12-08.md).

## Context

The modern contextual-Gloss contract prepares Study material for every modern
Study language: German, Italian, Modern Greek and French. Its English target
alignment (`sentence_translation_targets`) followed ADR 0080: "identify only
the smallest meaning-bearing words or phrases corresponding to the supplied
target". The validator checks that an alignment is safe: each excerpt occurs
exactly once, in order, and the alignment is not the whole sentence. It cannot
check width.

#2779 gave the Ancient Greek and Latin evidence-assisted pass contracts a
tighter rule after a Greek run highlighted "with three hundred Greek hoplites"
for ἔχων: identify only the English words that render the target itself, never
its subject, object, complements or modifiers, and highlight only a function
word when the English renders the target with one. #2800 measured the modern
contract on 50 German words. 41 highlights were tight, 4 took in an object,
modifier or expletive subject ("seeking salvation", "consisted almost
exclusively of", "his territory", "it came to"), 1 missed the target and 4 added
only an article.

#3582 starts emphasising the English target alignment on every Study card, so
learners will see these spans once it ships.

## Decision

1. **The modern contract adopts #2779's rule, worded as the Greek and Latin
   contracts word it.** `sentence_translation_targets` identifies only the
   English words that render the target itself, never its subject, object,
   complements or modifiers. Where the English renders the target with a
   function word, only that word is highlighted; the example is
   language-neutral ("with" for a participle meaning "having"), because the
   contract serves four languages. Articles are not forbidden: English needs
   some ("the rich", "the Middle Ages"). The instruction to return an empty
   array when no alignment is reliable is kept. The Gloss wording is unchanged.
2. **It ships as a new prompt version, `translation-v22-target-only-alignment`.**
   v18 to v21 are Greek and Latin pass versions, so the modern contract skips
   to v22. The provider version changes with it, so v17's cached enrichment
   results are never reused for a new call.
3. **Only new Study material uses v22. Existing rows are not re-prepared.** No
   migration, backfill or invalidation follows the version change, and the
   Study material worker does not compare a stored row's version with the
   current one. Re-preparing would re-run the whole contextual-Gloss call,
   which could change the Learned meaning of a word already in study, to fix a
   highlight that, in #2800, always still contained the target's rendering.
   This overrides #2800's recommendation to re-prepare cached results. A word's
   v17 highlight lasts until its Study material is next prepared, for example
   after an Analysis update; once the word is Mature, its reviews move to
   Review contexts (ADR 0157), which this decision does not change (§4).
4. **Review contexts are not covered by this decision.** They are prepared by
   the learned-meaning agreement contracts (`fluency-agreement-v2` and
   `fluency-agreement-source-evidence-v2`), not the contextual-Gloss contract.
   Those contracts ask for excerpts that "identify only the target word", and
   their payloads are pinned by recorded provider assessments. Changing them
   needs its own measurement and assessment. Until then, a Mature word's
   reviews show alignments under that rule, not v22's, so v22 does not by
   itself narrow what Mature reviews show.
5. **The validator is unchanged, and no length cap is added.** #2800 showed
   that two-word highlights include tight ones ("after all") as well as
   over-wide ones, so a cap cannot stand in for the rule.

## Consequences

- The [v22 Gloss review](../reviews/contextual-gloss-v22-2026-12-09.md) found
  no Gloss regression against v17. The
  [v22 highlight-width review](../evidence/german-highlight-width-review-2026-12-09.md)
  ran v22 and v17 on the same 50 German words and sentences. Over-wide
  highlights fell from 5 to 0 and article-only additions from 3 to 0. The miss
  stayed at 1 (*dazu*). The main run stored 2 empty highlights against the
  control's 0, both from the validator's uniqueness rule; repeat runs of those
  two words emptied them less often under v22 than under v17, and that
  reading was accepted.
- Italian, Modern Greek and French highlights change under the same rule but
  were not measured separately.
- Study material prepared before v22 keeps its v17 highlights, so learners
  will see both widths for a while.

## Alternatives considered

- **Re-prepare existing Study material under v22.** Rejected: it would risk
  changing Learned meanings to fix highlights that still contain the target.
- **German-only wording.** Rejected: the contract is shared, and #2779's rule
  is not specific to any language.
- **A length cap in the validator.** Rejected, as #2800 showed.
