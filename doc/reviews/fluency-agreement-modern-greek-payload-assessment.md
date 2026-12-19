# Fluency agreement payload assessment (Modern Greek)

Status: **Awaiting disposition** · Justin has not yet reviewed the
`fluency-agreement-v3` payload for Modern Greek. Until this is recorded, no
Modern Greek Review context is prepared and every Mature Modern Greek review
keeps its introducing sentence.

Ticket: to be filed. ADR 0133 ("Each language needs its own provider payload
assessment for each payload kind. Justin reviews each one before anything is
sent."), ADR 0134 §7, ADR 0157 §7, ADR 0176. The German record this follows is
[fluency-agreement-payload-assessment.md](fluency-agreement-payload-assessment.md).

## Why an assessment is needed

A Mature word's review rotates through Review contexts: other sentences in the
Corpus where the word has its Learned meaning (ADR 0157 §3). To find one, the
Review-context job asks the configured provider, one occurrence at a time,
whether the word in that sentence has the meaning the learner learned. The
request sends the **learned meaning**, a value derived from the learner's own
study record, so it is an assessed payload kind, `fluency-agreement`, and the
gate refuses it for every language without its own record
(`TestLearnedMeaningAgreementAssessmentRecordedLanguages`).

Modern Greek is refused today. On the local install, 223 Mature Modern Greek
words have no Review context, and every `study_prepare_review_context` job for
Modern Greek completes without sending anything
(`internal/study/review_context.go`, `wordGate`).

## The payload

Modern Greek (`el`) uses the modern card policy (`cardpolicy.For`), so it sends
the same payload as German, with the same prompt and field set. The transport
is the configured OpenAI-compatible Chat Completions endpoint, the one Study
material uses. One request is sent per occurrence, only by the Study job
package, never by a page request.

The user message carries exactly these fields, in this order (pinned in
`enrichment.LearnedMeaningAgreementPayloadFields`):

| Field | Value |
| --- | --- |
| `item_id` | a constant handle |
| `language` | `el` |
| `target_language` | `en` |
| `canonical_lemma` | the word's lemma |
| `upos` | its part of speech |
| `target_word` | the word as it appears in the sentence |
| `example_sentence` | one sentence of a Book in the learner's Corpus, from its Read text |
| `learned_meaning` | the word's Learned meaning (a short English Gloss) |

The system prompt is `fluency-agreement-v3`
(`learnedMeaningAgreementSystemPrompt` in
`internal/enrichment/learned_meaning_agreement.go`), as described in the German
record and its 2026-12-09 addendum. It names no language; its fixed example
word is language-neutral prompt text, not learner data. The answer is a
`reason` (`same-meaning`, `different-meaning`, `idiomatic`, `not-this-lemma` or
`undefendable`), a contextual Gloss, a sentence translation and a target-only
alignment. Only `same-meaning` is ever shown; the other answers are kept with
their reason as evidence and are not sent anywhere.

## What is not sent

No learner identity, username or account data. No Book title, author or
identifier. No review history, grades or schedule. No passage context beyond
the one sentence. No lexical discriminator.

## What is new compared with what Modern Greek already sends

Only `learned_meaning`. Modern Greek Study material already sends the
configured provider the lemma, part of speech, target word and a library
sentence for the contextual Gloss (that payload is not assessed and does not
consult the gate). The learned meaning is text the same provider produced for
the word, echoed back. It reveals that the learner has this word in study,
which the existing Study material request already implies for the same word.

This is not the Ancient Greek record. `grc` is a source-evidence language with
its own payload kind, `LearnedMeaningAgreementSourceEvidencePayload` (#3597),
which adds LSJ sense definitions; that record does not cover `el`, and this one
would not cover `grc`.

## Disposition

_Not recorded._ If approved: approved for personal use of the locally produced
Study surface, for Modern Greek, with the provider (`openai-compatible`), prompt
contract (`fluency-agreement-v3`) and field set pinned as above.

**Recording it** adds `modernGreekLearnedMeaningAgreementAssessment` (kind
`LearnedMeaningAgreementPayload`, language `el`) to `ProviderAssessments()` in
`internal/enrichment/provider_assessment.go`, with the ticket on which the
disposition is recorded, and moves `el` in
`TestLearnedMeaningAgreementAssessmentRecordedLanguages` from
`learnedMeaningAgreementRefusedLanguages` to
`learnedMeaningAgreementRecordedLanguages`, as for German. A changed prompt,
provider or field set fails closed again until it is re-recorded.

**Runtime effect once recorded.** No migration, backfill or invalidation. The
next day rollover, and the next time Modern Greek Today is opened, queue a
Review context for every Mature Modern Greek word due by the end of the next
Study day, and each one sends up to one request per candidate occurrence until
one agrees. The first rollover after recording queues roughly the day's Modern
Greek Mature reviews (42–83 a day on the local install).