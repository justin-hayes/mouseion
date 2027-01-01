# ADR 0193: One daily session works from a daily plan

Status: **Accepted; implementation follows [#4093](https://github.com/justin-hayes/mouseion/issues/4093); partly superseded by [ADR 0204](0204-no-new-words-today-is-retired.md) (the No new words today clauses in §3, §6, §9 and §11); §2, §3, §6 and §7 amended [2026-12-29](#amendment-2026-12-29-the-days-plan-does-not-grow) (the day's plan does not grow); §8 extended [2027-01-01](#amendment-2027-01-01-card-actions-after-the-study-day-changes) (card actions after the Study day changes); §3 and §7 clarified [2027-01-01](#amendment-2027-01-01-which-reviews-are-due-and-reports-on-a-review-context) (which reviews are due, and reports on a Review context)** · Date: 2026-12-15 · Author: Justin + OpenCode

Specified in [#4093](https://github.com/justin-hayes/mouseion/issues/4093).
Amends [ADR 0134](0134-study-in-mouseion-vocabulary-review.md) (Today's
reviews-then-batches phases, the daily cap and the backlog brake) and
[ADR 0166](0166-production-cards-in-keep-going.md) §2 (Production cards only in
Keep going), and supersedes [ADR 0164](0164-keep-going-after-done.md) (Keep
going). New words keep the reading-driven order of
[ADR 0156](0156-reading-driven-new-words.md), and Production cards go to the
words [ADR 0192](0192-production-cards-activate-intermediate-vocabulary.md) §3
says practise production. The stored shape is settled here, before any SQL is
written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

## Context

A learner's day in Study has three parts that work differently:

- **Today** serves the due reviews first.
- **New-word batches** are offered after the reviews, ten words at a time. Each
  batch must be taken or declined, and the next is offered only once the
  previous batch's repeats are done. A backlog brake with untuned thresholds
  can withhold them, and taken words that were not introduced carry over to the
  next day.
- **Keep going** (ADR 0164) appears once Today is done. It scores Early
  reviews, Production cards and more new words with about fifteen provisional
  constants, under a second ordering of new words.

Production cards, the practice the learner most wants for intermediate
vocabulary (ADR 0192), appear only in Keep going (ADR 0166 §2), so they are
easy to never see. The learner has to understand batches, the brake, Done and
Keep going to know what is left to do, and the day always starts with a block
of reviews before anything new.

## Decision

### §1 One session

Each study language's **Today** is one session per Study day holding three
kinds of card: recognition reviews, new words and Production cards. This
amends ADR 0134 (Today's reviews-then-batches phases) and ADR 0166 §2
(Production only in Keep going), and supersedes ADR 0164 (Keep going).

### §2 The daily plan

Each language Study serves has one **daily plan** per Study day: the specific
cards of the day's session, each with its kind and position.

- The Study-day rollover job makes it, and queues Study material and Review
  contexts for the planned cards.
- Any Study page that finds no plan for today makes it with the same idempotent
  function, the overview included. This relaxes the overview's "records
  nothing" rule for that case only.
- Reading during the day does not change a plan.

### §3 What a plan holds

- **Reviews:** every recognition review due at the start of the Study day, in
  due order. A review that comes due later in the day is not added; only
  today's Again repeats are served the same day.
- **New words:** under Acquiring, up to New words a day (none when No new words
  today is set), taken in the reading-driven order (ADR 0156) from words whose
  Study material is ready.
- **Production reviews:** under Acquiring or Maintaining, every Production
  review due at the start of the Study day for a word that practises production
  (ADR 0192 §3), in due order.
- **First Production attempts:** under Acquiring or Maintaining, up to
  `FirstProductionsPerDay` (5). Taken from words that practise production and
  have no Production progress: words with an *include* choice first, then by
  language frequency, highest first, then the deterministic Study key.
- **Paused:** reviews only.

### §4 Blending

- When a plan is made, its new and Production entries are spread evenly among
  its reviews; each kind keeps its own order.
- When §6 or §7 changes the entries not yet shown, the new and Production
  entries still to come are spread evenly again over the rest of the session.
  Entries already shown keep their places.
- A card answered Again returns after `AgainGap` (5) further answers in the
  session, or at once when no other card is left.

### §5 Completion and finishing

- An entry is complete when its card is answered Got it, or, for a new word,
  Already known. Completion is stored on the entry in the same transaction as
  the answer.
- The session is finished when every entry still in the plan is complete.
  Production entries count. It stays finished for the rest of the Study day.
- "N left" in the session, on the overview and in the due chip counts the
  plan's incomplete entries. An entry answered Again stays incomplete, and is
  counted once.

### §6 Changes during the day

- **New words a day, No new words today (and its undo), or the Study status
  changing** recomputes only the new-word and first-attempt entries not yet
  shown:
  - raising New words a day adds the next ready candidates;
  - lowering it removes unshown entries from the end;
  - No new words today removes every unshown new word, and its undo restores
    them;
  - Maintaining removes unshown new words;
  - Paused removes unshown new words and Production entries.

  Reviews and entries already shown never change.
- **Topping up.** Until the first card of the day is shown, the plan also tops
  its new words up to New words a day from candidates whose material has since
  become ready.
- **Stale material.** A planned new word whose material stops being usable
  before it is shown is swapped, at its turn, for the next ready candidate.
- **Nothing else adds entries.** Material that becomes ready later does not,
  once a card has been shown.

### §7 Entries leaving the plan

An entry leaves the plan with a reason when its word is:

- Discarded (`discarded`);
- held by a Wrong-word report (`held`);
- withdrawn by a correction (`withdrawn`);
- sent to re-introduction by an Unsuitable-context report on its introducing
  material (`reintroduced`);
- removed by §6 (`setting` or `status`);
- for a Production entry, no longer practising production that day through
  Don't practise producing or a recognition lapse (`ineligible`).

Nothing replaces a removed new word. A same-day undo (of a Discard, a Don't
practise producing or a §6 change) restores the entry.

### §8 Crossing the Study day

Answers count towards the Study day in which they are given. After 05:00 the
next card comes from the new day's plan; the old plan ends as it stands.

### §9 New words a day and No new words today

New words a day is a per-language learner setting: 0, 5, 10, 20 or 30, default
10. 30 stays the upper bound, ADR 0134's daily cap. No new words today applies
until the next Study day. Beside it the session shows tomorrow's forecast:
recognition reviews and Production reviews due on the next Study day.

### §10 Retired

- **New-word batches.** Their offer, take, decline, summary and carry-over go,
  and so does the backlog brake (ADR 0134's thresholds; open question 8
  closes). Words of a taken batch that were not introduced return to the
  ordinary order.
- **Keep going.** Early reviews, its scoring constants and its addresses go
  (ADR 0164; #3503 closes as withdrawn).
- The old addresses redirect to the session. Old form posts record nothing and
  redirect.

### §11 Stored shape

Forward-only and additive, with no backfill (ADR 0038, ADR 0070):

- **`study_day_plan`**: owner, language and Study day (unique together), the No
  new words today flag, a running count of answers given in the session, and
  `created_at`.
- **`study_day_plan_item`**: its plan, `position`, `kind` (`review`,
  `new-word`, `production-review` or `first-production`), the word's identity
  keyed as Study progress keys it, `completed_at`, `removed_at` with
  `removed_reason` (§7's values, `setting`, `status`), and `returns_after` (the
  plan's answer count after which an Again card returns).
- `study_language_setting` gains a nullable `new_words_per_day`, checked to the
  allowed values; null reads as the default 10.
- Plans are kept as history and never pruned.
- `study_batch_ledger` is no longer read or written. Dropping it is left to a
  later, human-reviewed migration.

## Consequences

- The learner has one place to study each language each day, and "N left"
  is counted from a stored plan, so the figure does not jump during the day.
- New words and Production cards are spread among the reviews instead of
  waiting behind them; reviews keep their due order, so stopping early still
  leaves the most overdue reviews done.
- Production practice happens every day without an extra step, and counts
  towards finishing the session.
- The daily intake is the learner's: New words a day and No new words today
  replace the batches and the backlog brake, and no automatic limit overrides
  them. The forecast line is the only guard against taking on too much.
- Making the plan at rollover takes the plan's preparation off the learner's
  first click. The on-demand path means the overview may now write a plan when
  none exists for today.
- Keep going's scoring, Early reviews and second ordering of new words are
  deleted, along with the batch offer, brake and ledger rules. Production
  progress made in Keep going is kept and scheduled.
- Plans accumulate as history, so later questions such as how often the learner
  finished can be answered.
- The migrations add tables and a column and need human review.
- `AgainGap`, `FirstProductionsPerDay` and the Production band are starting
  values, not tuned.

## Alternatives considered

- **Keep Today, batches and Keep going, and only add Production cards to
  Today.** Rejected: the learner would still have to understand batches, the
  brake, Done and Keep going to know what is left.
- **Choose each next card live, with no stored plan.** Rejected: "N left" and
  the finished state would move as reviews come due and material becomes
  ready, and Done would not mean done.
- **Keep the backlog brake as an automatic limit on new words.** Rejected: its
  thresholds were never tuned, and the learner wants the pace to be theirs,
  informed by the forecast.
- **Keep Keep going's scoring to blend the session.** Rejected: an even spread
  among reviews in due order needs none of its provisional constants.
- **Refresh a plan's new words when reading moves during the day.** Left out
  of scope: reading during the day does not change a plan.
- **Refuse every card action without an entry in the new day's plan** (2027-01-01
  amendment). Rejected: it loses what the learner said about a word or its
  sentence without a message.

## Related

- [ADR 0038: Schema-change governance and migration review policy](0038-schema-change-governance.md)
- [ADR 0070: Reboot migration history and consolidate superseded documentation](0070-migration-and-documentation-reboot.md)
- [ADR 0134: Study is in-Mouseion vocabulary review, separate from Known](0134-study-in-mouseion-vocabulary-review.md) (phases, daily cap and brake amended)
- [ADR 0145: Each study language has a Study status and priority](0145-each-study-language-has-a-study-status-and-priority.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
- [ADR 0164: Keep going after Done](0164-keep-going-after-done.md) (superseded)
- [ADR 0166: Production cards in Keep going](0166-production-cards-in-keep-going.md) (§2 amended)
- [ADR 0192: Production cards activate intermediate vocabulary](0192-production-cards-activate-intermediate-vocabulary.md)
- [Study](../features/study.md)

## Amendment (2026-12-29): the day's plan does not grow

Specified in [#4471](https://github.com/justin-hayes/mouseion/issues/4471).
Once a daily plan holds an entry, no change of setting or status, and no newly
ready material, adds a card to it that day. Doing less takes effect today;
doing more starts with the next Study day.

The plan gave each language a finish line, but raising New words a day,
resuming a language or topping up could still move it away from the learner.

This amendment replaces:

- in §2 and §6, for a plan that has never held an entry, the rule that reading
  during the day does not change a plan, and its consequence that making the
  plan again returns an existing plan unchanged, even an empty one (A4);
- in §3 and §6, topping up, raising New words a day, and restoring or filling
  entries after a Study status change (A1, A2, A4);
- in §7, the same-day undo of "a §6 change" (A1, A2);
- in [ADR 0204](0204-no-new-words-today-is-retired.md) §4, the clause by which
  raising New words a day or a Study status re-plan restores `setting`
  removals (A1, A2).

It needs no schema change, migration or new setting.

### A1. New words a day

- Lowering it removes unshown new words from the end, as now.
- Raising it changes only later plans, and restores nothing that lowering
  removed that day. The Study details page says that the extra words start
  with the next Study day.
- Changing it queues Study preparation.

### A2. Study status

- Moving to Maintaining removes unshown new words, and moving to Paused removes
  unshown new words and Production entries, as now.
- Moving back towards Acquiring changes only later plans: it adds no new word
  and no First Production attempt today, and nothing removed that day by a
  status change comes back. The Study details page says that new cards start
  with the next Study day.

### A3. Preparing ahead

- A scheduled job runs two hours before each Study day starts, at 03:00
  Europe/Berlin. For every learner and language the rollover plans, it queues
  one coalesced Study preparation plan and the Review contexts still needed, so
  that the previous day's reading is ready for the plan.
- It makes no daily plan, and the plan never waits for it.

### A4. No topping up

- The plan no longer adds new words before its first card is shown.
- A plan that has never held an entry, as on the day a language is started, is
  filled once, with up to New words a day ready new words under Acquiring. It
  is filled when the ready new words reach New words a day, or when no new-word
  material is being prepared.
- Material waiting for more reading does not count as being prepared. Nor does
  material that is ready, held or cannot be prepared.
- A plan has held an entry when it has any `study_day_plan_item` row, removed
  rows included. Until then, opening a page that makes the plan (§2) checks
  whether it can be filled, so reading during the day may still reach it, and
  the plan is not finished (§5). A setting or status change itself does not
  fill it; a later ensure or page fill uses the current effective setting and
  status. The no-op rule in A1 and A2 applies once the plan has held an entry.
- Once it holds an entry it follows the rule above like any other plan.

### A5. What stays

- Undo restores the entry it removed: after a Discard or a Don't practise
  producing (§7), and after marking a word known
  ([ADR 0206](0206-learners-can-mark-words-known.md) §4). A setting or status
  change has no Undo.
- A new word whose material has gone stale is still swapped at its turn for
  another ready word (§6), which adds nothing to the count.
- An Again card still returns (§4).

None of these makes the plan larger than it was.

## Amendment (2027-01-01): card actions after the Study day changes

Specified in [#4483](https://github.com/justin-hayes/mouseion/issues/4483).
What a learner says about a word is saved even if the Study day changed while
its card was open, or its sentence was refreshed (Study reports excepted, §B3).

§8 speaks only of answers. Discard, Mark as known and Study reports each
decided for themselves whether the card still counted, so after 05:00 the same
situation gave different results, and some actions were lost without a message.
This amendment extends §8 to every card action, on recognition and Production
cards alike.

It needs no schema change, migration or new setting.

### §B1 Every action uses the plan of its own Study day

Every card action uses the plan of the Study day in which it is made, matched
by word and kind. The plan is made if needed.

### §B2 What is said about a word needs no entry once the day has changed

Discard, Mark as known and Study report are saved without a plan entry once the
Study day has changed, because they are about the word or its sentence, not the
day's plan. Grades are not.

### §B3 A refreshed sentence

Discard and Mark as known accept a sentence refreshed since the card was shown
([ADR 0154](0154-study-material-follows-its-occurrence-across-analysis-updates.md)),
as grades do. Study reports need the exact sentence, because that is what they
are about.

### §B4 What stays

- Same-day entry requirements, including that Mark as known needs an entry that
  was shown.
- A grade, Discard or Study report from a recognition form with no plan kind, on
  a word past its introduction, is accepted without an entry, before and after
  the Study day changes. Mark as known from such a form still needs, on the same
  day, an entry that was shown.
- Production eligibility for actions on Production cards.
- All other staleness checks.
- One plan per Study day, which does not grow.

## Amendment (2027-01-01): which reviews are due, and reports on a Review context

Found in the final review of [#4503](https://github.com/justin-hayes/mouseion/issues/4503).
§3 and §7 are worded more narrowly than the plan has worked since it was built.
This amendment states what the plan does. It changes no behaviour, and needs no
schema change, migration or new setting.

### §C1 Due at the start of the Study day

In §3, a recognition or Production review is "due at the start of the Study
day" when the plan's day is the Study day its due time falls in, or a later
one. A review due at 20:00 is therefore in that day's plan from 05:00.

- A card still being repeated (learning or relearning) from an earlier Study
  day is due no later than the start of the Study day after its last answer.
- A card already answered in the plan's Study day is not due again that day.
  Its Again repeat follows §4.

### §C2 An Unsuitable-context report on a Review context

In §7, `reintroduced` is also the reason when an Unsuitable-context report is
made on a Review context:

- from a recognition card, every entry of the word leaves the plan;
- from a Production card, only the word's Production entries leave, and its
  recognition review stays.

Here the reason records only why the entry left. The word is not re-introduced
and its Study material is unaffected, as
[ADR 0157](0157-mature-reviews-rotate-contexts.md) §12 decides. A report on the
introducing material, from either kind of card, still removes every entry and
re-introduces the word.
