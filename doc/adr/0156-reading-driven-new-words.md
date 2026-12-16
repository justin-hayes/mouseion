# ADR 0156: Reading-driven new words

Status: **Accepted; implemented (#3261); Boosts retired (#3280); decision 8 amended by ADR 0159; decision 4 amended by ADR 0160; decision 1 amended by ADR 0164; decisions 5 and 10 amended by ADR 0177; §1 (Lookup-driven ordering), §4 (Lookup tiers), §5 (Lookup counts for ordering), and §9 (Lookup reasons) superseded by [ADR 0194](0194-lookups-are-evidence-only.md)** · Date: 2026-12-04 ·
Author: Justin + OpenCode

Decided in [#3149](https://github.com/justin-hayes/mouseion/issues/3149),
specified in [#3261](https://github.com/justin-hayes/mouseion/issues/3261).
Supersedes [ADR 0141](0141-boosts-order-new-words-the-current-reading-is-a-focus.md)
for new-word ordering and sentence choice.
Amends [ADR 0143](0143-device-credentials-and-the-koreader-integration.md) §9,
[ADR 0152](0152-read-spans-come-only-from-what-a-screen-showed.md) §5,
[ADR 0153](0153-book-reading-state-is-a-projection.md) §7 and
[ADR 0155](0155-reading-spans-all-study-languages.md) §2. It changes no stored
shape and needs no migration.

## Context

Reading is the learner's primary learning activity, but Study ignores it when
it chooses new words. New words are the words of any active Boost first, then
every other candidate by frequency across the Books in Reading (ADR 0141). The
words of the chapter the learner is about to read wait behind the words of a
Book they finished months ago or have not opened, and a word they looked up
three times on a Device is treated like any other. The sentence that introduces
a word may come from any Book, including the unread part of the Book being
read, so Study can show a sentence from a page the learner has not reached.

Mouseion already holds the facts that would answer this: each Started Book's
Reading position, the analysed text after it, every Lookup and every Encounter.
ADR 0141, ADR 0143 §9, ADR 0152 §5 and ADR 0153 §7 keep them out of Study, and
the learner's only lever is a manual Boost.

The learner also cannot see whether Study helps their reading: nothing shows
how often they still look up words Study has made Mature.

## Decision

1. **Reading may order new words and choose their context.** Device data
   (Reading position, Upcoming text, Lookups and Encounters) may order new
   words and choose the context a word is studied in. It is never evidence that
   a word is known, and never changes Study progress, Study scheduling or
   grading. Mature stays the only claim of knowledge. In this change Reading
   position, Upcoming text and Lookups order new words; Encounters choose the
   introducing sentence only (decision 7), until there are enough of them to
   order by. This is the line every part below respects; everything else ADR
   0143 §9, ADR 0152 §5, ADR 0153 §7 and ADR 0155 say about Device data stands.
   No new setting steers it, and
   eligibility is unchanged: words in study, Discarded and held items stay out,
   non-vocabulary stays out, a Maintaining or Paused language takes no new
   words, and the batch cap and backlog brake are unchanged.
2. **Upcoming text is the next stretch of a Started Book.** It is the part of a
   Started Book's current analysis after its Reading position, limited to a
   horizon of the next 15,000 word tokens. The horizon counts word tokens in
   reading order: the occurrences that count towards Personal analyzed-Book
   occurrences, after Lemma corrections and Occurrence exclusions. Punctuation,
   non-vocabulary tokens and text the analysis leaves out are not counted. An
   anchor at sentence precision (`exact`, `unwrapped` or `element`) starts the
   Upcoming text at the anchored sentence; an anchor at `unit` precision starts
   it at the start of that unit. A Started Book with no anchor placed in its
   current analysis starts at its beginning; a Reading fraction or page is never
   turned into a start (ADR 0151, ADR 0152). On hold, Read and To Read Books
   have no Upcoming text, and neither has a Started Book without a current
   completed analysis or outside the study language.
3. **The unread part is everything after the Reading position.** It is worked
   out the same way as Upcoming text, without the horizon. It is used only to
   exclude sentences; nothing else reads it. One store-level read answers both
   for a language: for every Started Book of the owner in that language, its
   upcoming occurrence counts by effective vocabulary identity, and the bounds
   of its unread part. It reuses the reading-state projection and the resolved
   Reading position anchors, and stores nothing.
4. **New words are ordered in tiers.** Boost items lead, unchanged (ADR 0141
   §2), until Spec B. After them, a word is placed in the first tier it
   qualifies for:
   1. **Tier 1**: upcoming in the Current reading and looked up at least once.
   2. **Tier 2**: upcoming in the Current reading at least `UpcomingMinCount`
      (2) times.
   3. **Tier 3**: upcoming in another Started Book at least `UpcomingMinCount`
      times.
   4. **Tier 4**: looked up at least `LookupMinCount` (2) times, in any Book of
      the language.
   5. **Tier 5**: everything else in today's order: frequency over every Book
      in Reading, words and Idioms together, with today's tie-break.

   Tiers 1 and 2 rank by upcoming count in the Current reading, tier 4 by Lookup
   count, and tier 3 by the largest upcoming count in any one other Started
   Book; that Book is the word's **tier Book**, and a tie goes to the Book read
   most recently. Every tier breaks remaining ties by today's frequency order.
   The Current reading orders only in its own study language: while it is in
   another language, tiers 1 and 2 are empty and that language's Started Books
   fall in tier 3. Idioms
   take no part in tiers 1 to 4 and stay in tier 5 with today's Corpus-frequency
   ranking, because Idiom counts are per Book, not per position. The horizon and
   the two thresholds are named constants in the domain package, not
   configuration.
5. **Lookups count by resolved identity.** A Lookup counts once it resolves to
   an occurrence whose effective vocabulary identity is the word. Unresolved
   Lookups count nothing. Every Lookup the learner has made counts, with no time
   window.
6. **The ordering is pure.** The stream-ordering function, today
   `OrderStudyStream` with `StudyStream`, takes the reading signals alongside
   the candidates and Boosts: the Current reading's upcoming counts, the other
   Started Books' upcoming counts with their Last read, and the Lookup counts
   per identity. It returns the ordered stream with, for each item, its tier and
   the evidence behind its reason. It reads no stored state. Preparation follows
   the new order; planning and the preparation window are unchanged and consume
   the ordered stream as today. Planning is also queued, coalesced like the
   existing triggers, when a Device report moves a Started Book's Reading
   position or records Lookups for a Book in a study language. Ready material
   for a word that drops back in the order is kept, not discarded.
7. **The introducing sentence prefers what the learner has met.** Among
   sentences that pass the existing quality gate, Study material for a new word
   prefers, in order: first, a sentence the learner has met, one holding an
   Encounter of the word, the most recent Encounter first; second, for an item
   on an active Boost, the boosted Book, unchanged from ADR 0141 §3 until Spec
   B, and otherwise the Book that earned the word its tier (the Current reading
   for tiers 1 and 2, the tier Book for tier 3, and no Book preference for tiers
   4 and 5); third, today's ranking across the Corpus.
8. **No sentence comes from an unread part.** Study never chooses a sentence
   from the unread part of a Started Book, for words or Idioms, at any step.
   The Book preference in decision 7 therefore draws only on the already-read
   part. A word whose only passing sentences lie in unread parts is not marked
   unpreparable for that reason: it waits and is tried again when the position
   moves or other evidence changes. Ready material for a word not yet
   introduced whose sentence now lies in an unread part is prepared again before
   the word is offered, and meanwhile the batch uses other ready words. Material
   for a word already in study is never replaced by this rule, and a Study
   material refresh keeps pinning the same occurrence. Idioms keep their own
   sentence rules apart from the no-spoiler rule. **Fluency contexts are outside
   the no-spoiler rule until Specs D1/D2**: Fluency still draws its contexts from
   the whole Corpus (`scoreOccurrences` passes no unread bounds), and its own
   no-spoiler rule follows with those specs.
9. **The card says why the word was offered.** The **New-word reason** is shown
   on the introduction card before the answer, in the card's header area, not
   with the Gloss:
   - tier 1: "Coming up N× in *Title* · you looked this up M×";
   - tier 2: "Coming up N× in *Title*";
   - tier 3: "Coming up N× in *Title*";
   - tier 4: "You looked this up M×".

   Boost items and tier 5 show no reason, and a review card never does. The
   reason is worked out for the one word when the card is shown, from current
   evidence, and stored nowhere; a word that no longer qualifies for any tier
   shows none. The Book title carries the Book's language for pronunciation.
10. **The Study evidence page shows whether Study helps reading.** A per-language
    page at `/{language}/study/evidence`, like `/{language}/study/reports`, is
    linked from each language's row on the Study overview, Paused languages
    included. It is read-only, computed on read and stored nowhere. Its first
    table, **Lookups per 100 Encounters**, has one row per state of the word at
    the moment it was met: not in study (a Discarded word counts here); in
    study, not Mature; Mature, in a form Study has shown; and Mature, in a form
    Study has not shown. The columns are Encounters, Lookups and Lookups per 100
    Encounters; a rate with no Encounters shows a dash.

    The state at a moment is rebuilt from the review log: a word is in study
    from its first graded review or Already-known answer, and Mature while the
    scheduling state after its latest review before that moment has an interval
    of at least 21 days; an Already-known answer makes it Mature from that
    moment. The forms Study has shown before a moment are the target surfaces of
    every Study material a graded review or Already-known answer displayed
    before then, superseded material included, and the forms of Fluency contexts
    the learner responded to before then. An Encounter is classified at its Read
    span's time and a Lookup at its own time. Only Encounters and resolved
    Lookups of words (effective vocabulary identities) in the language's
    analysed Books count; Idioms are not counted. An empty state explains that
    the page fills from Device reading and links to Devices. The classification
    is a pure domain function taking an identity's review history, the forms
    Study showed with their times and the moment of an event; Encounters and
    Lookups are aggregated per language in the store layer.
11. **Boosts lead during the transition.** Boosts keep working and their items
    still lead the new-word stream until Spec B, the follow-up change that
    retires them. A Boost's words
    are introduced in its Book when that Book has a good, already-read sentence,
    so Boost behaviour changes only by the no-spoiler rule. Spec B retires
    Boosts, and the accepted loss is that a learner can no longer get ready for
    a To Read Book before opening it.

## Consequences

- The words of the chapter the learner is about to read come first, and a word
  they keep looking up comes before plain frequency order. New words are
  reordered as they read on, without an action, and new Lookups count soon after
  they sync.
- A learner with no Device data, or with no Started Book, sees today's order:
  tiers 1 to 3 need a Started Book and tier 4 needs a Lookup. An unanalysed
  Started Book contributes no Upcoming text until it is analysed.
- The introduction card explains the reading evidence for tiers 1 to 4 and says
  nothing for a Boost or a frequency-ordered word, so it never guesses.
- Study can no longer introduce a word from a page the learner has not reached.
  A word whose only good sentences are ahead waits rather than being marked
  unpreparable, and material prepared from a part that has since become unread
  is replaced before it is offered.
- The evidence page makes the learner's dictionary use visible per Study state.
  It derives every Encounter in the language on each read; if that is too slow on
  a realistic Corpus, the period narrows and Encounters are never stored (ADR
  0152 §3).
- Nothing new is stored: Upcoming text, tiers, reasons and the evidence table
  are worked out when needed, so they can never disagree with the stored facts.
- Boosts still override reading order until they retire, so the transition
  keeps the manual lever the learner already has.

## Alternatives considered

- **Keep ADR 0141's Boost-only ordering.** Rejected: reading is the learner's
  primary learning activity, and a manual Boost is a poor substitute for the
  reading position, the text after it and the words the learner keeps looking
  up.
- **Estimate the position from a page fraction or percentage.** Rejected: that
  is the guess ADR 0151 and ADR 0152 forbid, and it would move the no-spoiler
  boundary by edition and layout.
- **Store Upcoming text, tiers or reasons.** Rejected: each depends on the
  current analysis and the current position, so a stored one goes stale; the
  facts are already held.
- **Use Encounters as an ordering signal now.** Deferred: Encounters choose the
  introducing sentence, but there are too few weeks of them yet to order by.
- **A horizon based on reading pace, or a new steering setting.** Deferred and
  rejected: 15,000 tokens is one named starting constant, and the learner's
  levers stay Study status, taking or declining batches, Discard and Already
  known.
- **Show the tier on Today or Book detail.** Rejected: it adds a surface for no
  action the learner can take; the introduction card already explains the one
  word.
- **Retire Boosts in the same change.** Deferred to Spec B, so the transition
  keeps the promise a learner has already made with a Boost.

## Related

- [ADR 0135: Study reports hold a word or replace its context](0135-study-reports.md)
  (a Study report is not Study evidence)
- [ADR 0136: Study replaces Known vocabulary and the Prepared deck](0136-study-replaces-known-vocabulary-and-prepared-deck.md)
- [ADR 0141: Boosts order new words; the Current reading is a focus](0141-boosts-order-new-words-the-current-reading-is-a-focus.md)
- [ADR 0143: Device credentials and the KOReader integration](0143-device-credentials-and-the-koreader-integration.md)
- [ADR 0151: A Reading position comes only from Devices](0151-a-reading-position-comes-only-from-devices.md)
- [ADR 0152: Read spans come only from what a screen showed](0152-read-spans-come-only-from-what-a-screen-showed.md)
- [ADR 0153: Book reading state is a projection of learner assertions and Device signals](0153-book-reading-state-is-a-projection.md)
- [ADR 0155: Reading spans all study languages](0155-reading-spans-all-study-languages.md)

## Amendment (2026-12-05)

[ADR 0159](0159-study-quotes-only-text-the-learner-has-read.md) amends decision
8: the unread part after the Reading position is replaced by **Read text**, the
sentences a Book's counting Read spans cover entirely. No sentence comes from
outside Read text, for words or Idioms, in any Book workflow bucket, and a Book
with no counting spans has no Read text, the Read bucket included. The decision's
waiting, re-preparation and already-in-study rules are unchanged. **Fluency
contexts stay outside the no-spoiler rule until Specs D1/D2**, as decision 8
says.
