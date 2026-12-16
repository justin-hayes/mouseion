# ADR 0190: Priming is its own surface, and Primer cards pre-screen

Status: **Superseded by [ADR 0196](0196-coming-up-is-retired.md); was implemented by [#4025](https://github.com/justin-hayes/mouseion/issues/4025) and its tickets; decisions 1, 3, 5, 9 and 10 were amended by [ADR 0191](0191-the-checklist-merges-priming-and-screening.md); §5 and §10's cancelling-Lookup clauses were superseded by [ADR 0194](0194-lookups-are-evidence-only.md) §4; decision 9's Done link was amended by [ADR 0195](0195-study-ends-on-the-overview-and-study-priority-retires.md) §1; §3 and §5 were amended [2026-12-16](#amendment-2026-12-16-report-on-a-primer-card-and-discard-only-on-its-back)** · Date: 2026-12-14 · Author: Justin + OpenCode

Decided in a grilling session on taking priming out of Today. The stored shape
is settled here, before any SQL is written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

It amends:

- [ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md)
  §2 and §4 (Primer batches inside Today), §3 (the fixed Primer horizon and the
  Acquiring-only rule), §5 (no Already known on a Primer card; "later Study
  day"), §6 (the preparation lane's target), §7 (the stored shape) and §8 (the
  evidence rows);
- [ADR 0179](0179-screening-answers-already-known-many-words-at-a-time.md)
  §3 (eligible words), §6 (sources of an Already-known event), §7 (the
  first-review spread) and its rejected alternative "Offer Already known on
  Primer cards instead".

Mature remains the only claim of knowledge
([ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md)), and a
claim still takes effect only when it can be confirmed from Read text
([ADR 0159](0159-study-quotes-only-text-the-learner-has-read.md)).

## Context

ADR 0178 put priming in Today: once the due reviews are answered, Today offers
up to two Primer batches of ten words, from the next 5,000 word tokens of the
Current reading, and Done waits for them to be taken or declined. That ties
priming to the daily rhythm of reviews, not to reading. The learner wants to
prime when they are about to read, for as much of the reading ahead as they
choose, and to stop when they like. The daily cap and the fixed horizon get
in the way of that, and a Today that waits on Primer batches is not finished
when the reviews are.

A Primer card shows the learner many words they already know. Got it at the
first showing retires such a word from priming, but it claims nothing, so the
word is later introduced as new and the learner answers Already known then.
ADR 0178 and ADR 0179 both rejected Already known on a Primer card, because a
Primer word has never been met: neither the claim nor its confirming first
review could rest on Read text. That objection is to the claim taking effect
now, not to the learner giving the answer now.

## Decision

1. **Priming is its own Study surface.** **Priming** stands beside Screening,
   apart from Today. The learner opens it whenever they choose; it has no daily
   cap, and it is never part of Today's finish line or Keep going. Today offers
   no Primer batches, and Done no longer waits for them. Priming claims nothing
   and creates no Study progress, as ADR 0178 §1 decided.

2. **A Primer session covers a span the learner chooses.** One run of Priming
   is a **Primer session**. The learner picks a span of the reading ahead from
   three, named domain constants, each labelled by approximate pages at 250
   word tokens a page:
   - `PrimerSpanShort`: 2,500 word tokens (about 10 pages);
   - `PrimerSpanDefault`: 6,000 word tokens (about 25 pages), the default;
   - `PrimerSpanLong`: 15,000 word tokens (about 60 pages), the whole Upcoming
     text.

   These replace `PrimerHorizon`. The span is counted from the source Book's
   Reading position as Upcoming text counts it, and ADR 0178 §3's other rules
   are unchanged: at least `UpcomingMinCount` (2) occurrences within the span,
   never met, eligible for Study, preparable, not retired. A longer span holds
   more words, not looser ones. The source Book is unchanged: the Current
   reading, or else the language's most recently read Started Book.

3. **One session holds every Primer word in its span.** A session holds every
   qualifying word whose Study material is ready, ranked as ADR 0178 §3 ranks
   them, with no size cap. It shows "N of M" progress, and how many more are
   still being prepared.
   - **Leaving early.** The learner may leave at any card. Each card's first
     answer is recorded when it is given; a card left unanswered records
     nothing.
   - **No resume.** A session is not resumed. The next one is worked out afresh
     from the Reading position then, so words retired, pre-screened, met or
     discarded since drop out.

4. **Any modern language may prime.** ADR 0178 §3 offered priming only in an
   Acquiring language, and its alternatives rejected priming under Maintaining,
   because Maintaining means the learner has chosen no new vocabulary work.
   Priming is now started by the learner and adds no reviews, so Acquiring and
   Maintaining languages both offer it. The card policy must still be the
   modern-language provider route (ADR 0133): Latin and Ancient Greek remain
   deferred.

5. **Already known on a Primer card pre-screens the word.** The front of a
   Primer card offers **Already known**, before the card is turned, beside
   Discard. Once the Gloss is shown the learner answers Again or Got it, as
   before; a recognition claim made after seeing the meaning is not the claim
   Screening trusts. The answer has the same immediate undo as Discard.
   Discard's place on the front is superseded by the
   [2026-12-16 amendment](#amendment-2026-12-16-report-on-a-primer-card-and-discard-only-on-its-back).
   - **It claims nothing yet.** The word becomes a **Pre-screened word**: it is
     no longer a Primer word, it does not appear on Screening, and it has no
     Study progress. It counts toward nothing that reads Study progress.
   - **Meeting it in Read text carries the claim.** When the learner first
     meets a Pre-screened word in Read text, through an Encounter in any Book
     of the language, it enters study as Already known with source `priming`,
     as ADR 0179 §6 enters a screened word, and its first review confirms the
     claim from that text, as ADR 0179 §8 decides. The check runs on the
     triggers that already plan new words.
   - **A Lookup cancels it.** If the learner's first meeting with the word is a
     resolved Lookup, the pre-screen lapses: the word is an ordinary met word
     and is introduced when a New-word batch reaches it.
   - **No expiry.** A Pre-screened word the learner never meets stays
     pre-screened, claiming nothing.

6. **First reviews share Screening's spread.** A word entering study from a
   pre-screen is due as ADR 0179 §7 spreads screened words, and counts toward
   the same `ScreeningFirstReviewsPerDay` (40) limit, so Priming and Screening
   together cannot flood a Study day.

7. **Got it and Again keep their meanings.** Got it at a word's first showing
   still retires it from priming and claims nothing; Again still brings the
   card back later in its session. Where ADR 0178 §5 says "a later Study day",
   read "a later Primer session".

8. **Study material for a span.** The Primer preparation lane keeps every
   qualifying word within `PrimerSpanDefault` prepared ahead, replacing ADR
   0178 §6's target of one Study day's offer. Opening a session with a longer
   span queues preparation for the rest of its words. Everything else in ADR
   0178 §6 is unchanged, including that a Primer card never shows its
   sentence.

9. **Where Priming is entered.** The language's Study page offers "Prime for
   upcoming reading" beside Screening, with the source Book and the number of
   Primer words in the default span. A Done Today shows a quiet link to it.
   A Book's detail page does not, for now.

10. **The stored shape.** Forward-only and additive, with no backfill (ADR 0038,
    ADR 0070). ADR 0178's tables are kept, not renamed:
    - **`study_primer_batch`** becomes the Primer session ledger. New rows are
      written when a session starts, with outcome `taken`, and gain a `span`
      column holding the chosen span in word tokens, null on older rows. The
      `offered` and `declined` outcomes stay valid for existing rows and are no
      longer written. Nothing counts the ledger for a daily cap.
    - **`study_primer_card.first_answer`** also allows `already-known`, with
      `first_answered_at` set. Its undo clears the answer. A nullable
      `revealed_at` records when the card's front was first turned, set by the
      server when the learner shows the Gloss; the session view keeps the back
      after a reload, and Already known is refused once it is set. A word is a
      Pre-screened word when one of its rows has `first_answer`
      `already-known` and it has no Study progress and no cancelling Lookup;
      that is computed, never a stored flag.
    - **The sources allowed on an Already-known event** gain `priming`.

11. **Pre-screened words are left out of the evidence.** On the Study evidence
    page, ADR 0178 §8's **primed** and **not primed** rows both leave out words
    answered Already known on a Primer card. The learner already knew them, so
    counting them as primed would flatter priming.

## Consequences

- Today is finished when its reviews are answered, and its New-word batches
  offered; priming no longer lengthens the day.
- A learner about to read can prime for exactly the stretch ahead, at any
  length, and stop whenever the session is long enough.
- A long span can hold a hundred or more words, each needing Study material:
  one provider call per word, usually reused at the word's introduction or its
  pre-screened first review.
- An experienced learner clears known words from the coming text without
  Screening, and those words never reach a New-word batch. The claim waits
  until they read that far, so coverage of the coming text does not show it
  until then.
- A Pre-screened word met first at a sentence other than the Primer material's
  needs its material prepared again for its first review, as a screened word
  does.
- The migration changes a check constraint and adds a column, so it needs human
  review.

## Alternatives considered

- **Keep Primer batches in Today and add a separate surface.** Rejected: two
  ways in, and Done would still wait on priming.
- **A fixed horizon.** Rejected: the learner knows how far they are about to
  read; the system does not.
- **Chapter spans from readable units.** Not rejected, but not this decision: it
  depends on how reliably a Book's units are chapters. Token spans work for
  every Book.
- **A capped batch size, with more batches on request.** Rejected: early exit
  already bounds a session, and a cap would only add a step.
- **Resuming a session.** Rejected: the reading position moves between
  sessions, and a fresh session drops words that no longer qualify.
- **Already known takes effect at once.** Rejected for ADR 0178's and ADR
  0179's reason: the word would be Mature with no Read-text context to confirm
  it, and could come due before any such sentence exists.
- **Already known after the card is turned.** Rejected: once the Gloss is
  shown, the answer is not a recognition claim.
- **Relabel Got it instead.** Rejected: Got it claims nothing, so a known word
  would still be introduced as new.
- **Counting pre-screened words as primed.** Rejected: see decision 11.
- **Renaming `study_primer_batch` to `study_primer_session`.** Rejected: a
  destructive change for a name.

## Related

- [ADR 0133: Per-language card policy](0133-per-language-card-policy.md)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
- [ADR 0159: Study quotes only text the learner has read](0159-study-quotes-only-text-the-learner-has-read.md)
- [ADR 0178: Primer words prepare the learner for upcoming reading](0178-primer-words-prepare-the-learner-for-upcoming-reading.md) (amended)
- [ADR 0179: Screening answers Already known many words at a time](0179-screening-answers-already-known-many-words-at-a-time.md) (amended)
- [Study](../features/study.md)

## Amendment (2026-12-16): Report on a Primer card, and Discard only on its back

§3 and §5 are amended for [spec
#4119](https://github.com/justin-hayes/mouseion/issues/4119).

§5 put Discard on the front of a Primer card. A Primer card now offers no
secondary action before it is turned: its secondary actions are in the **More
menu**, the one disclosure every word card uses, shown only on the revealed
back. The menu offers **Discard** *word* (part of speech) everywhere, then
**Report** (**Wrong word** or **Unsuitable context**). Discard is offered once,
there, with its existing undo.

A report applies to the Primer material's occurrence, as the
[2026-12-16 amendment to ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md#amendment-2026-12-16-report-on-a-primer-card-and-discard-only-on-its-back)
records: Wrong word holds the word, and Unsuitable context retires the Primer
material's sentence so the word is prepared again. Either way the card leaves
the Primer session.

Again and Got it keep their meanings (§7). What Discard and each report kind do
is unchanged, and the stored shape (§10) does not change.
