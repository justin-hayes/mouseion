# ADR 0145: Each study language has a Study status and priority

Status: **Accepted; implemented (#2981, #2984); the priority decisions (4's priority column and 5) amended by [ADR 0195](0195-study-ends-on-the-overview-and-study-priority-retires.md) §4–§5, Study status stands** · Date: 2026-11-29 ·
Author: Justin + OpenCode

Tracked by [#2958](https://github.com/justin-hayes/mouseion/issues/2958)
(each study language has a Study status; the choice ships in
[#2959](https://github.com/justin-hayes/mouseion/issues/2959)). Relies on
[ADR 0043](0043-study-languages-derived-settings-removed.md),
[ADR 0046](0046-book-language-canonical-base-form.md),
[ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md) and
[ADR 0141](0141-boosts-order-new-words-the-current-reading-is-a-focus.md).

## Context

Every study language's Today offers up to three New-word batches a day, and
Study material is prepared for its new words. A learner who wants to keep a
language, not grow it, or to set it aside for now, has no way to say so: the only
workaround is declining batches every day or removing the language's Books.
With several languages a day can offer many new words, and preparation costs
provider calls for words the learner will not take.

ADR 0043 made the set of study languages derived from the library and removed
per-language settings. That decision was right about *which* languages are
studied. It did not consider *how* each one is studied.

## Decision

1. **A Study status per study language.** The learner chooses Acquiring,
   Maintaining or Paused for each study language on the Study overview. The
   terms are defined in the Study glossary entries (`CONTEXT.md`). A status
   decides whether a language takes new words; it never changes whether its
   reviews fall due, the finish line, scheduling or Study progress.
2. **No row means Acquiring.** A language the learner never chose a status for
   is Acquiring, so nothing changes when this ships. There is no backfill.
3. **The set of study languages stays derived.** This does not reopen ADR 0043:
   a status row never adds a study language, and a language is never studied
   because a row exists. A status is accepted only for a language that is
   already one of the learner's study languages and that Study serves. The row
   has no link to Books and is kept when its language leaves the derived set, so
   the status returns with the language.
4. **Storage.** A table of per-language Study settings, keyed by owner and
   language in the canonical base form (ADR 0046), holds the status and its
   update time, and is deleted with its owner. Reads and writes go through sqlc.
   The table is the home of the Study priority too; that column arrives in its
   own additive migration.
5. **Study priority** is the learner's order of their study languages. It
   orders and divides nothing else, and is delivered separately.
6. **The due chip counts every non-Paused language.** This changes the chip's
   count from every study language.
7. **Choosing Acquiring queues planning at once**, as opening Today does.

## Consequences

- The overview gains a status control per served language; languages Study does
  not serve have none and refuse a status.
- The status table is additive and forward-only (ADR 0038, ADR 0070).
- Later work reads the status to stop offering batches, to stop planning new
  words, to group Paused languages and to leave them out of the chip.

## Alternatives considered

- **Statuses derived from the library**, for example Maintaining when a language
  has no To Read Books. Rejected: the learner's intent is not in the library.
- **A cross-language new-word budget or brake.** Rejected: each language keeps
  its own cap and brake.
- **Priority dividing the load between languages.** Rejected: priority orders
  only.
- **Interleaving languages in one card stream.** Rejected: each language's
  reviews, batches and Fluency stay on its own page.
- **A learner setting for the batch cap.** Rejected for now; status is the
  coarse control.
