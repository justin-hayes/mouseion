# ADR 0153: Book reading state is a projection of learner assertions and Device signals

Status: **Accepted; implemented (#3135, #3146); amended by ADR 0155 (decision 2: one Current reading across all languages, with stand-ins), ADR 0156 (decision 7: reading may order new words), ADR 0162 (decision 2: tier 1 ranks by when the latest qualifying day last ended) and ADR 0163 (decision 6: its "until Classical EPUBs are served" condition ends)** · Date: 2026-12-01 ·
Author: Justin + OpenCode

Tracked by [#3110](https://github.com/justin-hayes/mouseion/issues/3110) (spec
[#3109](https://github.com/justin-hayes/mouseion/issues/3109)). Amends
[ADR 0078](0078-book-dispositions-and-current-reading.md),
[ADR 0086](0086-reading-working-desk-hidden-visibility-and-concordance.md) §9,
[ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md) and
[ADR 0143](0143-device-credentials-and-the-koreader-integration.md) §9. It
settles the stored shape before any SQL is written (ADR 0038, ADR 0070).

## Context

A Book's reading state is currently written by hand. The learner presses Read
next to make a Book the Current reading, End to leave it, Finish to record a
completion, and Read again to return a Read Book to To Read, and a To Read
disposition carries the rest. Some of the state is already derived: the visible
Reading bucket comes from the disposition and the Reading history in a fixed
precedence. But the learner has to keep the inputs right, and finishing only
works for the Book Mouseion already believes is current.

Meanwhile the learner's Device reports where they are and how long they read:
progress, Page visits, Read spans, and now the Book status KOReader keeps in its
sidecar. Those signals are treated as signal only (ADR 0143 §9): they never
change the Book, so a Book finished in KOReader has to be finished again in
Mouseion. That duplication is the immediate problem. The larger one is that a
manual state that a Device can also know about can drift from what actually
happened, and no surface can tell which one is right.

## Decision

1. **Stored facts are all a Book's reading state rests on.** Four kinds of fact
   are written: membership (a Book is in the learner's Reading, added and
   removed by the learner); a Previously read assertion; Reading completions,
   which are append-only except that a Device may withdraw the completion it
   recorded itself; and Device signals (progress, Page visits, Read spans and
   Book status reports), kept under the Document digest like every other Device
   signal. Nothing else about a Book's reading state is stored.
2. **The reading state is worked out from those facts.** A Book's bucket
   follows its latest **reading event**. Its reading events are the Book status
   reports of its linked Document digests, from every Device, and its Reading
   completions, including Previously read. They are ordered by date (a report's
   status date, a completion's UTC date), then by time (when the plugin saw the
   report, when the completion happened), so the order reports arrive in does
   not matter.
   - **Device openings:** KOReader sets a Book's status to Reading by itself
     when the Book is first opened on a Device. A Device's first Reading report
     for a Book is therefore a Device opening, and a Device opening never
     overrides a Finished or On hold status another Device reported earlier.
   - **To Read:** the Book has no reading event.
   - **Started:** its latest reading event is a Reading status.
   - **On hold:** its latest reading event is an On hold status.
   - **Read:** its latest reading event is a Finished status or a Reading
     completion. Reopening a Book in KOReader does not change its status, so
     rereading starts with Mark as reading on the Device.
   - **Current reading:** the Started Book in each language with the latest
     Reading day of 5 minutes or more of Device reading since the event that
     made it Started; a tie goes to the larger Reading time that day. A Reading
     day is the Page visit boundary the Reading time already uses, not a
     calendar day. A Started Book with no such day is never current, so opening
     a Book to look at it does not take the Current reading. It is derived from
     the same facts, so it needs no analysis.
3. **The manual lifecycle retires.** Read next, End, Finish, Read again and the
   To Read disposition go, together with the analysis freeze that starting
   currently performs for the Current reading. The learner expresses intent by
   adding a Book to Reading and reading it; they assert history with Previously
   read; the rest is derived.
4. **Finishing happens only through KOReader's Book status.** A status turning
   Finished on a Device records a Reading completion for the linked Book, dated
   when it happened, with the effects Finish has today. Taking the status back
   to Reading or On hold on that same Device withdraws the completion that
   Device recorded when the new status date is within one day of the Finished
   report's status date, so an accidental tap leaves no false history; a change
   later than that is a reread that keeps the completion, and finishing again
   adds a second one. A report withdraws only a completion whose Finished report
   it was observed after, and a Finished report observed before a later Reading
   or On hold report for the digest records nothing, so arrival order does not
   change the result. No other completion is ever withdrawn, and a Book not in
   Reading is unaffected. Completions are Reading history; the bucket follows
   the latest reading event either way, so a mistaken tap taken back leaves the
   Book Started whether or not its completion is withdrawn.
5. **Membership is the learner's alone.** Device reading never adds a Book to
   Reading. A Device can start, advance or finish a Book that is in Reading and
   never one that is not.
6. **Classical Books are To Read or Read only**, until Classical EPUBs are
   served, so Device reading cannot start one.
7. **ADR 0141 stands.** Reading state never affects Study, Boosts or coverage;
   finishing a Book still records history only (ADR 0136).
8. **Delivery is split.** This change records the model and #3109 delivers the
   finishing half: a Device's Book status records and withdraws completions.
   A follow-up spec delivers the switchover that derives the reading state and
   retires the manual actions.

## Consequences

- A Book's reading state is a function of the stored facts, so no surface can
  disagree with them, and the order reports arrive in does not matter. A
  repeated status records nothing new, a report is applied at most once, and a
  withdrawal restores the state the remaining facts imply: it takes back only a
  completion whose Finished report it was observed after and whose status date
  is within one day, so a late report and a reread both leave the right state.
- Reading history stays append-only for the learner and every Device: the one
  narrow exception is a Device withdrawing the completion it recorded. A manual
  completion, or another Device's, is never withdrawn.
- Finishing no longer depends on the Current reading: any Book in Reading can
  be finished from the Device, and finishing the Current reading ends the role
  as Mark reading finished does today.
- Statuses for unlinked Documents are kept under their digest and applied when
  the Document is linked, in time order, inside the existing linking
  transaction. Linking therefore brings in history, as it brings in progress,
  Reading time and Read spans.
- For a transition, this change keeps writing the disposition value and clearing
  the role that Finish writes today, so the current surfaces keep working until
  the switchover replaces them. `book_dispositions`, `primary_goals` and the
  analysis freeze become transitional rather than the model.
- A learner with an older plugin is unaffected: Mark reading finished keeps
  working until the switchover.
- A Book finished in KOReader before the integration existed appears as Read
  with a completion dated by its sidecar, unless the learner already has a
  completion on or after that date.
- On hold is a bucket. Putting a Book aside on the Device takes it out of
  Started without removing it from Reading, and setting it back to Reading
  resumes it.
- A Device on a plugin that does not report Book status contributes no
  reading events, so its Books stay To Read until another Device reports them.

## Alternatives considered

- **Started from Device reading.** A Book would be Started after 5 minutes of
  Device reading in a Reading day after its latest completion, and Read
  otherwise. Rejected: a completion known only by its date is dated noon UTC,
  so reading later that day made a finished Book Started again, as did reading
  the afterword after marking it Finished; checking something in a Read Book
  counted as a reread; and nothing ever took a Book out of Started. The Book
  status already says what the learner means, so Device reading only decides
  which Started Book is current.
- **Mirroring each Device's current Book status.** Rejected: the sidecar keeps
  one status and its date, with no history, and holds one per Device and per
  digest. The reports, kept as they arrive and ordered by date, give the
  history and a single answer across Devices.

- **A stored role set by the Device.** The plugin's report would write the
  Current reading role directly. Rejected: the role would then have two
  writers, so a late or repeated report could overwrite a decision the learner
  made, and nothing could say which one was right. Deriving the role from the
  facts makes the order of reports irrelevant.
- **Finishing from the position.** Reaching 100% or the end of the main text
  would finish a Book. Rejected: that is where the learner ended up, not what
  they asserted; the back matter, an appendix or a skimmed ending would finish
  Books nobody finished, and a Book finished before the last screen would not.
- **Keeping the manual overrides.** Read next, End, Finish and Read again would
  stay beside the Device signals. Rejected: two sources for one state disagree
  as soon as they diverge, and a Device withdraws its own completion only if it
  can tell that completion from the learner's. One set of stored facts with one
  derivation keeps both true.

## Related

- [ADR 0078: Book dispositions and current reading](0078-book-dispositions-and-current-reading.md)
- [ADR 0086: Reading Working desk, independent Hidden visibility, and corpus-wide Concordance](0086-reading-working-desk-hidden-visibility-and-concordance.md)
- [ADR 0107: Analysis pipeline identity and learner-confirmed Analysis updates](0107-analysis-pipeline-identity-and-analysis-updates.md)
- [ADR 0141: Boosts order new words; the Current reading is a focus](0141-boosts-order-new-words-the-current-reading-is-a-focus.md)
- [ADR 0143: Device credentials and the KOReader integration](0143-device-credentials-and-the-koreader-integration.md)

## Amendment (2026-12-04)

[ADR 0156](0156-reading-driven-new-words.md) narrows decision 7: reading state
may order new words. The Current reading, the other Started Books, Upcoming text,
Lookups and Encounters order new words and choose the sentence that introduces
one; they are never evidence a word is known and never change Study progress,
scheduling or grading. Boosts still lead during the transition, and finishing a
Book still records history only (ADR 0136).
