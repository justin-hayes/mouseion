# Fluency agreement payload assessment (German)

Status: **Recorded** · 2026-11-26 · Justin approved the `fluency-agreement-v2`
payload for German, for personal use of the locally produced Study surface.

Ticket: #2702 (Study: Fluency for mature words), spec #2691, ADR 0134 §7,
ADR 0133 ("Each language needs its own provider payload assessment for each
payload kind. Justin reviews each one before anything is sent.").

## Why an assessment is needed

Fluency asks the configured provider whether another occurrence of a mature
word uses the meaning the learner already knows for it. The request therefore
sends one thing no recorded payload sends: the **learned meaning**, the short
English Gloss the same provider gave the word when the learner first saw it.
That makes it a new payload kind, `fluency-agreement`. The existing German
contextual Gloss payload is not assessed (a payload that is not assessed does
not consult the gate), but this one is, because it carries a value derived from
the learner's own study record.

## The payload

Transport: the configured OpenAI-compatible Chat Completions endpoint, the same
one prepared decks and Study material use. One request per occurrence, sent
only by the study job package, never by a page request.

The user message carries exactly these fields, in this order (pinned in
`enrichment.FluencyAgreementPayloadFields`):

| Field | Value |
| --- | --- |
| `item_id` | the constant handle `f1` |
| `language` | `de` |
| `target_language` | `en` |
| `canonical_lemma` | the word's lemma |
| `upos` | its part of speech |
| `target_word` | the word as it appears in the sentence |
| `example_sentence` | one sentence of a Book in the learner's library |
| `learned_meaning` | the word's learned meaning (a short English Gloss) |

The system prompt is `fluency-agreement-v2` (`fluencyAgreementSystemPrompt` in
`internal/enrichment/fluency_agreement.go`). It asks one question: does the word
in this sentence have the meaning in `learned_meaning`? It returns a `reason`,
a contextual Gloss, a sentence translation and a target alignment, all required
for every answer. The reason is one of `same-meaning`, `different-meaning`,
`idiomatic`, `not-this-lemma` or `undefendable`. The field set sent is the one
above, unchanged from `fluency-agreement-v1`; only the prompt and the answer
shape differ (v1 returned a boolean `uses_learned_meaning`). Only
`same-meaning` is ever shown. The other answers are kept with their reason,
Gloss and translation as evidence of the word's other meanings; that data
comes from the provider's answer and is not sent anywhere.

## What is not sent

No learner identity, username or account data. No Book title, author or
identifier. No review history, grades, Fluency responses or schedule. No Known
or Reserved vocabulary. No passage context beyond the one sentence. No lexical
discriminator. The sentence is library text the existing German payload already
sends for the same word.

## What is new compared with the recorded German payload

Only `learned_meaning`. It is text the provider itself produced for the word,
echoed back; it reveals that the learner has this word in study, which the
existing Study material request already implies for the same word.

## Disposition

Approved for personal use of the locally produced Study surface, for German
only, with the provider, prompt contract (`fluency-agreement-v2`) and field set
pinned as above. Recorded on 2026-11-26 in `fluencyAgreementAssessment`
(`internal/enrichment/provider_assessment.go`) and proved by
`TestFluencyAgreementAssessmentIsRecordedForGermanOnly`.

A changed prompt, provider or field set fails closed again until it is
re-recorded, and so does any other language.

## Addendum, 2026-12-09: `fluency-agreement-v3`

Status: **Recorded** · 2026-12-09 · Justin approved `fluency-agreement-v3` for German in PR
[#3602](https://github.com/justin-hayes/mouseion/pull/3602) · ticket
[#3596](https://github.com/justin-hayes/mouseion/issues/3596), spec #3594.
[#3595](https://github.com/justin-hayes/mouseion/issues/3595) measured this
contract on real Review-context preparation and found two over-wide German
highlights in 53 answers; [ADR 0176](../adr/0176-learned-meaning-agreement-target-only-alignment.md)
adopts #2779's target-only alignment rule as `fluency-agreement-v3`. This
addendum asks for the same disposition, for German only, under the new prompt
version.

The symbols in the base document have since been renamed. The prompt is
`learnedMeaningAgreementSystemPrompt` in
`internal/enrichment/learned_meaning_agreement.go`, the record is
`learnedMeaningAgreementAssessment` in
`internal/enrichment/provider_assessment.go`, and the test is
`TestLearnedMeaningAgreementAssessmentIsRecordedForGermanOnly` in
`internal/enrichment/learned_meaning_agreement_test.go`.

**What changed in the system prompt.** One rule; nothing else in the prompt
changed. The old alignment instruction:

> sentence_translation_targets is an ordered array of exact plain-text
> excerpt(s) from sentence_translation that identify only the target word; use
> an empty array when no reliable alignment exists.

is replaced by the modern contextual-Gloss contract's rule, worded as v22
words it (#3583):

> sentence_translation_targets is an ordered array of exact plain-text
> excerpt(s) from sentence_translation that identify only the English words that
> render the target itself, never its subject, object, complements or modifiers;
> use one excerpt for a contiguous phrase, multiple excerpts only for a
> confident discontinuous correspondence, and an empty array when no reliable
> alignment exists. Where the English renders the target with a function word
> (for example "with" for a participle meaning "having"), only that word is
> highlighted.

The v22 prompt follows that with "Do not include the whole sentence or unrelated
words."; this prompt does not, because the alignment validator already rejects a
whole-sentence excerpt and the ticket sets out the rule and the function-word
sentence only.

The example word is fixed prompt text, not learner data. It is language-neutral
because the contract serves German, Italian, Modern Greek and French. Articles
are not forbidden, and the instruction to return an empty array when no
alignment is reliable is kept. The reason, Gloss and sentence-translation
instructions are unchanged.

**Unchanged.** The field set is the same eight fields and the answer shape is
the same five fields. The transport is the configured OpenAI-compatible Chat
Completions endpoint. `TestGermanAgreementSharesTheAlignmentRule` and
`TestLearnedMeaningAgreementRequestStatesTheAlignmentRule` prove the rules above
are in the prompt and the old instruction is gone;
`TestLearnedMeaningAgreementRequestSendsOnlyTheAssessedFields` proves the field
set.

**Nothing new is transmitted.** The request carries the same fields from the
same sources. No learner identity, Book title, review history, passage context
or lexical discriminator is added. The only new text is the fixed
system-prompt wording quoted above.

**Disposition.** The disposition above, for German only, with the
provider, the new prompt version (`fluency-agreement-v3`) and the unchanged
field set pinned in `learnedMeaningAgreementAssessment`
(`internal/enrichment/provider_assessment.go`, ticket #3596). The gate refuses
`fluency-agreement-v2`, which this addendum supersedes.

**Runtime effect once recorded.** The version change and this record land in the
same PR, so the gate never refuses v3 on `main`: Review-context preparation for
German continues, and each new Review context sends the v3 prompt. Existing
Review contexts are not re-prepared, so they keep their v2 alignments; there is
no migration, backfill or invalidation.
