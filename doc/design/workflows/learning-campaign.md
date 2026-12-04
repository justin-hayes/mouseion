# Reading Journey and Primary Goal workflow

Status: **Retired; describes no current behavior.** The Reading Journey, the
Primary Goal, the Goal's frozen vocabulary snapshot, the Journey forecast and
the learning campaign were retired as learner-facing concepts. This page is kept
as a stub so links to its filename still resolve.

What replaced them:

- A Book is chosen by a push from Calibre or Add on the Classical catalog and
  enters **Reading** as To Read. Reading has no learner-authored order and no
  commitment: it shows one **Current reading** hero above the Book sections
  Started, On hold, To Read and Read. The workflow is in
  [`../../features/reading-workflow.md`](../../features/reading-workflow.md) and
  [`acquisition-to-library.md`](acquisition-to-library.md); a Book's reading
  state is a projection of its Device facts
  ([ADR 0153](../../adr/0153-book-reading-state-is-a-projection.md)).
- Finishing a Book is a history fact and changes no vocabulary. Vocabulary is
  learned in [Study](../../features/study.md), and a word is known when it is
  Mature there
  ([ADR 0136](../../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)).
- Analysis serves a Book without a deck: see
  [`book-analysis-and-deck.md`](book-analysis-and-deck.md).

The decisions this page once illustrated, including the Goal-owned vocabulary
and Journey forecast of
[ADR 0072](../../adr/0072-goal-owned-vocabulary-and-journey-forecast.md) and the
per-language Journey of
[ADR 0051](../../adr/0051-reading-journeys-and-goals-per-language.md), remain
only as historical decision records.
