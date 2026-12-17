# ADR 0150: A target inside a Multiword token anchors to its written form

Status: **Accepted; implemented (#3080); §3 amended by [ADR 0198](0198-a-card-anchors-on-its-own-occurrence.md)** · Date: 2026-12-01 ·
Author: Justin + OpenCode

Amends the token-anchor decision of
[ADR 0102](0102-french-language-support.md), which accepts an anchor only when
the sentence text at the token's span equals the target.

## Context

ADR 0102 anchors a target that the word-bounded matcher cannot find on the
first persisted token whose surface equals it, and accepts the anchor only when
the sentence text at that token's span, cleaned the same way, equals the target.
That check rejected the words of a contraction on purpose: they all carry the
whole written token's span, so the slice never equals one of them.

Multiword tokens are now persisted (#3039): *zum* is the Multiword token of the
words *zu* and *dem*; Italian *dirglielo* is the token of *dire*, *gli* and
*lo*. A learner studies the word *dire*, and its sentence reads *dirglielo*. Under
ADR 0102 that sentence is rejected for a target that is "not present as a word",
although the sentence is a good example of it.

## Decision

1. A target that is a word inside a Multiword token anchors to the **whole
   written form** of that token. The span is the token's span, and it is
   accepted only when the sentence text at that span equals the token's written
   form. A stale or inconsistent span is still rejected.
2. The word stays the target. The Study item, the meaning request, the stored
   target word and Fluency use the word (*dire*); the written form is carried
   separately and used only to anchor the sentence and to bold it on the card.
   The card marks the written form once, not each of its words.
3. The rest of ADR 0102 stands: the word-bounded matcher runs first and keeps
   every span it already finds, so German and Greek results are unchanged; the
   first matching token in sentence order anchors; a sentence with no persisted
   Multiword tokens, or analysed before they were stored, keeps its previous
   result, including the rejection of a word whose span is its token's.

   > **Amended by [ADR 0198](0198-a-card-anchors-on-its-own-occurrence.md)
   > (2026-12-17).** A card anchors on the scored occurrence's own persisted
   > token span. It no longer anchors on the first word-bounded match or the
   > first matching token in sentence order. Decision 1 applies to that
   > occurrence: a word inside a Multiword token anchors to its token's written
   > form. An occurrence located by its span resolves to the first word at
   > that span, as the section below defines. The first-match rules remain
   > only as the fallback for an occurrence with no persisted offsets, and
   > German and Greek results change where a surface recurs. Implementation
   > follows.

## Alternatives considered

- **Store the written form as the card's target word.** Rejected: the meaning
  request would name *dirglielo* where the dictionary looks up *dire*, and
  Fluency would store a form the word never took.
- **Store the written form beside the target word.** Rejected: it needs a
  column to recover what the sentence and its Multiword tokens already say when
  a card is shown.

## Consequences

- Sentences that contain a word only inside a Multiword token become eligible
  Representative sentences, in every language that has such tokens.
- A target word that is not part of a Multiword token still has to equal the
  sentence text at its span, as before.
- The written form appears only in the sentence a card shows; nothing stored
  about the word changes, so no schema change is needed.

## A span decision applies to the span's first word

A Lemma correction or Occurrence exclusion is stored against its occurrence's
source document and span. The words of a Multiword token share that span, so a
decision on one of them (*dire* in *dirglielo*) used to match every word of the
token: the correction failed when it was written, and an exclusion made every
later Browse count rebuild and Analysis-update publication fail. This is older
than #3039, which only makes such spans common.

Without a schema change, a decision on a span applies to exactly one word: the
**first word at that span**, the one with the lowest token ordinal. Every other
word at the span carries no decision. The rule reads only the token ordinal, so
no vocabulary eligibility test enters SQL ([ADR 0087](0087-vocabulary-counts-come-only-from-selection.md)).
Selection (`selection.Project`), the Browse and Idiom count projections, the
write and delete of a decision, Lemma review, Sentence study, the Concordance,
Lookups, Study and decision carry-over all apply it. A decision on any other
word at a shared span cannot be written. A span with one word is its own first
word, so nothing changes outside shared spans.

The first word is the one a learner can study in every known case. In Italian
clitic verbs (*dirglielo*, *dammi*) the verb comes first and the clitics
follow. Contractions (German *zum*, French *du*, Italian *della*) are a
preposition and an article, so none of their words is eligible vocabulary and a
decision on any of them changes no count.
