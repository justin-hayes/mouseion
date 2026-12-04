# ADR 0154: Study material follows its occurrence across Analysis updates

Status: **Accepted; implemented (#3224)** · Date: 2026-12-03 ·
Author: Justin + OpenCode

Tracked by spec [#3218](https://github.com/justin-hayes/mouseion/issues/3218).
Amends [ADR 0134](0134-study-in-mouseion-vocabulary-review.md) §6 and
[ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md). It leaves
[ADR 0135](0135-study-reports.md) §3 unchanged. The stored shape is settled in
the spec, before any SQL is written (ADR 0038, ADR 0070).

## Context

Study material, and each Fluency context, stores its sentence, Gloss and
translation as plain data, so a replaced analysis never deletes what the learner
was shown (ADR 0134 §2). After an Analysis update, a word in study whose
introducing token is unchanged keeps its material, which then names the token in
the new analysis. Material prepared for a word not yet introduced, and every
Fluency context, are not touched at all. Material is replaced only when a
confirmed correction shows that the introducing occurrence was a different word
(ADR 0134 §6).

That breaks when an Analysis update changes the context around an unchanged
token. The case that showed it: a German ordinal ended a sentence too early
(*… die Zeitgenossen des 14.* | *Jahrhunderts selbst, …*). The fix to the
analysis put the sentence back together, and the Book was updated. But the
card for *selbst* still showed the fragment, with the Gloss and translation
made from it, because the token had not moved. A better analysis never reached
the learner.

## Decision

1. **A changed context triggers a Study material refresh.** After an Analysis
   update, Study material or a Fluency context needs a refresh when its stored
   sentence differs from the sentence that holds the same token in the Book's
   current analysis. An unchanged sentence keeps its material, which names the
   new analysis as it does today.
2. **A word not yet introduced is prepared again as usual.** Its material is
   replaced and prepared from current evidence, like any new word. There is no
   Learned meaning and no Study progress to keep.
3. **A word in study is refreshed from the same occurrence.** The replacement
   comes from the same token in its new sentence, with a new Gloss and
   translation. It is not a new pick of the Representative sentence: the learner
   keeps the context they met the word in, now whole. Study progress and the
   schedule are kept.
4. **The earlier material stays in use until its replacement is ready.** A
   failed or slow preparation leaves the word with its earlier card, never
   without one. A refresh never holds a word.
5. **The new Gloss becomes the Learned meaning.** The learner is told only when
   that meaning changed, with a note of its own that the next answer clears.
   A refresh is not a correction and never shows the Corrected mark.
6. **A changed Fluency context is dropped** and a new one is prepared in its
   place. Fluency is ungraded, so nothing else changes.
7. **Idioms follow the same rule**, refreshed from the same matched tokens.
8. **A retired sentence stays retired.** A sentence the learner retired with an
   Unsuitable-context report (ADR 0135 §3) stays retired after its boundaries
   change; the learner judged that context, and the report does not say why.
9. **Refreshes are found when preparation is planned**, in the background,
   so the replacement is ready before the word is due. Existing material needs
   no backfill: it is checked the same way.

## Consequences

- An improvement to sentence segmentation or tokenization reaches every card
  and Fluency context it touches, through the Analysis update the learner
  already confirms.
- Each refresh costs one provider preparation. Only material whose sentence
  changed is refreshed, so an update that keeps the sentences costs nothing.
- A word in study can briefly hold two materials: the one in use and the
  replacement being prepared. The stored shape must allow that.
- A Learned meaning can change without a correction, and the learner sees a
  note when it does. Fluency contexts are checked against the new meaning.
- A sentence change elsewhere in a retired sentence does not bring it back.

## Alternatives considered

- **Re-introduce the word as after a correction.** Rejected: it picks a new
  Representative sentence, so the learner loses the context they learned, shows
  the Corrected mark for something that was no correction, and leaves the word
  without a card while the replacement is prepared.
- **Compare the sentence's source span instead of its text.** Equivalent for
  boundary changes, but it needs a new stored field and misses a change to the
  text itself. The stored sentence is already there.
- **Refresh everything on every Analysis update.** Rejected: provider cost and
  churn for material that did not change.
- **Keep the Learned meaning and show only the new Gloss.** Rejected: the
  Learned meaning is defined as the Gloss shown, and Fluency agrees with it.
- **Lift the retirement when the sentence changed.** Rejected: a context retired
  for an Idiom (*immer* in *immer wieder*) would return because a boundary
  moved somewhere else in the sentence.
