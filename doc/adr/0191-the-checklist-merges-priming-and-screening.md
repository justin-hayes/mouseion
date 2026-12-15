# ADR 0191: The Checklist merges Priming and Screening

Status: **Accepted; implementation follows [#4084](https://github.com/justin-hayes/mouseion/issues/4084)** · Date: 2026-12-15 · Author: Justin + OpenCode

Accepted by merging this ADR's pull request. The stored shape is settled here,
before any SQL is written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

It amends:

- [ADR 0179](0179-screening-answers-already-known-many-words-at-a-time.md)
  §1, §2 and §5 (they now apply to both sources) and §12 (scope);
- [ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md)
  §1 (Priming as a surface), §3 (a session holds every qualifying word, ready
  or not), §5 (Already known moves from the card front to the Checklist page),
  §9 (entry points) and §10 (stored shape);
- [ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md)'s
  surface wording, as already amended by ADR 0190: where it or ADR 0190 says
  Priming, read the Checklist's Coming-up source.

Mature remains the only claim of knowledge
([ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md)), and a
claim still takes effect only when it can be confirmed from Read text
([ADR 0159](0159-study-quotes-only-text-the-learner-has-read.md)).

## Context

Study has two separate surfaces for the same question, "which of these words
do I already know?":

- **Priming** shows the Primer words of the reading ahead one Primer card at a
  time. ADR 0190 added Already known to the card's front because a Primer
  session shows the learner many words they already know. The learner still
  taps through those words one card at a time.
- **Screening** shows up to 40 of the language's most common met words on a
  Screening page. Each word starts as Already known, and the learner taps the
  ones they don't know and confirms the page.

The learner has to know that both surfaces exist and which one to open. The
two answer Already known in opposite ways: one card at a time, or a whole page
at once. Each has its own link on the language's Study page, and the Done page
links Priming twice. "Already known" appears to mean different things on the
two surfaces. In fact one rule covers both: the claim takes effect once the
word has been met in Read text. Every Screening word has already been met, and
no Primer word has.

## Decision

1. **One surface.** The **Checklist** replaces Priming and Screening as Study
   surfaces. It is apart from Today, has no daily cap, and is never part of the
   finish line or Keep going. It is offered when at least one of its sources is
   offered.

2. **Two sources.**
   - **Coming up** keeps Priming's rules (ADR 0178 §3 as amended by ADR 0190
     §2–§4): the source Book, the spans `PrimerSpanShort`,
     `PrimerSpanDefault` and `PrimerSpanLong`, Acquiring or Maintaining, the
     modern-language provider route, and the ranking. One rule changes: a
     session holds every qualifying word in its span, whether or not its Study
     material is ready. This amends ADR 0190 §3's "whose Study material is
     ready". A word already tried and found to have no passing upcoming
     sentence still does not qualify.
   - **Most common** keeps Screening's rules (ADR 0179 §1, §3 and §4 as
     amended by [ADR 0181](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md)):
     Acquiring, External frequency evidence, eligibility and order.

3. **The Checklist page.** This replaces the term Screening page. It holds up
   to `ScreeningPageSize` (40) words, each shown as its headword and part of
   speech only. Every word starts **Already known** and may be turned into
   **Not yet** or Discarded. Confirming records the page in one transaction,
   with no undo. Words that stopped qualifying are left untouched. This is ADR
   0179 §2 and §5 applied to both sources.

4. **One rule for Already known.** An Already-known claim from the Checklist
   takes effect when the word has been met in Read text: at once if it has
   been (Most common, as ADR 0179 §6), otherwise when it first is (Coming up,
   as ADR 0190 §5: a Pre-screened word, cancelled by a resolved Lookup, with no
   expiry). First reviews from both sources share the
   `ScreeningFirstReviewsPerDay` (40) spread (ADR 0179 §7, ADR 0190 §6).

5. **Not yet.**
   - **Most common:** as ADR 0179 §9. It is stored, and the word never returns
     to the Most-common source.
   - **Coming up:** the word goes to this session's card step. Nothing else is
     stored. A word not retired by its card may appear on a later session's
     Checklist page.

6. **The card step (Coming up only).** Once every Checklist page of a Primer
   session is confirmed, its Not-yet words are served as Primer cards in rank
   order, with "N of M" progress over them.
   - The Primer card no longer offers Already known. This amends ADR 0190 §5,
     which put it on the card's front.
   - Again, Got it, Discard, the reveal and the reload behaviour are unchanged
     (ADR 0190 §5 and §7).
   - A card shows its word's current ready Study material, taken when the card
     is first served and then kept. Cards still waiting for material are served
     after every ready card, and the step says how many are being prepared. A
     word whose preparation finds no passing upcoming sentence leaves the card
     step and the "N of M" count. Leaving while cards wait follows ADR 0190 §3:
     there is no resume, and the next session starts afresh.
   - The Primer preparation lane is unchanged (ADR 0190 §8): it still prepares
     every word in `PrimerSpanDefault` ahead, and a longer span queues the rest
     when the session starts.

