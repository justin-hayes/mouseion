# ADR 0198: A card anchors on its own occurrence

Status: **Accepted** · Date: 2026-12-17 · Author: Justin + OpenCode

Tracked by [#3959](https://github.com/justin-hayes/mouseion/issues/3959).
Amends the target-anchoring section of
[ADR 0102](0102-french-language-support.md#target-anchoring-anchor-on-persisted-token-offsets)
and reverses its rejected alternative "Anchoring on token offsets first, for
every target"; amends §3 of
[ADR 0150](0150-a-target-inside-a-multiword-token-anchors-to-its-written-form.md)
and decision 5 of [ADR 0148](0148-named-entities-from-the-analysis.md).
Changes no schema.

## Context

Study prepares a card from one **scored occurrence**: a token of a Read
sentence that passed the identity check, the Named-entity veto and the
sentence-quality gate. Its material, Review context and Production sentence
store that occurrence's corpus, sentence ordinal and token ordinal.

The card does not bold that occurrence. It bolds the first match of the
target's surface in the sentence. ADR 0102 defined the anchor that way: the
word-bounded matcher (`textmatch.FoldedWordSpan`) runs first, and only when it
finds nothing does the first persisted token, in sentence order, whose cleaned
surface equals the target anchor. ADR 0150 §3 kept both rules. ADR 0102 rejected
anchoring on token offsets first only because it could change German and Greek
results where a surface recurs. Those changed results are the fix.

The Italian, French and Greek parity probes
([#3872](https://github.com/justin-hayes/mouseion/issues/3872),
[#3898](https://github.com/justin-hayes/mouseion/issues/3898),
[#3926](https://github.com/justin-hayes/mouseion/issues/3926)) found that the
first match bolds the wrong word:

- the second *posto*, *livre* or *tour* is scored, and the first one is
  bolded;
- the name *Rosa* is bolded for the word *rosa*;
- *Sera* in *Corriere della Sera* is bolded for *sera*;
- the name *Boulanger* is bolded for *boulanger*.

Two first-match rules exist today, and they can disagree with each other as
well as with the scored occurrence. Card rendering uses the webapp's
`markTarget`, a case-sensitive word-bounded search. Scoring and the Named-entity
veto use `sentencequality.AnchorSpan`, which is case-folded.

ADR 0148 decision 5 says a word inside a Named entity is never a
representative sentence's target. Because the card bolds the first match, Study
had to add a workaround (`targetAnchorInsideNamedEntity`): it vetoes a sentence
when the first-match anchor lies inside a Named entity, even when the scored
occurrence does not. That veto discards good sentences: in a sentence with the
name *Rosa* followed by the word *rosa*, the word can never be chosen.

## Decision

1. **A card anchors on its own occurrence.** The anchor of a word's card is the
   persisted token span of the occurrence its material, Review context,
   Production sentence or Study report stores: the token at that corpus,
   sentence ordinal and token ordinal. Its offsets are document-absolute
   Unicode code points, taken relative to the sentence's persisted start offset
   and converted to byte offsets in the sentence text the card shows, as ADR
   0102 converts them. The card's sentence is the trimmed source sentence, so
   the conversion accounts for any leading whitespace that trimming removed.
   No other occurrence of the same surface is ever anchored, whatever its case
   or position.
2. **The span is verified.** The anchor is accepted only when the sentence text
   at that span, cleaned with `CleanLexicalSurface`, case-folds equal to the
   occurrence's surface. That check still rejects stale or inconsistent
   offsets.
3. **ADR 0150's Multiword-token rule applies to the own occurrence.** When the
   occurrence's token is a word inside a Multiword token, the anchor is that
   Multiword token's span. It is accepted only when the sentence text there is
   the token's written form (*dire* anchors to *dirglielo*). The word stays the
   target (ADR 0150 §2), and the card marks the written form once.
4. **ADR 0150's first-word-at-a-span rule applies to an occurrence located by
   its span.** An occurrence reference carried by its unit and span, such as a
   Study report's source or a decision carried across an Analysis update (ADR
   0126), resolves to the first word at that span: the word with the lowest
   token ordinal. The words of a Multiword token share one span, so they share
   one anchor, the written form.
5. **Surface matching is only the fallback.** The ADR 0102 matcher (the
   word-bounded match, then the first matching token, then the written form)
   runs only when the occurrence has no persisted offsets. That covers a
   sentence with no persisted tokens, a token whose offsets are unknown, and,
   when a card is shown, a sentence or token that can no longer be read. If the
   occurrence has offsets that fail decision 2's check, it does not fall back
   to surface matching, because that would anchor another occurrence. While
   Study prepares material, the occurrence is "target not present as a word"
   and is rejected. When a card is shown, the card renders without a bold
   target, as a card whose target is not found does today.
6. **The same anchor decides everywhere.** One function in
   `sentencequality`, given the sentence and the occurrence's token ordinal,
   returns the anchor under decisions 1–5. It replaces the surface-only
   `AnchorSpan`/`targetSpan` path for every caller that knows its occurrence:
   the sentence-quality "target present" check, the Named-entity check, and
   every surface below that bolds a target. Callers with no occurrence keep
   the surface matcher as their fallback.
7. **ADR 0148 decision 5 uses the own anchor; the first-match veto is
   retired.** A sentence is vetoed for a word's card when the occurrence's
   own word is inside any Named entity, or when the occurrence's own anchor
   overlaps any entity word. The written form counts as the anchor when the
   word sits inside a Multiword token. `targetAnchorInsideNamedEntity`'s
   first-match veto is removed: a name elsewhere in the sentence that shares
   the target's surface no longer vetoes it. When this ADR's decision 5 falls back
   to surface matching, the fallback anchor is the one checked, so a card can never bold part of a name.

### Surfaces that anchor a target

The implementation ticket covers each surface listed here. The first group
bolds a target by surface today and must move to the occurrence's own anchor.

- **Study card front and answer** (`newStudyCardView` → `newCardFace` →
  `markTarget`, then `markCardSentence` → `markMultiwordCard` /
  `markWrittenForm`, in `internal/webapp/study.go`). This covers a new word's
  introduction, a review that shows its Introducing material, and a
  Review-context card, which marks its own context's occurrence
  (`card.Context`). `markWrittenForm` searches for the written form's text and
  must anchor on the Multiword token's span instead.
- **Production card** (`presentStudyProductionCard`,
  `newStudyProductionCardView` and `productionFrontSegments` in
  `internal/webapp/study_production.go`). The blank covers the anchored span.
  `blankableProductionSentences` decides whether a sentence can be blanked
  with the same anchor, so the blank never covers a different word from the
  one the answer reveals.
- **Study reports**: the reports list (`studyReportEntry` in
  `internal/webapp/study_reports.go`, rendered at `study.templ`'s report
  entry) and the reported card shown for Undo (`loadReportedCard`'s face).
  Both call `markTarget(report.Sentence, report.TargetWord)`. They must anchor
  on the report's source occurrence (`StudyReport.Source`), and Undo must apply
  the Multiword-token marking that the live card applies.
- **The card's forms line** (`loadCardForms` in
  `internal/webapp/study_forms.go`). It sends the bolded text as the
  dictionary lookup's target word. Once anchoring changes, that text is the
  occurrence's own surface.
- **Several-token marks**: a separable verb's verb and particles, and an
  Italian Full lemma's verb and clitics (`markSeparableCard` / `markSeparable`
  / `tokenSpan`), and an Idiom's matched words (`markIdiomCard` /
  `markIdiom` / `segmentMarked` in `internal/webapp/study_idiom_card.go`). They
  already store their token ordinals (`MatchedTokenOrdinals`), but they find
  each one by searching the sentence for its surface text. They must mark each
  stored ordinal's own persisted span under decisions 1–3. Their surface
  search (an Idiom's `idiomForms` of the target word, and the reported Idiom
  card) remains only the fallback.
- **Study preparation** (`internal/study/worker.go`: `scoreOccurrence`,
  `pinnedSentence` for a refresh's pinned occurrence, and
  `targetInsideNamedEntity`). The
  sentence-quality gate's "target present" check
  (`sentencequality.ScoreSentenceQuality` → `scoreTargetQuality` →
  `targetIndex`) and the Named-entity check take the occurrence's token
  ordinal and use decision 6's anchor. Idiom material
  (`internal/study/idiom_material.go`) passes its first matched token's
  ordinal in the same way.
- **The probe companions** (`internal/sentencequality/*_golden_test.go`). They
  assert `AnchorSpan`'s first-occurrence result and skip surfaces that occur
  more than once in a sentence. They must assert the scored occurrence's own
  anchor, including the repeated *posto*, *livre* and *tour* and the
  *Rosa*/*rosa*, *Sera*/*sera* and *Boulanger*/*boulanger* cases above.

These surfaces already anchor on the occurrence's own position and need no
change:

- **Concordance** rows and their expanded context
  (`concordanceSentenceParts` and `concordanceContextText` in
  `internal/webapp/concordance.templ`). They mark the occurrence's own
  sentence-relative code-point offsets.
- **Sentence study** (`sentenceStudyTarget` and `sentenceStudyEmphasised`). It
  emphasises by the occurrence's own target ordinal, through
  `TargetThroughOrdinal`.

These surfaces bold nothing, and the ticket leaves them as they are:

- **Exports.** No current export bolds a target. The APKG card and deck export
  that ADR 0102's "card export" wording names is retired (ADR 0136). The
  CoNLL-U analysis export (`internal/conllu`) writes tokens, not a target.
- **Enrichment requests** (`internal/enrichment`) name the target by surface
  with the sentence. They mark nothing in the source sentence. A repeated
  surface there is a separate question, outside this ADR.
- **GDEX's target set** (`gdexTargetIndices`) counts every token of the
  target's surface. It exempts those tokens from deictic penalties and bolds
  nothing.

## Consequences

- A card bolds the word Study scored, in every language. German and Greek
  cards whose target surface recurs, or matches a name, now bold a different
  token than before. ADR 0102 rejected this change to keep those results
  stable. It is now intended.
- Sentences that the first-match veto rejected become eligible when their
  scored occurrence is outside every Named entity. Preparing new material
  applies this. Material and Review contexts that are already prepared keep
  their stored occurrence and are re-anchored when shown.
- A stored occurrence whose offsets no longer verify renders without bold
  rather than bolding another word.
- No schema change: every card source already stores its occurrence's corpus,
  sentence and token ordinals, and the tokens' offsets are already persisted.
- Selection, Browse counts and Lookups do not change. The ADR changes which
  span is marked, and which sentences the Named-entity veto rejects.

## Alternatives considered

- **Keep first-match anchoring and widen the Named-entity veto.** Rejected:
  that is today's workaround. It still bolds the wrong *posto*, and it discards
  sentences whose scored occurrence is a good example.
- **Count earlier equal surfaces to find the Nth match** (as `tokenSpan` does
  for separable marks). Rejected: the persisted offsets are exact, while
  surface counts drift with case, elision and Multiword tokens.
- **Store the anchor's character offsets on the material.** Rejected: the
  token ordinal already identifies the occurrence, and its offsets are
  persisted with the corpus. A new column would duplicate them.
