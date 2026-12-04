# Study

Status: **Accepted; implemented, and the only vocabulary workflow since the Study cutover (ADR 0136)** · Date: 2026-11-25 · Updated: 2026-12-04 · Decisions:
[ADR 0134](../adr/0134-study-in-mouseion-vocabulary-review.md),
[ADR 0135](../adr/0135-study-reports.md), [ADR 0133](../adr/0133-per-language-card-policy.md),
[ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)
(the cutover, see [After the pilot](#after-the-pilot-the-cutover)),
[ADR 0138](../adr/0138-study-for-source-evidence-languages.md) (Latin and
Ancient Greek),
[ADR 0157](../adr/0157-mature-reviews-rotate-contexts.md) (Review contexts in
Mature reviews)

Specified in
[Spec: Study pilot](https://github.com/justin-hayes/mouseion/issues/2691).
The terms **Study**, **Study day**, **Today**, **New-word batch**, **In study**,
**Study progress**, **Mature**, **Study material**, **Learned meaning**,
**Review context**, **Fluency**, **Fluency context** and **Study report** are
defined in [`CONTEXT.md`](../../CONTEXT.md), together with **Upcoming text**,
**New-word reason** and **Study evidence**. Reading-driven ordering and the
evidence page are decided by
[ADR 0156](../adr/0156-reading-driven-new-words.md); Mature reviews rotating
contexts and the D2 gate are decided by
[ADR 0157](../adr/0157-mature-reviews-rotate-contexts.md).

## Motivation and goal

Before Study, a learner reviewed Mouseion's vocabulary in their own Anki, on
their phone. The loop was slow: nothing arrived until a whole Prepared deck was
ready, downloaded and imported. The words were tied to one Book, while learning
a language is a continuous project. Each word was seen in one sentence, so the
learner learned the sentence rather than the word in its other forms. And
finishing a Book accepted the whole snapshot into Known vocabulary, whatever was
learned. At the cutover ([ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md))
Study replaced both the Prepared deck and Known vocabulary; the sections below
describe the pilot's design and say where the cutover changed it.

The goal: Mouseion is the place where the learner learns and reviews
vocabulary from their reading, on their phone, as material becomes ready.

## What Study is

Study is a phone-first page for each study language, at `/{language}/study`
(`/study` is the overview of every language, below), laid out
for a compact screen with large tap targets so it can be used one-handed. Today's
cards open in a focus layout: the main navigation gives way to a header with
**End session** (back to the overview) and the batch's progress, so one card is
on screen at a time. It is used online only, over the tailnet like the rest of Mouseion. It is one
continuous stream of words from the learner's analysed library, on one card
surface, in three phases each Study day:

1. **Today's reviews**, graded.
2. **New-word batches**, optional.
3. **Fluency**, ungraded and open-ended (milestone 2).

The work has two milestones. Milestone 1 is Today: reviews and New-word
batches. Milestone 2 is Fluency, built during the pilot's first month, because
a word that never lapses first becomes mature about four weeks after it is
introduced. The pilot runs for about eight weeks on German.

## The Study overview

`/study` lists every study language the learner has, in the learner's Study
priority order, each a card with a **Continue** link to that language's Today at `/{language}/study`. A card shows the
reviews still due today in that language, counted by the rule Today and the
Study tab's due chip count by (the chip is the sum of these rows, leaving out Paused languages), or **Done** when none are. A language Study does
not serve yet comes last, after the Paused group, with no count and no link, marked "Study not
available yet". A served row also shows the New-word batches still on offer
today, such as "2 batches left", or "None today" when the daily cap is reached
or the backlog brake allows no more. Batches taken or declined count against
it, and before the reviews are finished it is the figure on offer after them.
A Maintaining or Paused language shows "No new words (Maintaining)" or "No new
words (Paused)" instead. Every served row, Paused included, also links to that
language's [Study evidence](#study-evidence) page.
Each served row shows the language's Study status and a control to change it
(see Study status below); the rows follow the learner's Study priority (see Study priority below), and Paused languages sit in a collapsed group after the others. When the due counts cannot be read, the rows and links
stay and each says its count is unavailable.
The same languages as the language picker appear: those with
Books, and those with Study progress but no Books.

The Study tab opens the overview from every page, including pages without a
study language, and is the current destination on the overview, on each Today and
on Study reports and remediation pages.

When some language has work left, the overview offers **Start all** above the
list (see Study run below). The button is hidden when no language has work
left. When the due counts cannot be read the overview says Start all is
unavailable and to reload, instead of leaving it out silently.

The overview is only a list. Opening it prepares no Study material, reconciles
nothing, records no batch offer and does not change the Last study language. It
is not a shared Today: each language's reviews, batches and Fluency stay on its
own page.

### Study status

Each study language Study serves has a **Study status**: Acquiring, Maintaining
or Paused ([ADR 0145](../adr/0145-each-study-language-has-a-study-status-and-priority.md)).
The learner chooses it from the language's row on the overview, and a message
names the language and its new status. A language never chosen is Acquiring, so
nothing changes until the learner chooses. A status is the learner's own and
never adds a study language: the set stays derived from Books and Study progress,
and a chosen status is kept when the language's last Book is removed and is there
when a Book of that language returns. A language Study does not serve has no
control and refuses a status. Choosing a status changes no progress or material; the status decides what is prepared (see Preparation), and choosing Acquiring queues planning at once.

A **Paused** language moves into a group at the end of the overview, after the
other served languages and before those Study does not serve. The group is
collapsed and says how many languages it holds; each Paused row inside it still
shows its own due count and status control. A Paused language's reviews still
fall due, its Today still opens and serves them, and the Study tab's due chip
leaves it out: the chip is the total over Acquiring and Maintaining languages,
and is absent when only Paused languages have reviews due.

### Study priority

The learner orders their study languages with **Move up** and **Move down** on
each Study overview row, after the row's status control. The overview keeps that
order every day. Priority orders things only: it never shares out New words, the
cap, the backlog brake or preparation between languages, and the due chip, Today,
Boosts and the Last study language ignore it.

The order is one rule: served languages that are not Paused first, placed ones by
their position and then unplaced ones by language name; then the Paused group,
ordered the same way; then languages Study does not serve, by name. Ties in
position break by name. Nothing is placed until the learner moves a row, so a
new language, which has no place, comes after the placed ones, by name.

A move swaps the language with its neighbour in its group (the Paused group, or
the other served languages). When any language in that group was never placed, or two share a position,
the move first records every served language, in both groups, as 1 to n in one
order (placed ones by position, then unplaced ones by name, ties by name,
whatever the group), then swaps the two neighbours' positions. Within either
group that order is the displayed one, so the move does what the page showed and
the others keep their relative order; across the groups each language keeps its
place, so a language that is un-paused later lands where its position puts it
among the others. A language at either
end of its group has no control for that direction, and a move past an end,
for a language Study does not serve or for one that is not a study language is
refused with a message that says nothing changed and leads back to Study. A language Study does not serve has
no controls. After a move the page returns to the moved row with a message naming
the language and its new place; if the row is in the Paused group, the group is
open.

Pausing and un-pausing never rewrite a position, so un-pausing returns a language
to the place its position gives it. Positions are relative, so gaps do not matter, and
two languages that share one break by name. A position is kept, like a status, when the language's last Book is
removed and is there when a Book returns; it never adds a study language.

## Today

### The Study day

The Study day begins at 05:00 in Europe/Berlin, so reviews after midnight count
towards the day the learner is finishing. The boundary stays correct across
daylight-saving changes: a changeover never makes reviews disappear or doubles
them. The hour is a pilot constant, not a learner setting.

### Reviews

- Each card shows the sentence with the target word marked. **Show answer**
  reveals the Gloss, the sentence translation and the word's citation
  headword.
- **Mature reviews rotate contexts.** A review rotates when the word is Mature
  before it, with an interval of at least 21 days. It shows the word's oldest
  ready, unused, still-valid **Review context**: a study context other than its
  Study material, agreeing with its Learned meaning. Learning and relearning
  reviews, including a same-day repeat after Again, keep the introducing
  sentence, and a lapse needs no special rule: the next review after the word
  re-matures rotates again. Only words rotate; an Idiom keeps its one sentence.
  Rotation applies in every Study status and in the source-evidence languages,
  whose contexts carry their cited senses. When no Review context is ready the
  review uses the introducing sentence; a review never waits for preparation.
- **How a Review context is chosen.** Preparation prefers, in order: a form met
  in an Encounter that Study has not shown, the sentence of the latest such
  Encounter first; a form in Upcoming text that Study has not shown; any form
  other than the introducing form; then a different sentence in the introducing
  form. Candidate sentences pass the same quality gate as Study material, lie
  outside named entities, speaker labels and avoided Idioms, and are not the
  introducing sentence, a sentence already used or assessed for the word, or one
  retired by an Unsuitable-context report. **No sentence comes from the unread
  part of a Started Book**, including a form drawn from Upcoming text. Each
  candidate gets its own Gloss and translation through the same agreement check
  Fluency uses; a disagreement is kept with its reason as evidence and never
  shown. Review contexts are prepared one ahead, shortly before the review is
  due, in every Study status, and an agreeing Fluency context seeds one without
  a provider call. A word whose Corpus is exhausted is not scanned again until
  the Corpus changes or the word lapses and re-matures.
- **After the answer.** A Review context card shows that context's Gloss,
  translation and citation headword. Beside "Met N× in your reading · last
  <age>" it says "From *Title*", the source Book's title carrying its language.
  A card with the introducing sentence is unchanged, and nothing marks a form as
  new.
- Once the answer is shown, a graded or Fluency word card also says "Met N× in
  your reading · last <age>": how often the learner met the word's effective
  vocabulary identity across all Books, and when they last did. It is absent
  before the answer, on an Idiom's card, and for a word the learner never met.
  It is display only and changes nothing in scheduling, ordering or grading; the
  counting rules are the [Encounters](devices.md#encounters) rules.
- There are two grades: **Again** and **Got it**. A word marked Again comes
  back later the same day. When Study introduces a word, a third answer,
  **Already known**, sits beside them (see the cutover below); it is not a
  grade.
- Intervals come from FSRS, aiming at 90% recall, slightly randomised so that
  words introduced together do not stay bunched. Again maps to FSRS Again and
  Got it to Good. There is no Hard or Easy grade.
- After missed days, every overdue review is due, scheduled by how likely the
  learner is to remember it rather than by a penalty.
- Every graded review is stored with its time, grade, Study day and the
  scheduling state before and after, so the history can be replayed under
  other parameters later.

### The finish line

Today shows how many due reviews remain. It is finished once every review due
at the start of the Study day is answered, including the same-day repeats those
reviews cause. It stays finished until the next Study day, even if more
material becomes ready. New-word introductions and their repeats come after the
finish line and are never part of it.

### New-word batches

- After the reviews, Today offers optional batches of 10 new words, up to 3
  (30 words) a day. Declining a batch is a single tap, so the learner is never
  forced to learn new words to move on.
- **Backlog brake.** Mouseion forecasts the reviews due on the next Study day.
  At 100 or more, at most one batch is offered; at 150 or more, none. These
  thresholds are starting values for the pilot to tune.
- **Study status.** Only an Acquiring language is offered batches. Under
  Maintaining or Paused no batch is offered, whatever the cap or brake: Today
  serves the due reviews, then a line naming the status with a link to the
  overview to change it, then Fluency once the reviews are done. The finish
  line is unchanged. Taking a batch is refused with a message, from Today and
  from inside Fluency. A batch already taken that day still introduces its
  words; words carried over from earlier days wait at the front of the stream,
  as under the brake; and switching back to Acquiring the same day leaves the
  day's earlier batches counting against the cap.
- A new word's first appearance is graded: Got it makes it due on the next
  Study day, and Again repeats it the same day.
- Words from a taken batch that are not yet introduced return to the front of
  the stream on the next Study day.
- A batch contains only words whose Study material is ready. When words are
  still being prepared, Today says so, which is why fewer words may be offered.

### Where new words come from

- Candidates are vocabulary identities in the study language, evidenced by the
  Corpus (the analysed Books in Reading), that are not yet in study. Confirmed
  Lemma corrections and Occurrence exclusions apply, and nothing that is not
  vocabulary is included. Held words and Discarded items stay excluded.
- Words of any active Boost come first (ADR 0141); they lead the stream until
  Spec B retires Boosts (ADR 0156). After them the stream has five tiers, and a
  word takes the first tier it qualifies for (ADR 0156):
  1. **Upcoming and looked up:** coming up in the Current reading and looked up
     at least once.
  2. **Upcoming in the Current reading:** coming up there at least
     `UpcomingMinCount` (2) times.
  3. **Upcoming in another Started Book:** coming up in one other Started Book
     at least `UpcomingMinCount` times.
  4. **Looked up repeatedly:** looked up at least `LookupMinCount` (2) times in
     any Book of the language.
  5. **Everything else:** ordered by Personal analyzed-Book occurrences summed
     over the Books in Reading, most frequent first, with a deterministic
     tie-break.
- Within tiers 1 and 2 a word ranks by its upcoming count in the Current
  reading; within tier 3 by the largest upcoming count in any one other Started
  Book, whose Book is its **tier Book** and, on a tie, the one read most
  recently; within tier 4 by its Lookup count. Remaining ties use tier 5's
  order.
- **Upcoming text** is the part of a Started Book's current analysis after its
  Reading position, up to the next 15,000 word tokens in reading order. It
  counts the occurrences that count towards Personal analyzed-Book occurrences,
  so confirmed Lemma corrections and Occurrence exclusions apply; punctuation,
  words that are not vocabulary and text the analysis leaves out are not
  counted. A sentence-precision anchor starts it at that sentence and a
  unit-precision anchor at the start of that unit; a Started Book with no anchor
  in its current analysis starts at its beginning, and a Reading fraction or
  page never starts it. On hold, Read and To Read Books have none, and neither
  has a Started Book without a current completed analysis or one in another
  language. The horizon and both thresholds are named constants, not settings.
- A Lookup counts once it resolves to an occurrence of the word. Unresolved
  Lookups count nothing, and every Lookup counts whatever its date.
- The Current reading orders only in its own study language. While it is in
  another language, tiers 1 and 2 are empty there and that language's Started
  Books fall in tier 3.
- Idioms take no part in tiers 1 to 4: they stay in tier 5 with the Corpus
  frequency order, because Idiom counts are per Book, not per position.
- The introduction card says why a reading-driven word was offered, before the
  answer and in the card's header area: "Coming up N× in *Title*", "You looked
  this up M×", or both. Boost items and frequency-ordered words show no reason,
  and a review never shows one; the reason is worked out from current evidence
  when the card is shown.
- The order is computed from current evidence, not a frozen snapshot. With no
  Started Book, tiers 1 to 3 are empty; with no Device data the order is tier 5.
  Frequency comes only from the learner's own Books (ADR 0018).
- Nothing else excludes a word: there is no Known or Reserved vocabulary. A
  word the learner already knows is answered **Already known** when it is
  introduced (see below), and one not worth learning is **Discarded** (see
  [Discarding](#discarding)).
- A word with no usable sentence, or for which no meaning can be defended, is
  skipped and the next word is offered.

### Boosts

A **Boost** is how the learner asks for a Book's most frequent words to come
first (ADR 0141). It is offered on a Book's detail page for any Book in Reading
that has a Book language and a current completed analysis, whether it is To
Read, the Current reading or Read.

- **Boosts wait in a language that is not Acquiring.** Boosting stays allowed
  in any Study status. Under Maintaining or Paused the Boost's words are not
  prepared and no New-word batch is offered, so the Boost waits: Today marks it
  "Waiting: German is Maintaining" beside its progress and Remove, and the
  Boost's confirmation message says it is waiting. Switching the language to
  Acquiring prepares its words and offers them in Boost order.
- **Taking a Boost.** Boosting takes no confirmation. It records a fixed list of
  up to 50 of the Book's most frequent words and Idioms that are not yet in
  study, ranked by occurrences in that Book with the usual deterministic
  tie-break, and returns with a message saying how many words were boosted.
  The list is fixed at that moment: it does not change when the Book is
  re-analysed, so its progress ("14 of 50") stays meaningful.
- **What it lists.** The candidates are the Book's effective items, with
  confirmed Lemma corrections and Occurrence exclusions applied. Held words,
  Discarded items, words already in study and words already on one of this Book's other active
  Boosts are skipped; a word on another Book's Boost may be listed again. It
  lists fewer than 50 when fewer remain. Idioms are included only while the
  language's idiom switch is on and the Book's Idiom counts are ready; otherwise
  the Boost lists words only.
- **Boosting again.** Boosting the same Book again takes its next words. There is
  no limit on active Boosts.
- **Refusals.** A Book that is not in Reading, has no Book language, or has no
  current completed analysis is refused with that reason, and so is a Book with
  nothing left ("Every word of this Book is already in study"). A refusal records
  nothing.
- **Completion.** A Boost is complete when none of its items remains. An item
  is done when it is in study (by any route, Already known included), when a
  confirmed correction or exclusion left it no eligible occurrence in the Book,
  when its Study material is unpreparable (omitted), or when the stream can no
  longer offer it (an Idiom whose language's switch is off, or a Discarded
  item; turning the switch on again, or restoring the item, makes it
  remaining). An item held by an open Wrong-word report waits
  and is not done. Completion is derived, never stored: a reopened omission is
  remaining again. A complete Boost leaves Today and Book detail. Progress reads
  "14 of 50": how many items are done of how many it lists.
- **Today** lists the language's active Boosts, each with its Book's title as a
  link, its progress and a Remove control.
- **Book detail** lists the Book's active Boosts with their progress.

## Study material

Each word has one **Study material** record: one complete study context, its
Representative sentence, with that sentence's Gloss, translation and any
English target alignment. That context introduces the word and carries its
learning and relearning reviews; a Mature review uses a Review context instead
when one is ready.

### Preparation

- Mouseion prepares the material automatically, one word at a time, shortly
  before Today needs it. The learner never downloads or imports a deck. No page
  request calls a provider; durable background jobs do.
- The sentence is chosen among those that pass the existing sentence-quality
  rules, in this order (ADR 0156): a sentence the learner has already met, one
  holding an Encounter of the word, the most recent Encounter first; then, for
  an item on an active Boost, the boosted Book, unchanged from ADR 0141 until
  Spec B, and otherwise the Book that earned the word its tier (the Current
  reading for tiers 1 and 2, the tier Book for tier 3, and none for tiers 4 and
  5); then the best in the Corpus.
- **No spoiler.** A sentence from the unread part of a Started Book is never
  chosen, for words or Idioms, at any step. The Book preference above therefore
  draws only on the already-read part. A word whose only passing sentences lie
  ahead is not marked unpreparable for that reason: it waits and is tried again
  when the position moves or other evidence changes. A word not yet introduced
  whose ready material now lies in the unread part is prepared again before it
  is offered, and meanwhile the batch uses other ready words. Material for a
  word already in study is never replaced by this rule, and a Study material
  refresh keeps the same occurrence.
- Preparation is demand-led and stays about one Study day's maximum offer (30
  words) ahead of the learner, so providers are not paid for words the learner
  may never reach. It is triggered when Today is opened, when a batch is taken,
  at the Study day rollover, when a Book's analysis is published with its
  Browse counts, and when a Device report moves a Started Book's Reading
  position or records Lookups for a Book in a study language, in every language
  Study serves, whether or not the learner has opened Study for it yet. Device
  triggers are coalesced like the others. The first open is then usually
  instant. The window is the same, so a trigger costs at most about one day's
  maximum offer of provider calls, and nothing is sent without configuration
  and consent.
- Preparation follows the language's Study status. Under Maintaining or Paused
  no new-word material is prepared, Boosted words included; re-introduction and
  Fluency material still are. Every trigger still queues planning, and planning
  decides. Choosing Acquiring queues planning at once, as opening Today does.
- A word whose sentences all fail the sentence-quality gate, or whose meaning
  is omitted by the provider on its merits, is marked unpreparable with its
  reason and skipped. Any other provider omission is retried later.
- When an Analysis update changes the sentence holding a word's token, material
  prepared for a word not yet introduced is prepared again from current
  evidence, so the word is never introduced from a sentence the update fixed.
  Material whose sentence is unchanged is kept, its source naming the new
  analysis.
- A word already in study is **refreshed** instead: the replacement is prepared
  from the same occurrence in its new sentence, with a new Gloss and
  translation, while the earlier card stays in use. Its Study progress, FSRS
  state, due time and correction time are kept. A refresh never shows the
  Corrected mark; it is not a correction. When the new Gloss differs from the
  earlier Learned meaning, the next card notes that the sentence and the
  meaning changed, until the learner answers. A sentence the learner retired
  with an Unsuitable-context report starts no refresh, and a refresh whose
  preparation fails leaves the earlier card in place and is not tried again
  until its evidence or dictionary changes.
- An Idiom follows the same rule while its language's idiom switch is on: it is
  refreshed from the same matched words of its new sentence, and its new Gloss
  and cited senses become its Learned meaning. With the switch off it keeps its
  material as it is, and an Idiom not yet introduced is prepared again like a
  new word only while the switch is on.

### Idiom detection

Idiom candidates are matched deterministically in a sentence, by the matcher of
[ADR 0114](../adr/0114-idiom-cards-from-dictionary-evidence.md) as carried into
Study by [ADR 0137](../adr/0137-idioms-are-study-items.md):

- An **idiom** is a multi-word lexeme with its own entry in the dictionary
  index or in Mouseion's reviewed idiom list for the language. Figurative
  idioms and fixed compounds (*macchina da scrivere*, "typewriter") both
  count, and transparent compounds such as *sistema solare* stay idioms.
- A candidate entry has two to four words. Entries whose senses are all
  inflected-form or alternative-form references, Wiktionary proper-name
  entries, and entries whose only sense is Wiktionary's literal-use marker are
  excluded; beside a real sense, the marker stays as evidence of literal use.
- The **reviewed idiom list** is Mouseion-owned data per language, kept like
  the reviewed separable-verb pairs. Each row gives a headword and its words.
  It supplements Wiktionary, mainly for Modern Greek, and starts empty for
  Italian and German.
- A candidate is a match of an entry in one sentence: every word of the
  headword matches a sentence token, by case-folded surface form or by
  analyzer lemma after the language's canonicalization profile, in headword
  order, with at most a bounded number of other tokens between consecutive
  words. The bound is a named, versioned matching parameter, initially 2.
- When candidates overlap, the longest headword wins and ties go to the
  earlier position.
- The provider confirms each candidate in its own request. It sees only what
  the matcher found and never adds an Idiom.

### Learned meaning

The Gloss the learner sees when a word is introduced becomes its **Learned
meaning**. Later study keeps to that meaning. When an Analysis update refreshes
the word or Idiom, the new Gloss becomes the Learned meaning, with its cited
senses, entries and dictionary pin; only a correction marks the card as
corrected. If that Gloss differs from the earlier Learned meaning, the word's
next card says "Updated: this word's sentence changed, and so did its meaning."
until the learner answers; a refresh that keeps the meaning shows no note.

### After a correction

Study material reflects the learner's current Lemma corrections, Occurrence
exclusions and published Analysis updates. When a word is next due, Study
checks that its introducing occurrence still resolves to the word's identity.

- **If it does not,** the review becomes a **re-introduction**: new Study
  material is prepared, the card is marked as corrected, the Learned meaning is
  re-anchored to the new sentence, and the learner's Study progress is kept.
- **If the identity has no valid occurrence left in the library,** the word is
  **withdrawn by a correction**. It stops coming up for review and is shown as
  such, its progress is kept, and it returns if evidence reappears.
- The identity a correction points to is never put into study automatically.
  Corrections never create reviews.

### Study reports

Decided in [ADR 0135](../adr/0135-study-reports.md). When Study material is
wrong, the learner reports it from Today. **Report** appears after **Show
answer**, beside the grades. The reported review is not graded. The learner
picks one of two kinds and may add a note.

- **Wrong word.** The occurrence belongs to another vocabulary identity, for
  example `kam … umhin` studied as `kommen` rather than `umhinkommen`.
  - The word is **held**. It gets no reviews or Fluency, is not part of Today's
    finish line, and does not fall overdue. Its Study progress is kept. A new word that
    is held is not offered in New-word batches, and the batch takes the next
    candidate.
  - The repair happens on the report's **remediation screen**, which previews
    and confirms a Lemma correction or Occurrence exclusion on the reported
    occurrence and offers the matching occurrences in the Corpus to correct too.
    Each open report in the Reported words list links to its screen.
  - The report ends when a Lemma correction or Occurrence exclusion is
    confirmed on the occurrence. It also ends when an Analysis update gives the
    occurrence a different effective vocabulary identity, or when the
    occurrence no longer exists. The word is then re-introduced on the next
    Study day, as after a correction.
  - **Dismiss** ends the report without a repair. The word's due date moves
    later by the time it was held.
- **Unsuitable context.** The identity is right, but the context does not teach
  the word's own meaning, for example `immer` inside the Idiom *immer wieder*,
  or a wrong Gloss or translation.
  - The word is not held. The sentence is never used again as the word's Study
    material, Fluency context or Review context. On the introducing material the
    word is re-introduced from another context on the next Study day; on a
    Review context the word's Study material is unaffected, nothing is
    re-introduced, and the next Mature review uses the next Review context.
  - The learner can undo the report while the card is still shown.
  - The rejected context's Gloss and translation are kept as evidence.
- **Nothing left.** If no valid context remains for the word's introducing
  material, the word is withdrawn as after a correction, with its own reason
  when every context was reported as unsuitable. It keeps its progress. A word
  whose Review contexts are all unsuitable keeps its Study material and
  continues to rotate from the next one.
- **Reported words.** Study lists open Wrong-word reports, each with a link to
  its occurrence and **Dismiss**.
- Reports are made in Today only, not in Fluency.

### Discarding

Decided in [ADR 0146](../adr/0146-learners-can-discard-study-items.md). Some
words are real but not worth learning, such as German *31er* ("the number 31
bus"). The learner can **Discard** a word or Idiom when Study introduces it or
on one of its reviews in Today.

- **The action names what it discards**, for example "Discard *31er* (noun)
  everywhere", and sits beside **Report**, not in its place: a wrong identity
  is a Wrong-word report, not a discard. It takes effect at once, with an undo
  on the next card.
- **It applies to the item everywhere** in the study language's Corpus,
  including Books added later. A word is keyed by its vocabulary identity, so
  another part of speech of the same lemma stays separate. An occurrence
  corrected to a Discarded identity is Discarded.
- **It claims no knowledge.** A Discarded item is never Mature by being
  discarded, and it is never a candidate for New-word batches, Boosts or Study
  material preparation.
- **In a taken batch**, a discarded new word shrinks the batch: nothing
  replaces it, and it does not count against the day's cap.
- **An item in study is held.** It keeps its Study progress and Learned
  meaning, gets no reviews or Fluency, is not part of Today's finish line and
  does not fall overdue. Restoring it resumes where it was, its due date moved
  later by the time it was Discarded.
- **Coverage.** Discarded words leave a Book's analyzable-token total, so they
  count neither for nor against its coverage. Occurrence exclusions still stay
  in the total.
- **Restoring.** The Corpus page lists the language's Discarded items, each
  with **Restore**. A Book's detail page shows Discarded beside Mature, in
  study and not yet introduced, with **Restore**.
- Discarding is in Today only, not in Fluency.

## Fluency (milestone 2)

Fluency gives further practice once a word is familiar, without grading it. It
is unchanged until D2, which retires it once the Review-context gate is met
([ADR 0157](../adr/0157-mature-reviews-rotate-contexts.md)).

- **When it opens.** Once Today's reviews are done and every offered batch has
  been taken or declined. A remaining batch can still be taken from inside
  Fluency. A learner with no mature words yet sees a note at the end of Today
  that nothing is mature yet.
- **Which words.** A word is **Mature** when its review interval is at least 21
  days. A word that lapses below 21 days leaves Fluency until it is mature
  again.
- **Fluency contexts.** For each mature word, Fluency shows other sentences
  from the analysed library that pass the
  sentence-quality gate. It prefers sentences where the word appears in a
  different form: another tense, person, case or number, or a separable verb
  split from its prefix. Different sentences of the same form come after. Up
  to 5 contexts per word are prepared when the word becomes mature, so
  preparation is limited to words the learner is keeping. When a scan finds
  no unassessed sentence left for a word, the word is not scanned again until
  the language's library changes (a Book added to or removed from Reading, a
  new completed analysis, a confirmed Lemma correction or exclusion, or the undoing of one) or the
  word lapses; a scan that stops with sentences
  still unasked leaves the word to be scanned again.
- **After an Analysis update.** A context whose stored sentence is no longer
  the sentence holding its token in the library's current analysis is no longer
  shown. Its slot is freed, so preparation fills it with a new context, and its
  earlier responses stay with the dropped context. A context whose sentence is
  unchanged is kept, naming the new analysis without a provider call. A
  sentence the learner retired stays retired.
- **Only the Learned meaning.** A Fluency context is kept only if the word
  carries its Learned meaning there. Each context has its own Gloss check and
  translation, and contexts that do not agree are never shown. A disagreeing
  context keeps its reason (a different meaning, an idiomatic use, not this
  lemma, or no defensible answer), its Gloss and its translation as evidence
  of the word's other meanings.
- **Responses.** Each card has **Show answer**, then **Recognised** or **Didn't
  recognise it**. A context marked Didn't recognise it returns later in the
  same sitting and more often afterwards; Recognised lowers its weight again
  over time.
- **Rotation, not a schedule.** The weighted rotation prefers forms not seen
  recently and words the learner finds hard in Today. Fluency continues for as
  long as the learner likes.
- **Never changes progress.** Nothing in Fluency changes Study progress or the
  schedule, so a bad Fluency day cannot push a mature word back. Responses are
  kept as evidence; the decision to rotate Today's Mature reviews is made in
  ADR 0157, and D2 retires Fluency once the Review-context gate is met.

### Reading is the fluency practice

Study has two aims in Today: acquiring new words (New-word batches) and
retaining them (reviews). Recognising a retained word in an unfamiliar context
is the learner's reading practice, and Today now checks it: a Mature review
shows the word in a **Review context**, and its grade says whether the transfer
happened. Fluency is the pilot's older, ungraded version of that practice and
stays unchanged until D2. What it records is read on the [Study
evidence](#study-evidence) page beside Today's grades, not on its own.

- **Retention or transfer.** A Didn't recognise it is read against the word's
  next Today review, the graded test in its familiar sentence. Got it there
  means a transfer problem: the word is retained but not recognised elsewhere.
  Again there means a retention problem, which FSRS already handles. Fluency has
  no follow-up card in the familiar sentence: it would come straight after the
  Gloss was revealed, and so would measure nothing.
- **Form or sentence.** Fluency shows different-form contexts first and
  same-form contexts after, so both kinds are answered. A transfer gap on
  same-form contexts means the sentence has been memorised; a gap only on
  different-form contexts means the forms have not been learned. The same split
  explains a Mature review's Again rate on the evidence page: a Review context
  is a different form when the ranking reached step 1, 2 or 3, and the
  introducing form when it reached step 4.
- **Other meanings.** A Review context that disagrees with the Learned meaning
  is kept with its reason, Gloss and translation, and never shown. Those
  contexts, and Lookups of Mature words on the evidence page, are the evidence
  for open question 7. There is no "this word also means…" card.

## Study evidence

Each study language has a read-only page at `/{language}/study/evidence`,
linked from the language's row on the Study overview, Paused languages included
(ADR 0156). It shows whether Study is reducing the learner's dictionary use. It
is computed from current data every time it is read and stored nowhere, so it
always agrees with the learner's Devices and analyses. It is not a Study report:
that is a learner's Wrong-word or Unsuitable-context report (see
[Study reports](#study-reports)).

Its first table, **Lookups per 100 Encounters**, has one row per state of the
word at the moment the learner met it:

- not in study, where a Discarded word counts;
- in study, not Mature;
- Mature, in a form Study has shown;
- Mature, in a form Study has not shown.

The columns are Encounters, Lookups and Lookups per 100 Encounters. A rate with
no Encounters shows a dash, and the raw counts are always shown, so a rate that
rests on little evidence is visible as such.

Its second table shows the **Again rate on Mature reviews**, with one row for
reviews that used a Review context and one for reviews that used the
introducing sentence. Each row shows reviews, Again and Again rate. Readiness,
the share of those Mature reviews that used a Review context, is shown with the
count; it is the measure D2's retirement of Fluency waits on, but the page only
shows it. Only reviews since rotation began count: a review with no context
recorded, which is every review before D1, is left out. The Again rate is shown
but does not gate D2.

A word is in study from its first graded review or Already-known answer. It is
Mature while the scheduling state after its latest review before the moment has
an interval of at least 21 days, and an Already-known answer makes it Mature
from that moment. The forms Study has shown before the moment are the target
surfaces of every Study material a graded review or Already-known answer
displayed before then, superseded material included, of every Review context a
graded review displayed, and of every Fluency context the learner responded to
before then. An Encounter is classified at its Read span's time and a Lookup at
its own time. Only Encounters and resolved Lookups of words in the language's
analysed Books count; Idioms are not counted.

A language with no Device data yet says that the page fills from Device reading
and links to Devices.

## Study run

**Start all** on the Study overview walks the learner's languages in turn, each
language's Today in Study priority order, instead of the learner opening each one
by hand (spec #2966).

- **Which languages.** Each Acquiring or Maintaining language with work left
  takes a turn. Paused languages and languages Study does not serve never do.
  The order is the overview's, so a placed language comes before an unplaced
  one. Work left is the opposite of Fluency's unlock (see Fluency, When it
  opens): reviews are still due, or a New-word batch is on hand and has not
  been declined, or words taken earlier are not yet introduced (Today still shows
  them as cards). A Maintaining language offers no batch, so its turn ends after
  its reviews; an Acquiring language's turn ends when its batches are taken or
  declined.
- **Starting.** Start all opens the first language with work left, in run mode,
  and does not change what a language has left. The run keeps no state of its
  own: it lives in the address of each Today as `?run=1`, and every form on
  Today (grading, Already known, Show answer, a batch's Take and Not today,
  Report, Undo, Next, and removing a Boost) keeps it, so no action leaves the
  run. Starting again after a language was finished outside the run begins at
  the first language that still has work left. A status change takes effect at
  the next step. Any other `run` value is ignored, and the run ends on a
  language Study does not serve.
- **Run indicator.** In run mode Today says "Start all: German, then Italian",
  naming the language the run goes to next, or only the current language when
  none is left.
- **The handoff.** Where Fluency would open, a run shows instead "German done.
  Next: Italian, 3 due", with **Continue to Italian** (still in the run),
  **Stop** (to the overview) and a link **Stay for Fluency in German**
  to that language's ordinary Today, which leaves the run. The next language's
  due count is its reviews due; its new words are on offer there. The heading
  takes focus on arrival and is described by the next language, so a screen
  reader announces both. Continue does not trust the language the handoff
  named: it asks the run's entry point (`/study/run/continue`) which language
  has work left now, so a status or priority change since the handoff
  applies. When the due counts cannot be read the handoff says the next
  language cannot be chosen, and offers Reload and Stop.
- **Skipping.** **Skip** on the handoff passes over the next language for this
  run only: it reopens the current Today with that language added to the run's
  skips, and the handoff then offers the language after it. Skips are repeated
  `skip=` values in the address, next to `run=1`, so they build up across
  handoffs and are kept by every form on Today and by Continue. They are
  checked on every request: a value that is not a language the learner studies
  and Study serves, a repeat, or the language whose Today is shown or finished
  is dropped. They last for this run only, since Start all
  from the overview begins with none, and a skipped language keeps its work
  left for the next run.
- **All done for today.** With no language left in the run, the handoff says
  "All done for today" and that the run has no more turns (a skipped or Paused
  language may still have work), with a link back to the overview, and lists the languages the run
  skipped, each linking to its ordinary Today outside the run. Start all itself goes to the same
  message, at `/study/run/done`, when nothing was left by the time it was
  pressed.
- **Last study language.** The Today a run opens becomes the Last study
  language like any Today the learner opens, but pressing Start all does not.

## Scope

### Languages

Study is offered only for study languages whose card policy
([ADR 0133](../adr/0133-per-language-card-policy.md)) is the modern-language
provider route, because Study needs a Gloss and a sentence translation. The
pilot runs on German. For Latin and Ancient Greek, whose source-evidence cards
have no Gloss, the Study page says plainly that Study is not available for the
language yet.

[ADR 0138](../adr/0138-study-for-source-evidence-languages.md) decides how
Study will serve them, with parity to the modern languages:

- Their Study material comes from the Evidence-assisted provider pass, whose
  Gloss must cite at least one dictionary sense. It becomes the Learned meaning
  and records the senses it cites. There is no providerless fallback.
- A Gloss that cites nothing, or an abstention, makes the word unpreparable
  for its meaning. A word with no dictionary entry is unpreparable with its own
  reason.
- The card back has the usual Meaning, Translation and Word rows, then a
  collapsed dictionary outline with the cited senses marked and the collapsed
  passage context.
- Fluency uses the usual agreement check with the cited senses added. A
  context that cites only a different entry disagrees at once.
- Each language turns on after its assessments are recorded and an evidence
  run on about 50 Corpus words reaches at least 90% acceptable Glosses with no
  invented sense. Greek comes first, then Latin.

### Separation from the rest of Mouseion

- Study progress belongs to the word, per learner and study language. It never
  belongs to a Book, a deck or a sentence.
- There is no Known vocabulary: the one claim of knowledge is **Mature**.
- Starting, switching, ending or finishing a Book changes only which new words
  come first.
- Reading completion records history only, and there is no Anki export. Existing
  Anki history stays in Anki; Study neither imports nor exports it.

### What the pilot leaves out

- Offline use and a native app.
- Importing Anki history, and exporting or syncing Study progress to Anki.
- Study for Latin and Ancient Greek (added by ADR 0138 before the cutover).
- One shared Today across several languages.
- Browsing upcoming words and saving words for later.
- Progress per meaning, and "this word also means...".
- Production cards (English to German) and audio.
- External frequency lists.

### After the pilot: the cutover

[ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)
made Study the only vocabulary workflow, at one cutover. The
cutover waited until Study supported the source-evidence card policy (Ancient
Greek and Latin, [ADR 0138](../adr/0138-study-for-source-evidence-languages.md))
and introduced Idioms as items with their own Study progress
([ADR 0137](../adr/0137-idioms-are-study-items.md)). At the cutover:

- Known vocabulary and the Prepared deck retired, with no Anki export. Each
  Known word became **Already known** Study progress, with first reviews spread
  over several weeks; a word already in study kept its own progress.
- **Already known** is an answer the learner can give when Study introduces a
  word, on its own control beside the two grades. It makes the word Mature at
  once, is recorded as an event and never as a grade, completes the word's place
  in the taken New-word batch, and is offered only at introduction. After that
  the word is ordinary: a lapse ends its maturity.
- New words come from the **Corpus**, the analysed Books in Reading. Study
  draws Study material and Fluency contexts from all of it, Read Books included.
  The words of any active Boost come first; after them, the reading tiers and
  then frequency across the Books in Reading decide (ADR 0156), and a Book's
  bucket does not take it out of the frequency count. Removing a Book never
  costs Study progress.
- A Book's coverage counts Mature words, with in-study coverage shown as a
  second figure. The same Mature coverage drives the comprehension bar,
  Analysis Insights and Reading.
- A Wrong-word report opens a remediation screen
  (`/study/reports/{id}/remediation`, linked from the open reports list) instead
  of the Book's Lemma review, which retired. It previews and confirms a Lemma
  correction or Occurrence exclusion on the reported occurrence, and lists the
  other occurrences in the Corpus with the same surface and source lemma, none
  ticked, for the learner to correct too. Each ticked occurrence gets its own
  per-occurrence correction; no language-wide rule is ever created.
- Reading is the one page of a learner's Books, and finishing a Book records
  history only ([Reading workflow](reading-workflow.md)).

Still out of scope after the cutover:

- Cognates, etymology and recommendations.
- An FSRS parameter optimiser, Hard and Easy grades, and words leaving study.
- A fixed split of new words between the Book and the library, and fading words
  learned for one Book only.

## Open questions

These were open after the pilot.

1. ~~Should Study progress eventually feed or replace Known vocabulary?~~
   **Closed** by [ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md):
   Study replaces it.
2. Should batches use a fixed split between the Book and the library?
3. Should words learned only for one Book fade after the learner finishes it?
4. ~~Should repeated Didn't recognise it in Fluency pull a word back into
   Today?~~ **Closed: no** (2026-11-26). A retention failure already shows as
   Again at the word's next Today review. A transfer failure would not be
   helped by Today, whose familiar sentence the learner already recognises. The
   question returns only as part of rotating sentences in Today (question 5).
5. ~~Should Today's mature reviews rotate sentences?~~ **Closed: yes**
   (2026-12-04) by [ADR 0157](../adr/0157-mature-reviews-rotate-contexts.md),
   by choice rather than by the earlier evidence rule. Reading is the fluency
   practice, and Today checks it: a Mature review now shows a Review context
   when one is ready. The rule above was not used, because it waited on
   Fluency data most learners never produced. The [Study
   evidence](#study-evidence) page now carries the measure D2 waits on.
6. ~~How should Study work for Latin and Ancient Greek, perhaps with the
   Learned meaning anchored to a dictionary entry?~~ **Closed** (2026-11-26) by
   [ADR 0138](../adr/0138-study-for-source-evidence-languages.md): a
   contextual Gloss from the Evidence-assisted provider pass that cites the
   dictionary, not the entry alone.
7. Should progress be tracked per meaning? **Open, with new evidence
   (2026-12-04, [ADR 0157](../adr/0157-mature-reviews-rotate-contexts.md)).**
   The evidence now comes from Review contexts that disagree with a word's
   Learned meaning, kept with their reason, Gloss and translation, and from
   Lookups of Mature words on the [Study evidence](#study-evidence) page. There
   is no "this word also means…" card. Progress per meaning would first need an
   ADR for a stable meaning identity, because a Learned meaning is a Gloss, not
   an identity. Until then, Study progress belongs to the vocabulary identity
   alone.
8. What are the right backlog thresholds?
9. Should the Study day hour be a learner setting?

## What to observe in the pilot

Daily time spent; whether the third batch is taken; whether tomorrow ever feels
like a penalty; how much Fluency is used and how often Didn't recognise it is
marked.