7. **Entry points and old URLs.**
   - One Checklist link replaces the Priming and Screening links on the
     language's Study page and the Priming link on the Study overview row. It
     shows each offered source's count.
   - The Done page shows at most one Checklist link.
   - The Priming and Screening pages, and their form endpoints, redirect to the
     Checklist with the matching source. An old form post records nothing.

8. **Stored shape.** Forward-only, additive migrations, with no backfill (ADR
   0038, ADR 0070). Each change arrives in its own migration, with the
   behaviour that needs it: `checked_at` with the Coming-up Checklist pages,
   and the nullable `material_id` with sessions that hold words whose Study
   material is not ready.
   - A Primer session keeps `study_primer_batch` and `study_primer_card`.
   - One nullable column, `study_primer_card.checked_at`, records when the
     card's word was confirmed on a Checklist page. It is set for every word on
     the confirmed page.
   - `study_primer_card.material_id` becomes nullable. It is null for a word
     whose Study material was not ready when the session started, and is set
     when its card is first served. Its foreign key to `study_material` stays.
     Existing rows all have a value.
   - An Already-known word also gets `first_answer` `already-known`, as the
     pre-screen writes today.
   - A Not-yet word keeps `first_answer` null until its card is answered.
   - Rows older than `checked_at` have a null value. Their sessions are never
     resumed (ADR 0190 §3), so no backfill is needed.
   - The Most-common source writes exactly what Screening writes today.
   - The stored Already-known event sources `screening` and `priming` keep
     their values; they name the source, not the surface.

9. **Evidence.** The Study evidence page is unchanged: pre-screened words are
   left out of both the primed and not-primed rows (ADR 0190 §11), and a word
   counts as primed when a Primer card of it was answered.

10. **Terms.**
    - **Checklist** and **Checklist page** replace **Screening**, **Screening
      page** and **Priming** as surface terms.
    - **Primer word**, **Primer card**, **Primer session** and **Pre-screened
      word** keep their names. A Primer session is a Coming-up run of the
      Checklist, and a Pre-screened word is one answered Already known on a
      Coming-up Checklist page.
    - **Not yet** is defined for both sources: stored and final for Most
      common (decision 5), a card-step answer for Coming up.

## Consequences

- The learner has one place to say which words they already know, and one
  link to it. The Study page, the Done page and the Study overview row each
  lose a link.
- A Primer session answers Already known a page at a time, so an experienced
  learner clears the known words of the coming text in a few taps and sees
  Primer cards only for the words they marked Not yet.
- A Primer session no longer waits for preparation before it can start: every
  qualifying word is on its Checklist pages at once, and the card step waits
  only for the Not-yet words still being prepared.
- A Coming-up word answered Not yet stores nothing beyond its session's row,
  so a session left before the card step loses its Not-yet answers; the words
  return on a later session's Checklist page.
- Old bookmarks and links keep working through redirects.
- The migrations add a column and relax a NOT NULL constraint, so they need
  human review.

## Alternatives considered

- **Keep two surfaces and only share the page.** Rejected: the learner would
  still have to know both exist and pick one, and the Done page would still
  link twice.
- **Keep Already known on the Primer card as well.** Rejected: the Checklist
  page has already asked, and a second place to give the same answer would
  ask the learner twice.
- **Primer cards for Most-common words answered Not yet.** Rejected for ADR
  0179's reason: a Gloss needs prepared Study material, one provider call per
  word. Those words are introduced through New-word batches as today.
- **Store Not yet for Coming-up words.** Rejected: a Coming-up Not yet means
  "show me the card", not "never ask again"; a word not retired by its card
  should be asked again in a later session.
- **Prepare material only for Not-yet words after a page is confirmed.**
  Rejected for now: the preparation lane of ADR 0190 §8 normally has the cards
  ready by the time the learner reaches them.
- **One migration for both columns.** Rejected: `checked_at` and the nullable
  `material_id` are needed by different behaviour, and each migration ships
  with the change that uses it.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0159: Study quotes only text the learner has read](0159-study-quotes-only-text-the-learner-has-read.md)
- [ADR 0178: Primer words prepare the learner for upcoming reading](0178-primer-words-prepare-the-learner-for-upcoming-reading.md) (amended)
- [ADR 0179: Screening answers Already known many words at a time](0179-screening-answers-already-known-many-words-at-a-time.md) (amended)
- [ADR 0181: Screening orders words by lemma frequency weighted by part-of-speech share](0181-screening-orders-by-lemma-frequency-weighted-by-part-of-speech-share.md)
- [ADR 0190: Priming is its own surface, and Primer cards pre-screen](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md) (amended)
- [Study](../features/study.md)
- Spec: [#4084](https://github.com/justin-hayes/mouseion/issues/4084)
