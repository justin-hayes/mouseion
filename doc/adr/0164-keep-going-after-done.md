# ADR 0164: Keep going after Done

Status: **Superseded by [ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md); previously accepted and implemented (#3489 and its tickets); decision 2 extended by ADR 0165; extended by ADR 0166** · Date: 2026-12-07 · Author: Justin + OpenCode

Extends [ADR 0134](0134-study-in-mouseion-vocabulary-review.md) and amends
[ADR 0156](0156-reading-driven-new-words.md) decision 1. It is an exception, in
Keep going only, to the blended score
[ADR 0136](0136-study-replaces-known-vocabulary-and-prepared-deck.md) rejected
for new-word order. Evidence:
[Scheduling alternatives for an on-demand Study stream](../research/study-scheduling-alternatives.md).
It changes no stored shape and needs no migration.

## Context

Today is a daily queue: the reviews due at the start of the Study day, then up
to three New-word batches of 10. Once it is Done, Study has nothing more to
offer until the next Study day, however much time the learner has. The only
way to study more is another batch, all ten words or none, and a batch is
spent on words rather than on the reviews that would most help tomorrow's
reading.

FSRS can say, for any word at any moment, how likely the learner is to recall
it and how much a review now would strengthen it: a review near certain recall
adds almost nothing, and the gain grows as recall falls. Study also knows which
words the learner is about to read (Upcoming text) and keeps looking up. Put
together, they can choose the most useful next item at any moment, whether a
review not yet due or a new word, and can tell when nothing left is worth the
time.

Replacing Today with such a stream outright would remove the finish line, the
batch ledger and the overview's due counts, before
anyone knows the stream feels better than a finish line. The evidence also
leaves the riskiest part, how fast to introduce new words, unsettled: learning
collapses once new words arrive faster than reviews can absorb them (Reddy et
al. 2016), and no rule that weighs new words against reviews has been
validated with learners.

## Decision

1. **Keep going is an optional stream after Today is Done.** When a language's
   Today is Done (its reviews are finished and any batch on offer was taken or
   declined), its Study page offers **Keep going**. Today, its finish line,
   New-word batches and the overview's due counts are unchanged, and Keep going
   is never part of the finish line. It is per language. (It was also kept out
   of the Study run, which has since been retired, #3527.)

2. **Each pull serves the highest-scoring item.** The candidates are the
   language's words in study that are not due, and, under Acquiring only, new
   words whose Study material is ready. Same-day repeats of words Keep going
   introduced, and of reviews answered Again in it, come first, as in Today.
   - A review scores the memory gain FSRS predicts for reviewing it now, times
     the word's reading weight, divided by the expected seconds a review takes.
   - A new word scores its reading weight times the memory it gains, over its
     full time cost: the introduction plus the reviews it will need over the
     following weeks. The charge is part of that cost, so both kinds of item
     are expected memory gained per second.
   - The **reading weight** is a number from the evidence ADR 0156 already
     uses: upcoming counts in the Current reading and other Started Books,
     Lookups, and library frequency. It is used only in Keep going; Today's
     batches keep the tiers of ADR 0156 decision 4.

   The score's meaning is expected memory gained per second, weighted by how
   soon the learner's reading needs the word. That is why it is accepted here
   although ADR 0136 rejected a blended score for new-word order "because it
   has no clear meaning". The formula and the reading weight are settled in the
   specification; the constants below are named, provisional and tuned there.

3. **The new-word rails are hard limits.** Keep going introduces new words one
   at a time, and they count against the same daily cap as New-word batches:
   30 words a Study day in all. The backlog brake applies to the total: with
   100 or more reviews forecast for the next Study day, no more than 10 new
   words that day; with 150 or more, none. Keep going may introduce fewer
   words than the rails allow, never more. The count is worked out from the
   words that entered study that Study day, without new stored state; if the
   specification finds that impossible, the question returns as a decision.
   Today offers a batch only while the day's new-word count leaves room for a
   full batch, so the two paths never add up past the cap. A new word in Keep
   going uses the introduction card Today uses, including **Already known**.

4. **An Early review is an ordinary review.** A review in Keep going of a word
   not yet due is an **Early review**. It is graded Again or Got it, scheduled
   by FSRS from its actual elapsed time, and logged like any review, so it
   moves the word's next due date and shrinks later due sets. It is told apart
   later by comparing its time with the due date in the logged state before
   it; there is no new grade, column or flag.
   - **Recall floor:** Keep going never offers a review whose predicted recall
     is above 0.97 (`KeepGoingRecallFloor`, provisional).
   - **Context:** an Early review of a Mature word is offered only when a
     Review context is ready for it, because showing a further sentence is the
     point of reviewing a Mature word early. ADR 0157 §3's fallback to the
     introducing sentence still applies to due reviews in Today. Opening Keep
     going plans Review contexts for its leading Mature candidates, limited per
     run like ADR 0157 §7's planning; nothing waits for it.
   - **Reason:** an Early review says why it was offered, such as "Coming up 3×
     in *Der Process*" or "Due in 9 days". Like the New-word reason, it is
     worked out when the card is shown and stored nowhere.

5. **Reading may choose which Early reviews are offered.** This amends ADR 0156
   decision 1, which keeps Device data from ever changing Study scheduling.
   Through the reading weight, Upcoming text and Lookups may now choose which
   word Keep going reviews early, and so, indirectly, when its next review
   falls. Reading still never grades, never makes a word Mature, never changes
   Today's due set, and is never evidence that a word is known; every Early
   review is answered by the learner.

6. **Keep going ends itself.** When no candidate scores above a stop threshold
   (`KeepGoingStopScore`, provisional), Keep going says "Nothing worth studying
   now" and ends. **End session** ends it at any time.

7. **Study status gates it.** An Acquiring language's Keep going offers Early
   reviews and new words. A Maintaining language's offers Early reviews only.
   A Paused language has no Keep going.

8. **Time costs and the new-word charge are fixed.** A review is expected to
   take 8 seconds and an introduction 20 (provisional). The new-word charge is
   the reviews a new word is expected to need over its first 30 days, at
   default FSRS parameters and 0.9 target recall, times the seconds a review
   takes. It is worked out once, offline, and recorded in the specification.
   Measuring answer time is not part of this decision.

9. **Whether Keep going replaces Today is decided later, on evidence.** After
   four to six weeks of use, the decision weighs how often Keep going is used
   and for how long, the Again rate of Early reviews against reviews answered
   when due, and the size of the next Study day's due set after a Keep going
   session, alongside the learner's own judgement. Each is worked out from the
   review log and Study progress.

## Consequences

- A learner with time left after Today can keep studying where it helps most:
  mostly words about to appear in their reading, before those words fall due.
- Early reviews of strong words add little and are not offered; the stream ends
  rather than drift into reviewing words the learner is almost sure to recall.
- Due dates move earlier for words reviewed in Keep going, so later due sets
  shrink. Today's finish line is unaffected on the day.
- Reading now has an indirect effect on scheduling, through which words are
  reviewed early. The learner still answers every review.
- New words can arrive one at a time after Today, never beyond the daily cap
  or the brake.
- Opening Keep going can prepare Review contexts sooner than one ahead, which
  calls the provider earlier and for words that might not have needed it for
  weeks. The per-run limit bounds that cost.
- FSRS parameters stay the defaults. Early reviews take the model further from
  the target retention its defaults were fitted around; the 0.97 floor limits
  how far.

## Alternatives considered

- **Replace Today with the stream now.** Rejected for now: it removes the
  finish line before there is any evidence the stream feels better, and it
  touches every Study surface at once. Decision 9 keeps the question open.
- **More batches instead of a stream.** Rejected: it keeps "ten new words or
  none" and never reviews early, which is where a stream helps most.
- **Total retention without reading weight.** Rejected: it ignores what the
  learner is about to read, which is what Mouseion knows and a flashcard app
  does not.
- **Reading weight for new words only, leaving ADR 0156 decision 1 intact.**
  Rejected: without it, Early reviews favour whatever FSRS says is weakest,
  regardless of what the learner will meet next. Kept as the fallback if the
  amendment in decision 5 proves wrong.
- **Replace ADR 0156's tiers with the score everywhere.** Rejected for now:
  Today's batches keep a proven order, and the score proves itself in Keep
  going first.
- **Offer Early reviews of Mature words without a ready Review context.**
  Rejected: an early review in the introducing sentence checks recall of a
  sentence the learner already knows, which is the weakest test a Mature word
  can get.
- **Price each new word with the FSRS workload simulator at runtime.**
  Rejected: `go-fsrs` has none, and with the cap and brake already bounding
  the risk, a fixed charge is easier to explain and revise.
- **A fixed session length or card count.** Rejected: it stops at an arbitrary
  point rather than when the remaining items stop being worth the time.
- **One stream across all languages.** Rejected for now: scores are not
  comparable across languages until the reading weight is proven within one.
- **Count reading itself as a review.** Out of scope. It would reverse ADR 0156
  decision 1 entirely, and no model of partial credit for exposure has been
  validated.

## Related

- [ADR 0134: Study is in-Mouseion vocabulary review](0134-study-in-mouseion-vocabulary-review.md)
  (extended)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0145: Each study language has a Study status and priority](0145-each-study-language-has-a-study-status-and-priority.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
  (decision 1 amended)
- [ADR 0157: Mature reviews rotate contexts](0157-mature-reviews-rotate-contexts.md)
- [Study](../features/study.md)
- [Scheduling alternatives for an on-demand Study stream](../research/study-scheduling-alternatives.md)
