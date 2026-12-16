# ADR 0194: Lookups are evidence only

Status: **Accepted; implementation follows [#4135](https://github.com/justin-hayes/mouseion/issues/4135); §3 and §4 superseded by [ADR 0196](0196-coming-up-is-retired.md)** · Date: 2026-12-16 · Author: Justin + OpenCode

Specified in [#4135](https://github.com/justin-hayes/mouseion/issues/4135).
Supersedes parts of [ADR 0156](0156-reading-driven-new-words.md) (§1, §4, §5
and §9), [ADR 0177](0177-lookups-count-once-per-occurrence.md) as it applies
to ordering, [ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md)
§3's looked-up exclusion,
[ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md) §5
and §10's cancelling Lookup, and
[ADR 0191](0191-the-checklist-merges-priming-and-screening.md)'s pre-screen
clause, and corrects [ADR 0157](0157-mature-reviews-rotate-contexts.md) §10's
Lookup line (§6 lists each). It changes no stored shape and needs no
migration: nothing stores a tier, a Lookup count for Study or a pre-screen
cancellation.

## Context

A **Lookup** is a dictionary lookup the learner made while reading on a
Device. It is meant to tell the learner how hard their reading was and, on the
Study evidence page, whether Study is helping (Lookups per 100 Encounters, by
Study state; ADR 0156 §10, ADR 0177). Until now it also steered Study in three
ways:

1. **New-word ordering.** A word upcoming in the Current reading and looked up
   once led the new-word stream (ADR 0156 tier 1), a word looked up at least
   `LookupMinCount` times anywhere in the language followed the Started Books
   (tier 4), and the introduction card said "you looked this up M×".
2. **Primer selection.** Primer never offered a word the learner had looked up
   (ADR 0178 §3).
3. **Pre-screening.** A resolved Lookup cancelled a Pre-screened word's
   Already-known claim, so the word was introduced as an ordinary new word
   instead of waiting until the learner met it in Read text (ADR 0190 §5,
   ADR 0191 §4).

A Lookup is a noisy signal: a learner looks a word up to check a nuance,
confirm a guess, or by accident, not only when the word is unknown. Reading
position and Upcoming text already order new words well, so the Lookup tiers
add complexity for little gain. Above all, while Lookups change what Study
offers, Lookups per 100 Encounters is no longer a clean measure of whether
Study helps reading: Study is partly shaped by the evidence meant to judge it.

## Decision

### §1 Lookups are evidence only

A Lookup never orders new words, decides Primer eligibility, lifts a
pre-screen, chooses a sentence, or changes Study scheduling or grading. It is
never evidence that a word is known; Mature stays the only claim of knowledge.
Mouseion keeps receiving, storing and resolving Lookups, counts them once per
occurrence (ADR 0177), shows them on the Book's Lookups section and the Book
word list, and counts them on the Study evidence page, as before.

Lookups do not drive Study until the Study evidence page shows they predict
something and an ADR says so.

### §2 New words are ordered in three tiers

After Study's eligibility rules (unchanged), a new word is placed in the first
tier it qualifies for:

1. **Tier 1**: upcoming in the Current reading at least `UpcomingMinCount` (2)
   times, ranked by that count.
2. **Tier 2**: upcoming in another Started Book at least `UpcomingMinCount`
   times, ranked by its best single Book's count. That Book is the word's
   **tier Book**, chosen as before: on a tie, the Book read most recently, then
   the Book ID.
3. **Tier 3**: frequency across the Books in Reading, words and Idioms
   together, with today's tie-break.

Equal upcoming counts in tiers 1 and 2 fall back to frequency order, then kind
and key. Idioms take no part in tiers 1 and 2 and stay in tier 3, because Idiom
counts are per Book, not per position. The Current reading orders only in its
own study language, as before. A word the learner looked up repeatedly is
ordered like any other: by frequency unless one of the upcoming tiers places
it.

The **New-word reason** is "Coming up N× in *Title*" for tiers 1 and 2, naming
the Current reading or the tier Book, and there is none for tier 3 or for a
review. It is still worked out from the word's placement when the card is
shown, and stored nowhere. The introducing sentence's Book preference follows
the tier as before: the Current reading for tier 1, the tier Book for tier 2,
and no Book preference for tier 3.

### §3 Primer ignores Lookups

Primer eligibility no longer leaves out a word the learner has looked up. A
word coming up soon and often that the learner looked up but never met is
offered as a Primer word. Every other ADR 0178 §3 rule stands, including the
"never met" check: a word with an Encounter in any Book of the language is
still left out. The Primer order is unchanged: words that qualify are ranked by
their count of upcoming occurrences within the Primer span, then by earliest
occurrence, then by the frequency order that is now tier 3.

### §4 A Lookup does not lift a pre-screen

A **Pre-screened word** is a word with an Already-known answer on a Coming up
Checklist page and no Study progress; a Lookup no longer cancels it. It enters
study as Already known only when the learner meets it in Read text, and ADR
0190 §5 otherwise stands: its first review confirms the claim, and it never
expires.

Pre-screening is worked out on read, never stored, so a word a Lookup released
before this change and not yet in study becomes Pre-screened again, with no
backfill and no new flag. A word already in study keeps its progress, and a
word already in a daily plan stays planned for that Study day: becoming
Pre-screened again is not a reason an entry leaves the plan (ADR 0193 §6 and
§7).

### §5 Review-context preparation reads no Lookups

Review-context preparation reads no Lookups. This corrects ADR 0157 §10's line
that preparation reads Lookups as a form source, which was never implemented.
ADR 0157 §16 stands: Lookups of Mature words are collected as evidence for the
open question of progress per meaning, and nothing in Study acts on them.

### §6 Supersessions

- **ADR 0156 §1** (Lookups may order new words), **§4** (tiers 1 and 4, the
  looked-up tiers, and the five-tier numbering), **§5** (Lookups counted for
  ordering) and **§9** (the "looked this up" New-word reasons) are superseded
  by §1 and §2. The rest of ADR 0156 stands, and its planning triggers are
  unchanged.
- **ADR 0177** is superseded as it applies to ordering. Its once-per-occurrence
  count still governs the evidence counts: the Study evidence page, the Book's
  Lookups section and the Book word list.
- **ADR 0178 §3**'s exclusion of a word with a resolved Lookup is superseded by
  §3.
- **ADR 0190 §5**'s "A Lookup cancels it" and **§10**'s cancelling Lookup in
  the computed Pre-screened word are superseded by §4.
- **ADR 0191 §4**'s pre-screen clause, "cancelled by a resolved Lookup", is
  superseded by §4.
- **ADR 0157 §10**'s line that preparation reads Lookups as a form source is
  corrected by §5.

## Consequences

- The reading signals and a word's placement carry no Lookup count, and
  `LookupMinCount` goes. The tiers are renumbered 1 to 3.
- The Primer selection facts lose the looked-up set, and the one Pre-screened
  rule, used by Primer, the Pre-screened read, Checklist screening and the
  daily plan's blocked new words, loses its resolved-Lookup fact. The Study
  reads of Lookup counts that served them are deleted; the Study evidence
  page's own Lookup query, the Book word list's Lookup mark and the reading
  history's Lookup count are unchanged.
- Lookups per 100 Encounters no longer measures anything Study itself chose
  through Lookups, so it is honest evidence about whether Study helps reading.
- Recording or resolving Lookups for a Book still queues Study planning
  (ADR 0156 §6); the plan it produces no longer depends on them.
- A learner who looked a word up to check a nuance keeps their Already-known
  answer, and a word looked up once in the Current reading no longer jumps the
  new-word stream.

## Alternatives considered

- **Keep the Lookup tiers and reasons.** Rejected: one stray or confirming
  lookup moved a word to the front, and Study shaped by Lookups makes the
  Lookups-per-Encounter measure circular.
- **Keep only the cancelling Lookup on pre-screens.** Rejected: a learner looks
  words up to confirm a nuance as often as to learn them, and meeting the word
  in Read text already confirms or tests the claim at its first review.
- **Replace Lookups with another Device signal** (Encounters, Highlights).
  Out of scope; any future Study use of Device data needs evidence and its own
  ADR.

## Related

- [ADR 0156](0156-reading-driven-new-words.md): reading-driven new words.
- [ADR 0157](0157-mature-reviews-rotate-contexts.md): Review contexts.
- [ADR 0160](0160-study-frequency-floor.md): the Study frequency floor.
- [ADR 0177](0177-lookups-count-once-per-occurrence.md): Lookups count once per
  occurrence.
- [ADR 0178](0178-primer-words-prepare-the-learner-for-upcoming-reading.md):
  Primer words.
- [ADR 0190](0190-priming-is-its-own-surface-and-primer-cards-pre-screen.md)
  and [ADR 0191](0191-the-checklist-merges-priming-and-screening.md):
  Pre-screened words and the Checklist.
- [ADR 0193](0193-one-daily-session-works-from-a-daily-plan.md): the daily
  plan.
