# Study

Status: **Accepted; implemented, and the only vocabulary workflow since the Study cutover (ADR 0136)** · Date: 2026-11-25 · Updated: 2026-12-07 · Decisions:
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
The terms **Study**, **Study day**, **Today**, **New words a day**, **In study**,
**Study progress**, **Mature**, **Study material**, **Learned meaning**,
**Review context** and **Study report** are defined in
[`CONTEXT.md`](../../CONTEXT.md), together with **Upcoming text**,
**New-word reason** and **Study evidence**. Reading-driven ordering and the
evidence page are decided by
[ADR 0156](../adr/0156-reading-driven-new-words.md); Mature reviews rotating
contexts and the retirement of Fluency are decided by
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
**End session** (back to the overview) and **Details** (the language's Study
details page), so one card is on screen at a time. It is used online only, over the tailnet like the rest of Mouseion. It is one
continuous stream of words from the learner's analysed library, on one card
surface, in two phases each Study day:

1. **Today's plan cards**: recognition reviews, planned new words and Production cards, graded.

Each study language has one **daily plan** per Study day holding that day's
cards: its recognition reviews in due order, its Production cards under
Acquiring or Maintaining, and, under Acquiring, its planned new words up to
**New words a day**, spread evenly among the reviews, with each entry completed
in the same transaction as its answer ([ADR 0193](../adr/0193-one-daily-session-works-from-a-daily-plan.md)).
Today finishes once the plan has held an entry and has no incomplete entries,
planned new words and Production entries included. A plan that has never held
an entry is not finished: it shows the ordinary empty state until it is filled. The Checklist is retired ([ADR
0197](../adr/0197-the-checklist-is-retired.md)): its landing address,
Most-common page, Confirm form and every earlier Priming, Screening and
Coming-up page and form address redirect to the language's Study page and
record nothing, while words answered Already known on it keep their Mature
progress, due dates and `screening` events. A word awaiting its first material
keeps its placeholder, which is still replaced by real Study material prepared
from Read text within the existing lead (ADR 0197 §3). **Already known** is
retired ([ADR 0202](../adr/0202-already-known-is-retired.md)): the introduction
card, for a word or an Idiom, offers only Again and Got it, and a word becomes
Mature only through graded reviews. `POST /study/already-known` joins the
retired Study form addresses, checks CSRF and the served language, redirects to
the language's Study page and records nothing, so a day-plan entry stays
incomplete and the word is introduced again. Words answered Already known
before then keep their Mature progress, due dates and events; the Study
evidence view keeps listing those events, and the `study_already_known_event`
table stays unchanged with no writer. Discard stays an answer on introduction
and review.

The work was built in two milestones. Milestone 1 is Today: reviews and planned
new words. Milestone 2, Fluency, followed during the pilot's first
month, because a word that never lapses first becomes mature about four weeks
after it is introduced; it has since been retired (ADR 0157). The pilot runs
for about eight weeks on German.

## The Study overview

`/study` lists every study language the learner has, in the overview's
automatic order (see Study order below), each a card with one **Continue** link
to that language's Today at `/{language}/study`. A served row shows the language, the incomplete entries
of today's daily plan in that language, counted by the rule Today and the
Study tab's due chip count by (the chip is the sum of these rows, leaving out
Paused languages), **Done** when the plan has held an entry and none are left,
**Nothing yet** when the plan has never held an entry, its **Study status** only when
not Acquiring, a **Marked known words** link with its count beside a
**Details** link to its [Study details page](#study-details-page). The new-word
figures leave the row, since today's cards left already count the daily plan's
incomplete entries; the Study status control, the Study evidence link, Reported
words and Discarded words are reached through Details. The retired batch figures and the "more new
words are ready" waiting line are gone, and the "being prepared" half of
Today's line stays on Today. A language Study does not serve yet comes last, after the
Paused group, with no count and no link to Today, marked "Study not available
yet", and keeps its Discarded words and Marked known words links to the Discarded and
Marked known page's lists, where Restore and Unmark live and a discard or mark
can outlive the language's Study availability.
Paused languages sit in a collapsed group after the others, each row still
showing its count and Study status label. The rows order themselves (see Study
order below). When the due counts or the held-entry state cannot be read, the
rows and links stay, each says its count is unavailable, and the order keeps
recent and name order.
The same languages as the language picker appear: those with
Books, and those with Study progress but no Books.

A finishing activity lands here with a short completion message instead of a
separate Done page: `/study?finished=<activity>&language=<code>`, where the
activity is `today` or `reports`. The overview renders one inline
status paragraph only when the query names an allowlisted activity and the
language matches one of its own served rows, using that row's English label:
`<Label>: today's study is complete.` or `<Label>: no reported words left.`.
The language never comes from raw query
text. Opening a language's Study page when its plan has held an entry and has
nothing left to serve redirects silently to `/study`; a plan that has never
held an entry stays on Today's ordinary empty state, and actionable offers (a
reported card, a discard, Mark as known for recognition or Production-choice
Undo) still render so the learner can act
before the overview redirect. End session is a plain link to `/study` and adds
no message.

### Study details page

Each language Study serves has one **Study details page** at
`/{language}/study/details`, reached as **Details** from its Study overview row
and beside **End session** in Today's session header, with a **Back to Study**
link. It holds the language's **Study status** control, its **New words a day**
setting, Reported words, links to the language's Discarded words and Marked
known words on the Discarded and Marked known page (each with the count), and
Study evidence.

It also shows what Study is preparing and what has left it: how many words are
**held** because the learner reported them, beside the **Reported words** link;
the preparation counts (New words, naming Idioms when any); how many reviews
are waiting for their sentences to be prepared; how many reviews are waiting
for a new sentence after a correction; how many new words are waiting for a
sentence the learner has read, in the Study evidence page's words; the words
**waiting for a usable sentence** after a correction; the words with **no
suitable context left**; the words **withdrawn by a correction**; and the
**Sources** notices. Each section is absent when it has nothing to show.
Today no longer carries these settings and sections: the idle Today page keeps
only the unavailable-language page, its header (reviews left today and
tomorrow's forecast), its notices for reviews waiting for sentences to be
prepared or for a new sentence after a correction and for words held, and its
offers and Undo receipts. The focused session drops the first-material,
reintroducing and held notices; it keeps its header and only its actionable
receipts.

The setting forms are plain forms that work without
JavaScript and return to the details page with a message naming the saved
status or setting. Opening the page prepares nothing and records nothing: it
makes no daily plan, reconciles no reports, queues no preparation and leaves
the Last study language unchanged. A language Study does not serve has no
Study details page (404).

The Study tab opens the overview from every page, including pages without a
study language, and is the current destination on the overview, on each Today and
on Study reports and remediation pages.

The overview is only a list. Opening it makes today's daily plan for every
served language, Paused ones included, when none exists; it prepares no Study
material, reconciles nothing, records no batch offer and does not change the
Last study language. It is not a shared Today: each language's cards stay on
its own page.

Below 48rem the overview opens with one focus card above the list: the first
served language with cards left in the overview's automatic order, including a
Paused language when no non-Paused language has cards left. It shows that
language's incomplete plan entries (labelled **Cards**), or **Cards done** when
none remain, and a **Continue** action that opens that language's ordinary
Today.

### Study status

Each study language Study serves has a **Study status**: Acquiring, Maintaining
or Paused ([ADR 0145](../adr/0145-each-study-language-has-a-study-status-and-priority.md)).
The learner chooses it on the language's Study details page, and a message
names the language and its new status; a move back towards Acquiring says that
new cards start with the next Study day. A language never chosen is Acquiring, so
nothing changes until the learner chooses. A status is the learner's own and
never adds a study language: the set stays derived from Books and Study progress,
and a chosen status is kept when the language's last Book is removed and is there
when a Book of that language returns. A language Study does not serve has no
control and refuses a status. Choosing a status changes no progress or material; the status decides what is prepared (see Preparation), and choosing Acquiring queues planning at once. Choosing a status saves it and, in one transaction, amends today's plan when the day's plan already holds an entry; a day with no plan, or a plan that has never held an entry, is not touched here and follows the ordinary plan-making and first-fill rules. Choosing the same status again changes nothing in the plan.

Changing status mid-day only lightens today: only entries not yet shown are
checked. Recognition reviews and shown or completed entries never move or
leave, and every removed entry is a tombstone with reason `status` that keeps
its position and history and writes no grade. Switching to Maintaining removes
unshown new words. Switching to Paused removes unshown new words and unshown
Production entries, while Production cards already shown remain answerable.
Moving back towards Acquiring (Paused to Maintaining or Acquiring, Maintaining
to Acquiring) changes no entry today: it adds no new word and no First
Production attempt, and nothing removed that day by a status change returns;
the next Study day's plan follows the new status. After a status change that
removes entries, the active unshown new-word and Production entries are
re-spread around reviews and shown entries using the shared spread rule. A move
back towards Acquiring returns to Study details with a message that new cards
start with the next Study day; other status choices keep the message naming the
language and its new status.

A **Paused** language sits in a group after the other served languages and
before those Study does not serve. The group is
collapsed and says how many languages it holds; each Paused row inside it still
shows its own due count and status label. A Paused language's reviews still
fall due, its Today still opens and serves them, its plan still exists, and the
Study tab's due chip leaves it out: the chip is the total incomplete entries of
today's plans over Acquiring and Maintaining languages, and is absent when none
are left. Its daily plan holds recognition reviews only while it stays Paused;
pausing tombstones today's unshown new words and Production entries with reason
`status`, while cards already shown remain answerable (returning to Maintaining
or Acquiring restores nothing that day; see above).

### Study order

Study priority is retired (ADR 0195 §4-§5): the overview orders itself from
what the learner is doing. One rule orders the rows: non-Paused languages Study
serves with cards left today first, then the rest of those languages without;
within each, the most recently studied first (the latest recognition or
Production review in the language), then by case-folded name; then the Paused
group, ordered the same way (cards left, then recent, then name); then languages
Study does not serve, by name. Ties break by language code. A language never
studied sorts after ones with a review. When the due counts cannot be read the
rows keep recent and name order; when the last-studied times cannot be read
they keep name order.

There are no Move up or Move down controls and no stored order. The old
`/study/priority` form checks CSRF, records nothing and redirects to `/study`.

## Today

### The Study day

The Study day begins at 05:00 in Europe/Berlin, so reviews after midnight count
towards the day the learner is finishing. The boundary stays correct across
daylight-saving changes: a changeover never makes reviews disappear or doubles
them. The hour is a pilot constant, not a learner setting.

### The daily plan

Each language Study serves has one **daily plan** per Study day, made by the
Study-day rollover job and, when it has not run, on opening any Study page for
the language, the overview included. The Study details page is the exception:
opening it makes no plan. The Study tab's due chip also makes a
missing plan for every served language, Paused ones included, when any page
renders it. Making it is idempotent: a language has at most one plan for a
Study day, and an existing plan that already holds an entry is returned
unchanged. A plan that has never held an entry (it has no `study_day_plan_item`
row, not even a removed one) is filled once when its ready usable new words
reach **New words a day** or no usable new-word material is being prepared
(ADR 0193 A4); material waiting for more reading does not count as being
prepared, and neither ready, held, discarded, withdrawn nor unpreparable
material does. It fills the plan with up to **New words a day** ready usable
candidates under Acquiring and spreads them as plan creation does; if nothing
can be planned the plan stays empty and is checked again on a later ensure. Opening a
page that makes the plan performs this check, while a setting or Study status
change itself does not fill it; a later ensure uses the current effective
setting and status. Once a plan holds any entry it never grows except for Undo, an
Again return and the stale new-word swap. Under Acquiring or Maintaining a plan
holds the day's recognition reviews, due Production reviews and first
Production attempts; under Acquiring it also holds planned new words up to
**New words a day**. Under Paused it holds recognition reviews only.

The plan holds the day's recognition reviews and, under Acquiring, up to **New
words a day** new-word entries. Reviews are every recognition review due at the
start of the Study day, in due order (most overdue first, ties broken by
introduction and then identity). A day-scale review due anywhere in the Study
day or earlier, and not answered that Study day, belongs to it, as does a
prior-day relearning repeat due by the day's start and a prior-day graded
learning card whose repeat the boundary caps (an Again just before 05:00).
Held, withdrawn, re-introducing, context-replaced, new words and learning cards
graded today are left out. A review that becomes due or is added later in the
day is not added to the plan. Reading during the day does not change a plan
that holds an entry; it can still fill a plan that has never held one.
Plans are kept as history.

New-word entries come from the language's **New words a day** setting
(`0`, `5`, `10`, `20` or `30`; default `10`). The setting is shown on the
language's Study details page as a
plain labelled `<select>` form (`POST /study/new-words-per-day`) in every Study
status and works without JavaScript. Changing it saves the setting, lowers
today's unshown new-word entries from the end with reason `setting` when the
new value is lower, and shapes future plans; raising it changes nothing in a
plan that has held an entry and restores nothing lowering removed that day.
Entries already shown or completed count towards the setting and are never
moved. Saving a value different from the effective previous one queues Study
preparation best-effort; saving the same value queues nothing. A raise returns
to Study details with *Language*: New words a day is now *N*. The extra words
start with your next Study day. A lower or unchanged value keeps the ordinary
setting message. Under Acquiring, the plan takes up to the setting's number of
new-word entries in reading-driven
stream order (ADR 0156) from candidates whose current ready Study material is
usable and fully in Read text. Held, discarded, withdrawn, re-introducing,
context-replaced and in-study words are left out; the Study frequency floor
applies to words before tiers (ADR 0160),
while Idioms join tier 3 one slot each only when the idiom switch is on and
current candidate evidence exists. A legacy taken-batch progress row with
`state=new, reps=0` is not reinterpreted as Study membership and stays eligible
for ordinary selection under the same checks. An untouched such row may be
rebound when its planned word is first presented. Maintaining and Paused plans
hold no new words; changing the setting under them saves it for later without
adding new words to today's plan. There is no preparation-window cutoff, no
lookup overriding the floor, and no backlog brake.

There is no topping up. Once a plan holds an entry it adds nothing before its
first card or after it; active and completed new-word entries count towards the
setting, an entry removed for a §7 reason keeps its slot and is never replaced,
and a `setting` or `status` tombstone keeps its slot and stays removed. A plan
that has never held an entry is filled once under the rule above (ADR 0193 A4)
and then followed like any other plan. Material that becomes ready after the
first card of the day has been shown adds nothing. Rollover makes a missing
plan; opening a page that makes the plan also checks whether a never-held plan
can be filled under the rule above (ADR 0193 A4).

A planned new word whose material stops being usable before it is shown (its
current material is gone, superseded or no longer ready, its sentence has left
Read text, its word has fallen out of the current eligible candidates, or a
correction or hold changed it) is swapped **at its turn**, not ahead of time,
for the next ready candidate in reading-driven order that is not already in the
plan. The replacement keeps the same entry row and position, adds no entry and
changes no count; a swap is allowed after the first card has been shown, and a
shown entry is never swapped. If no ready candidate exists at its turn the
stale entry is left unshown and active: serving moves to the next plan entry,
and the stale entry is retried at a later turn, so "N left" is never stranded
as finished. There is no stale removal reason.

Under Acquiring or Maintaining the plan also holds a `production-review` entry
for each Production review due at the start of the Study day for a word that
practises production and has at least one usable Production sentence in Read
text, in due order; a due Production review with no usable sentence is left out
and retried on a later day. It holds up to five `first-production` entries,
from words that practise production and have no Production progress and a
usable sentence: *include* choices first, then highest language frequency, then
the deterministic Study key; a language without frequency data admits only
include-choice words. A first attempt answered Again stays the same entry. A
setting or status change adds no first-production entry and restores nothing;
only a same-day Undo of a Don't practise producing choice restores an
`ineligible` Production row (see below).

Reviews and new words and Production entries are blended when the plan is made:
recognition reviews are anchors in due order; new-word, production-review and
first-production entries are combined round-robin across kinds in that fixed
tie order, each kind keeping its order, and placed by the shared spread rule so
that entry `j` of `K` follows `ceil((j+1)*R/(K+1))` reviews for `R` reviews. Each
entry stores its position sparsely as `int64(index) << 32`, leaving gaps for a
later re-spread without moving anchors.

When a setting or Study status change changes
the entries not yet shown, or a §7 removal or its same-day undo changes them,
the active unshown new-word and Production entries are spread evenly again over
the rest of the session using the same tie order and rule. Recognition
reviews and every shown, completed or removed entry keep their exact positions
and relative order; each movable kind keeps its order. An old dense or exhausted
gap overflows into the next feasible gap, and entries with no gap left are
appended after the last fixed entry; anchors are never renumbered. A `setting`
tombstone keeps its slot under the setting: saving the same or a lower setting,
raising the setting, and a status change leave it removed, and raising restores
nothing lowering removed that day. A `status` tombstone stays removed that day: a status change
never restores it, and a new word removed for another reason keeps occupying
its slot and is never replaced.

### Tomorrow's forecast

In the session header, the page shows **About N reviews tomorrow** (singular
and zero worded naturally), always as a forecast line. It counts recognition
reviews due on the next Study day or earlier, and, unless the language is
Paused, eligible Production reviews due on the next Study day or earlier: a
word currently practising production (ADR 0192 §3) with Production progress
whose review is due, overdue work included, under Acquiring or Maintaining.
Words with no Production progress (first attempts), excluded words and words
that are no longer Mature are not counted. The forecast reads progress,
Production progress, choices, status and corpus frequency only, with no
candidate or provider work.

Today serves the plan's next active incomplete entry: eligible Again returns
first, then the stored blend, then the earliest pending return. A word can have
both a recognition and a Production entry, keyed by kind and identity.
Presenting a card marks the plan started and the entry shown; Show answer and
grading do not move those marks. Presenting a planned new word for the first
time resolves its current ready material in Read text, introduces its progress
row or rebinds an untouched legacy row, and writes the marks in the same
transaction with the progress row locked before the plan. A repeat or reveal
serves the progress and material already bound; a stale unshown entry is
swapped at its turn as above, and one with no ready candidate fails closed for
that turn with no off-plan substitute and no false Done, while a removed entry
is not served. A new word's first answer
is graded as today: Got it completes its entry, and Again leaves the entry
incomplete with a return after five further answers. An entry is complete when
its card is answered Got it; a grade is recorded on the plan day's entry and
increments the plan's answer count in the same transaction. An answer
after 05:00 counts on the new day's plan only when a matching active same-kind
entry is still answerable; an old batch-introduction form carries no plan
identity and is refused without recording anything. A Discard after 05:00 is
saved even when the new day's plan has no entry for the word; every other
staleness check still applies. A Mark as known from a recognition card after
05:00 is saved even when the new day's plan has no entry for the word or its
entry was not shown; every other staleness check still applies. A recognition
report after 05:00 is saved the same way, still needing the exact sentence. A
Production report after 05:00 is saved even when the new day's plan has no
entry for the word, while on the same day it still needs an active Production
entry of the card's kind. Every other staleness check still applies. An
answer counts for the card shown when the word's material was refreshed to
another material of the same word, and the review log names that material. A
Mark as known from a recognition card and a Discard count in the same case, and
record nothing when the material they name is unknown, belongs to another word,
or the word's current material was replaced by a report or correction. A form
still records nothing and redirects when its entry was completed or removed
(except a Discard, a Mark as known, a recognition report or a Production report
after the Study day changes), its recorded-answer count
differs, its word is held or withdrawn, the word's current material was
superseded by a report or correction, the material it names is unknown or
belongs to another word, or its sentence context changed since it was shown.
Grading a new word below the Study frequency floor records nothing and returns
to Today; the word is not introduced ([ADR 0160](../adr/0160-study-frequency-floor.md) decision 2).

An entry leaves the plan with a reason when its word is Discarded
(`discarded`), held by a Wrong-word report (`held`), withdrawn by a correction
(`withdrawn`), or reported as an Unsuitable context (`reintroduced`: on the
introducing material the word is re-introduced, while on a Review context only
the reported day's card leaves and the material is untouched); a Production entry also leaves as
`ineligible` when it loses its last usable sentence, when its word is excluded
by Don't practise producing, or when a recognition review lapses it. An
exclude or a lapse that ends maturity tombstones every active incomplete
Production entry of the word, including one already shown or answered Again;
losing its last usable sentence before first shown removes an entry too, and a
shown entry whose last usable sentence disappears before its answer leaves
when Today cannot serve it again, while a grade posted from the displayed card
still binds to the sentence and material context it showed. The removal is
written in the same transaction as that action and keeps the entry's position,
shown mark and history without faking a grade; Production progress and the
Production log are untouched. A removed entry is not served, does not count in
Today's finish line or "N left", and nothing replaces it. Undoing a Discard the
same Study day clears the removal and the entry is served again in its place.
A Production entry also leaves as `ineligible` when it loses its last usable
sentence, when its word is excluded by Don't practise producing, or when a
recognition review lapses it. An exclude or a lapse that ends maturity
tombstones every active incomplete Production entry of the word, including one
already shown or answered Again; losing its last usable sentence before first
shown removes an entry too, and a shown entry whose last usable sentence
disappears before its answer leaves when Today cannot serve it again, while a
grade posted from the displayed card still binds to the sentence and material
context it showed. The removal is written in the same transaction as that
action and keeps the entry's position, shown mark and history without faking a
grade; Production progress and the Production log are untouched. Undoing a
Don't practise producing choice does the same in the same transaction as the
choice undo, but only for the word's `ineligible` Production tombstones: the
word must still practise production with a usable sentence when the undo clears
them, another removal reason is never cleared, and a fresh Practise producing
choice does not restore them. An Undo on a later Study day leaves the old plan
as it stands. Ending or undoing a report, or a withdrawn word returning when
evidence reappears, does not restore a removed entry. An active entry whose
word is unanswerable is skipped when serving, so no unservable card is shown.

An answer at 04:59 belongs to the Study day ending; a card rendered before
05:00 and answered after it counts towards the new Study day. After 05:00 the
next card comes from the new day's plan: the answer counts for the card shown on
that plan's matching entry when the word's material was refreshed to another
material of the same word, and otherwise still records nothing when the entry
was completed or removed, the recorded-answer count differs, the word is held or
withdrawn, its current material was superseded by a report or correction, the
material is unknown or belongs to another word, or the sentence context
changed; the learner returns to today's card without recording anything. A
Mark as known from a recognition card and a Discard accept the same refreshed
material where each otherwise still counts. Discard after 05:00 is saved even
when the new day's plan has no entry for the word; every other staleness check
still applies. A Mark as known from a recognition card after 05:00 is saved even
when the new day's plan has no entry for the word or its entry was not shown;
every other staleness check still applies. A recognition report after 05:00 is
saved the same way, still needing the exact sentence. A Production report after
05:00 is saved in the same case, finding its active entry in the new day's plan
by word and kind when there is one, while on the same day it still needs that
entry. Every other staleness check still applies. The old plan ends as it
stands, with unfinished entries kept as history.

### Reviews

- Each card shows the sentence with the target word marked. **Show answer**
  reveals the Gloss, the sentence translation and the word's citation
  headword in place, with no page load, when JavaScript runs. Without
  JavaScript it loads the answer page (`?answer=1`). With JavaScript,
  revealing adds no history entry: Back leaves the card as it does for any
  other page.
- **Mature reviews rotate contexts.** A review rotates when the word is Mature
  before it, with an interval of at least 21 days. It shows the word's ready,
  unused, still-valid **Review context** in rank order: the lowest step first,
  then a Distinct form, then a fixed occurrence order; a Review context is a
  study context other than its Study material, agreeing with its Learned
  meaning. Learning and relearning
  reviews, including a same-day repeat after Again, keep the introducing
  sentence, and a lapse needs no special rule: the next review after the word
  re-matures rotates again. Only words rotate; an Idiom keeps its one sentence.
  Rotation applies in every Study status and in the source-evidence languages,
  whose contexts carry their cited senses. When no Review context is ready the
  review uses the introducing sentence; a review never waits for preparation.
  A Mature review on its introducing sentence says under the kind heading, in
  the quiet card note style, that its next sentence is waiting until another
  suitable occurrence of the word appears in text the learner has read. It does
  not claim the word is exhausted or that preparation failed, and the card
  still uses the introducing sentence.
- **How a Review context is chosen.** Preparation prefers, in order: a form met
  in an Encounter that Study has not shown, the sentence of the latest such
  Encounter first; a form in Upcoming text that Study has not shown; any form
  other than the introducing form; then a different sentence in the introducing
  form. Candidate sentences pass the same quality gate as Study material, lie
  outside named entities, speaker labels and avoided Idioms, and are not the
  introducing sentence, a sentence already used or assessed for the word, or one
  retired by an Unsuitable-context report. **No sentence comes from outside the
  Book's Read text**, including a form drawn from Upcoming text. Each
  candidate gets its own Gloss and translation through the same agreement check
  that decides whether a form uses the Learned meaning; a disagreement is kept
  with its reason as evidence and never shown. Review contexts are prepared one
  ahead, shortly before the review is due, in every Study status. Within each
  step, a **Distinct form** ranks first: a form whose written stem differs
  from every form Study has shown for the word (*sah* after *sehen*), before a
  different feature set, a different surface and sentence quality
  ([ADR 0165](../adr/0165-distinct-forms.md) decision 3). A word's ready
  contexts are used in rank order: the lowest step first, then a Distinct
  form, then a fixed occurrence order. A word whose Corpus is exhausted is not
  scanned again until the Corpus changes or the word lapses and re-matures. A
  Corpus change stamped up to 35 minutes before a scan still releases the
  word, because a change is stamped before it commits and the scan may have
  missed it.
- **After the answer.** A Review context card shows the word's Learned meaning
  as its Gloss, the same Gloss as its introducing-sentence reviews, with that
  context's translation and citation headword. The context's stored Gloss is
  kept as agreement evidence and is not shown. Beside "Met N× in your reading
  · last <age>" it says "From *Title*", the source Book's title carrying its
  language, for the introducing sentence and a Review context alike. The
  answer side, both lines included, is rendered with the question and hidden
  until the answer is shown. A card whose sentence has no Book to name omits
  the line, and the answer side does not mark a form as new.
- Once the answer is shown, a graded word card also says "Met N× in
  your reading · last <age>": how often the learner met the word's effective
  vocabulary identity across all Books, and when they last did. It is hidden
  before the answer, and absent on an Idiom's card and for a word the learner
  never met.
  It is display only and changes nothing in scheduling, ordering or grading; the
  counting rules are the [Encounters](devices.md#encounters) rules.
- Once the answer is shown, a word card's part-of-speech line also gives the
  word's key forms after a middle dot, for example "Noun · der Krieg, die
  Kriege". They come from the dictionary index (Wiktionary, via Kaikki) only,
  looked up under the card's Study identity when the card loads; they are
  never taken from Corpus analysis and never guessed.
  - A noun in German, Italian or Modern Greek shows its article and headword,
    then its plural: German's plural article is always *die*, Modern Greek's
    is *οι* for a masculine or feminine noun and *τα* for a neuter one (none
    when the gender is unknown), and Italian shows the plural without an
    article ("il libro, libri").
  - A German Adjectival noun (*der Adlige*, *die Beamten*) shows the weak
    singular with its article, the strong masculine after *ein* and the weak
    plural, built from the card's weak headword and ignoring the dictionary's
    article and plural ("der/die Adlige, ein Adliger, die Adligen"; [ADR
    0172](../adr/0172-german-adjectival-nouns.md)). "der/die" appears when the
    dictionary records a female equivalent and "der" alone when it does not
    ("der Beamte, ein Beamter, die Beamten").
  - A French noun follows ADR 0102's article rule, from the dictionary
    entry's gender and aspirated-h evidence: *le*/*la* before a consonant or an
    aspirated h ("la guerre, les guerres"); *l'* plus a gender label before a
    vowel ("l'eau (f.), les eaux"); the bare headword plus a label for any
    other h or an uncertain initial such as *y* ("héros (m.), les héros"); and
    the bare headword when the gender is missing ("gens, les gens"). The plural
    always follows *les*, and "invariable" repeats the headword ("le prix, les
    prix").
  - An Ancient Greek noun shows its headword, full genitive and article
    ("λόγος, λόγου, ὁ"), from the head template of Kaikki's `grc-noun` entry
    ([ADR 0168](../adr/0168-ancient-greek-noun-forms-line.md)); LSJ stays the
    only Meaning evidence. Several genitives are joined by " / " in the
    template's order, a common-gender noun shows both articles ("παῖς, παιδός,
    ὁ, ἡ"), and a plural-only noun the plural article ("Ἀθῆναι, Ἀθηνῶν, αἱ").
    Vowel-length marks are stripped, a missing gender or genitive is left out,
    and entries that share a lemma but disagree give no line. Ancient Greek
    proper nouns show none.
  - An Ancient Greek verb shows its headword and five principal parts after it,
    joined by " · " ("λύω · λύσω · ἔλυσα · λέλυκα · λέλυμαι · ἐλύθην"): future,
    aorist, perfect active, perfect middle/passive and aorist passive, each the
    first first-person singular indicative of Kaikki's plain `future`, `aorist`
    or `perfect` conjugation table ([ADR 0170](../adr/0170-ancient-greek-verb-principal-parts.md)).
    Dialect, Koine and contracted tables are ignored, and only the first form of
    a slot shows. A future or aorist with no active form shows its middle form
    ("ἀκούω · ἀκούσομαι · …"); the perfect active never does. A missing part
    shows "—" in its slot, and a verb with none of the five shows no line.
    Vowel-length marks are stripped, and entries that share a lemma but disagree
    give no line.
  - An Ancient Greek adjective shows its full masculine, feminine and neuter,
    read from the head template of Kaikki's `grc-adj-1&2`, `grc-adj-1&3`,
    `grc-adj-2nd` and `grc-adj-3rd` entries ("Adjective · ἀγαθός, ἀγαθή,
    ἀγαθόν"; "ἄδικος, ἄδικον" for a two-ending adjective, with no article or
    gender note; [ADR 0171](../adr/0171-ancient-greek-adjective-forms-line.md)).
    Alternatives within one slot are joined by " / ", vowel-length marks are
    stripped, and templates that share a lemma but disagree, a generic `head`
    template, or no neuter give no line. LSJ stays the only Meaning evidence.
  - A German verb shows its principal parts in the dictionary's order
    ("geht, ging, gegangen"). An Italian verb shows its first three parts
    comma-separated and its auxiliary, when it has one, in parentheses
    ("vado, andai, andato (essere)"; "vado, andai, andato" without one). A
    Modern Greek verb shows its aorist, and its passive aorist when the
    dictionary records one, comma-separated ("έγραψα, γράφτηκα"); a deponent's
    single stored part is its own aorist ("ήρθα"), and a verb with no recorded
    aorist shows no line.
  - A missing article or plural is left out ("der Krieg"). With no index, no
    entry, or nothing left, there is no forms line (an index built before the
    Ancient Greek forms, which the operator rebuilds, shows none for it; an
    index built before the German Adjectival-noun table shows today's German
    line). Every other language (Latin included) and part of speech, French
    verbs and adjectives, Modern Greek adjectives, and an Idiom show none.
  - The forms are Wiktionary content, so a card showing them also shows the
    Wiktionary notice under Sources.
- **More menu.** Once the answer is shown, a word card's secondary actions
  gather in one **More** disclosure beneath the grades, in this order:
  **Practise producing** or **Don't practise producing** (word items only,
  when offered), **Discard** *word* (part of speech) everywhere, **Mark as
  known for recognition** *word* (part of speech) everywhere, then **Report**
  *word* (part of speech), whose nested disclosure offers **Wrong word** and
  **Unsuitable context**. Mark as known for recognition takes effect at once
  with no confirmation and no keyboard key, and applies to the word everywhere;
  the next card offers **Marked** *word* **known · Undo** while no later Study
  action followed the mark (see [Marked known](#marked-known)). Before the
  answer is shown the menu is not offered. The grade row holds only **Again**
  and **Got it**. An Idiom's menu offers Discard and Report only, and withholds
  Report while the language's idiom switch is off.
  The menu is a native disclosure that works without JavaScript, the shortcuts
  script opens and closes it with `m`, and every action's effect and Undo
  offer are unchanged.
- There are two grades: **Again** and **Got it**. A word marked Again comes
  back after five further answers in the session, before the next entry in plan
  order, or at once when no other card is left. When Study introduces a word,
  its card offers only Again and Got it; **Already known** is retired (ADR
  0202), so only graded reviews make a word Mature.
- Intervals come from FSRS, aiming at 90% recall, slightly randomised so that
  words introduced together do not stay bunched. Again maps to FSRS Again and
  Got it to Good. There is no Hard or Easy grade.
- After missed days, every overdue review is due, scheduled by how likely the
  learner is to remember it rather than by a penalty.
- Every graded review is stored with its time, grade, Study day and the
  scheduling state before and after, so the history can be replayed under
  other parameters later.

### The finish line

Today counts how many of the daily plan's entries are still incomplete, counting
an entry answered Again once; an entry that left the plan is not counted. It is
finished once the plan has held an entry and every entry still in the plan is
complete, Production entries included, including the same-day repeats the
plan's reviews cause: a card answered Again returns after five further answers,
before the next entry in plan order, or at once when none is left, so a session
ends only on a Got it. A plan with no entry rows has never held an entry and is
not finished; it shows Today's ordinary empty state instead of redirecting to
the overview. It stays finished for the rest of the Study day, even if more
material becomes ready or another review comes due. New-word entries are part
of the plan and its finish line: one answered Again stays incomplete until its
repeat is complete, and one answered Got it is complete.

Completing the last incomplete entry redirects the answer directly to the
Study overview with today's completion message (`/study?finished=today&language=<code>`).
There is no Done page: Today's finished state and its links are gone. A plan
with no entry rows has never held an entry and is not finished, so opening
Today shows its ordinary empty state instead of redirecting. Opening a
language's Study page when a plan that has held an entry has nothing left to
serve returns silently to `/study`; a valid reported card, discard Undo, Mark as
known for recognition Undo or Production-choice Undo still renders first so the
learner can act.
A finished receipt-only Today page offers a plain **Back to Study overview**
link to the overview's today completion message while keeping its Undo
reachable. A held word's notice is not an actionable offer: with the plan
finished, opening Study redirects to `/study` even while a word is held, and
its notice appears on the idle Today page while work remains, while the focused
Study session does not show it and its count sits on the Study details page.
When a report's last card leaves the plan, a wrong-word report lands on the
overview's completion message at once and an Unsuitable-context report shows
its card until Next lands there; a discard and a Production choice keep their
Undo offers. End session is a plain link to `/study` and says nothing about
completion.

### New words a day

- **Setting.** Each language has a **New words a day** setting: `0`, `5`, `10`,
  `20` or `30`, default `10`. It is stored per learner and language, shown on
  the language's Study details page in every Study status as a labelled native
  select form with **Save** (`POST /study/new-words-per-day`) that returns to
  the details page with a message, and changes the next daily plan as well as
  lowering today's unseen new words immediately (lowering removes unshown
  entries from the end with reason `setting`). Raising changes nothing in a
  plan that has held an entry and restores nothing lowering removed that day;
  its return message says the extra words start with the next Study day.
  Entries already shown count and stay. Saving the same, a lower or a raised
  setting leaves existing `setting` tombstones removed; they keep their slots
  and are never replaced. A changed value queues Study preparation
  best-effort; the same value queues nothing. Invalid or missing values are
  refused with 400, unsupported or foreign languages with 404, and the form is
  CSRF-checked.
- **Planning.** Under Acquiring, making the day's plan takes up to the setting's
  number of new-word entries from ready, usable Study material in the
  reading-driven stream order, after the rules in [The daily plan](#the-daily-plan).
  Under Maintaining and Paused a fresh plan holds no new words. The old fixed
  batches of 10, the 3-batch daily cap, the backlog brake, carry-over of taken
  words, and the batch summary are retired.
- **First plan and stale material.** A plan that has never held an entry is
  filled once when its ready usable new words reach the setting or no
  new-word material is being prepared; material waiting for more reading is
  not being prepared. Until then it is not finished and Today shows its
  ordinary empty state. Once a plan holds an entry it never grows. A planned
  new word whose material stops being usable before it is shown is swapped at
  its turn for the next ready candidate, in place; with no candidate it stays
  unshown and unfinished and is retried later. Nothing else adds entries.
- **Presentation and answers.** Today serves planned new words blended with the
  reviews. The first presentation binds the word's progress and material, and a
  repeat or Show answer reveal keeps that binding. A new word's first appearance
  is graded as any introduction: Got it makes it due the next Study day and
  Again repeats it later in the same session. Already known is retired (ADR
  0202), so the card offers only Again and Got it.
- **Discard.** Discarding a planned new word removes its entry (`discarded`) and
  the word is never offered again until restored; same-day undo restores the
  entry in its place. A report on the new word holds or re-introduces it by the
  ordinary report rules.
- **Old batch addresses.** `/study/batches/take` and `/study/batches/decline`
  redirect to the language's Today, recording nothing; forged posts stay 403.
  A page left open from before the cutover cannot take or decline a batch, and
  an old batch-introduction form is refused on the shared answer routes.
### Where new words come from

- Candidates are vocabulary identities in the study language, evidenced by the
  Corpus (the analysed Books in Reading), that are not yet in study. Confirmed
  Lemma corrections and Occurrence exclusions apply, and nothing that is not
  vocabulary is included. Held words and Discarded items stay excluded.
- Before any tier applies, a word must pass the **Study frequency floor**
  (ADR 0160): its language frequency, wordfreq's Zipf score for its canonical
  lemma plus every distinct surface form in the Corpus summed, is at least 3.0
  (about once per million words). Upcoming counts and library frequency only
  order the words that pass; none admits a word below the floor.
  Idioms and languages without frequency data (Latin and Ancient Greek) have no
  floor. A word below the floor is never prepared or offered, its prepared
  material is left unused, and a word already in study keeps its progress and
  reviews. The tables are generated from wordfreq 3.1.1 for German, Italian,
  French and Modern Greek, embedded in the server, and read from current
  evidence, so they follow the Corpus and Lemma corrections.
- The stream has three tiers, and a word takes the first tier it qualifies for
  (ADR 0194 §2):
  1. **Upcoming in the Current reading:** coming up there at least
     `UpcomingMinCount` (2) times.
  2. **Upcoming in another Started Book:** coming up in one other Started Book
     at least `UpcomingMinCount` times.
  3. **Frequency:** ordered by Personal analyzed-Book occurrences summed over
     the Books in Reading, most frequent first, with a deterministic tie-break.
     Words and Idioms share this tier.
- Within tier 1 a word ranks by its upcoming count in the Current reading;
  within tier 2 by the largest upcoming count in any one other Started Book,
  whose Book is its **tier Book** and, on a tie, the one read most recently.
  Remaining ties use tier 3's order.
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
  language. The horizon and threshold are named constants, not settings.
- The Current reading orders only in its own study language. While it is in
  another language, tier 1 is empty there and that language's Started Books
  fall in tier 2.
- Idioms take no part in tiers 1 and 2: they stay in tier 3 with the Corpus
  frequency order, because Idiom counts are per Book, not per position.
- The introduction card says why a reading-driven word was offered, before the
  answer and in the card's header area: "Coming up N× in *Title*". Frequency-
  ordered words show no reason, and a review never shows one; the reason is
  worked out from current evidence when the card is shown.
- The order is computed from current evidence, not a frozen snapshot. With no
  Started Book, tiers 1 and 2 are empty; with no Device data the order is tier 3.
  Ordering frequency comes only from the learner's own Books (ADR 0018); the
  floor's language frequency is the external wordfreq evidence above.
- Apart from the floor, nothing else excludes a word: there is no Known or
  Reserved vocabulary. A word the learner already knows is answered **Already
  known** when it is introduced (see below), and one not worth learning is
  **Discarded** (see [Discarding](#discarding)).
- A word with no usable sentence, or for which no meaning can be defended, is
  skipped and the next word is offered.

### Boosts

Boosts are retired: new words are ordered only by the reading-driven tiers
(ADR 0156), and no surface offers or lists them. A word that was on a
Boost keeps its Study progress and is ordered like any other.

### Production cards

Decided in [ADR 0166](../adr/0166-production-cards-in-keep-going.md) and
[ADR 0192](../adr/0192-production-cards-activate-intermediate-vocabulary.md).

- **What they are.** Today serves the day's planned **Production cards** for
  a word that practises production: a sentence Study has shown for it (its
  Study material or a used Review context) with the word blanked, every part of
  a separable verb or
  multiword token included. The sentence's translation follows as the cue, with
  its English target alignment emphasised, and the word's part of speech below
  it. The learner recalls the word, shows the answer and grades **Again** or
  **Got it**; Got it means they recalled the word, in any form. Nothing is
  typed. Show answer fills each blank in place with the word, so the sentence
  is not repeated; the part-of-speech hint becomes the citation headword row
  with its part of speech and forms, and the Meaning follows in the same face,
  with no back panel. Today's card sits in the focus layout and header, counts
  in "N left" and finishing, and an Again returns after five further answers
  or at once when no other card is left; without JavaScript, Show answer
  reaches the same still-valid sentence. The card's grade row holds only Again
  and Got it (Already known is retired, ADR 0202); once its answer is shown its More menu offers Don't practise
  producing, then Discard, then Report (see below).
- **Which sentence.** The one used least recently for production, a never-used
  sentence first of all; among equally recent sentences it avoids the sentence
  shown in the word's latest recognition review when another is equally recent.
  A sentence without a translation is never used.
- **Which words.** A word practises production when it is Mature, is a word
  not an Idiom, is not held by a Discard or an open Wrong-word report (an
  uncomplicated Marked known hold keeps Production open, ADR 0207), is not
  withdrawn, re-introducing or Discarded, and
  either its latest **Production choice** is *include* or it has no choice and
  is in the **Production band** (ADR 0192 §2, §3): its language frequency —
  wordfreq's Zipf evidence for its canonical lemma and its distinct Corpus
  forms summed, worked out from current evidence as the Study frequency floor
  is (ADR 0160) — is at least `ProductionBandLow` (Zipf 3.5) and below
  `ProductionBandHigh` (Zipf 5.0). Languages without frequency data (Latin and
  Ancient Greek) have no band, so their words practise production only when
  included. A word outside the band keeps its Production progress but gets no
  Production cards, first attempts or reviews unless included. An *exclude*
  choice never practises production, even in the band or after an earlier
  include. The latest choice wins; a choice belongs to the word's vocabulary
  identity in one study language, so another part of speech of the same lemma
  stays separate.
- **Practise producing.** A word item's recognition card — an introduction or
  a review — offers **Practise producing** *word* (part of speech) in its
  secondary actions whenever the word does not practise production. It is
  never offered for an Idiom. Choosing it records *include* and returns the
  learner to the card they came from; it works without JavaScript. Include
  makes a word practise production whatever its frequency, Latin and Ancient
  Greek included, once it meets the conditions above: a word added before it
  is Mature starts once it is Mature.
- **Don't practise producing.** A word item's **Production card** answer side —
  in its More menu — and the recognition card's More menu of a word
  that practises production (through the band or an include) offer **Don't
  practise producing** *word* (part of speech); an Idiom is never offered it.
  Choosing it records *exclude* and works without JavaScript. The word stops
  practising production at once: its Production cards stop, and neither a
  first production attempt nor a due Production review is served while it is
  excluded. Every active incomplete Production plan entry for the word —
  including one already shown or answered Again — leaves the plan with reason
  `ineligible`, keeping its position, shown mark and history and faking no
  grade; a recognition review graded Again that ends the word's maturity does
  the same in its grade transaction. The latest choice wins; the word keeps
  its Production progress and log, so choosing Practise producing later
  resumes them. The page after the choice offers an immediate **Undo**,
  following the Discard undo pattern: Undo puts the previous choice back
  (including its chosen time) or deletes the row when there was none, and
  closes once another Study action, a later Production choice for the same
  word or a Production grade in the language follows. In the same transaction
  a same-day Undo clears the word's `ineligible` Production plan tombstones
  when the restored choice makes it practise production and it still has a
  usable Production sentence; it never clears another removal reason, and a
  next-day Undo leaves the old plan as it stands. Choosing Practise producing
  afresh mid-day does not restore a tombstone; the next day's plan picks the
  word up. The recognition card of an excluded word offers Practise producing
  again.
- **Discard.** Once the answer is shown, the Production card's More menu also
  offers **Discard** *word* (part of speech) everywhere, after Don't practise
  producing: the same Discard by vocabulary identity as a recognition card's
  (ADR 0146), with its Undo on the next card. Discarding holds the word and
  removes every active entry of its identity from today's daily plan with
  reason `discarded`; it keeps Study progress and Production progress and log,
  and a same-day Undo restores the plan entries in place.
- **Report.** Once the answer is shown, the Production card's More menu also
  offers **Report** *word* (part of speech), after Discard. The report applies to
  the sentence the card showed, its Study material or a used Review context:
  **Wrong word** holds the word and its active daily-plan entries leave as
  `held`; **Unsuitable context** on a Review context retires that context while
  leaving the material alone, and on the Study material supersedes the material
  so the word is re-introduced from another context, its entry leaving as
  `reintroduced`. Production progress and its log are kept, a retired sentence
  is never chosen again for production, and the report's Undo works as on
  Today's cards (see [Study reports](#study-reports)).
- **Unchanged by a choice.** Choosing to practise (or not) changes no Study
  progress, coverage or evidence page, and never removes Production progress
  or its log: a word that stops practising, including one whose recognition
  review lapses its maturity, resumes with its progress when included again.
- **Not offered.** Already known (retired, ADR 0202); it was never a Production answer. Mark as known for recognition is not offered on a Production card (ADR 0207 §1); **Don't practise producing**, **Discard** and **Report** remain available there, including on a recognition-only Marked known word.
- **Production progress.** Each word's production has its own FSRS memory,
  created by its first attempt: the first graded Production card for an
  eligible word with no Production progress. Either grade creates that separate
  memory, and an Again repeats the original plan entry. A production grade never
  changes Study progress, so it never makes a word Mature, ends its maturity,
  or changes coverage or the Study evidence page. Today's Production entries
  count in its plan and finishing without changing Study progress.
- **Keep going and Early reviews (retired).** The optional **Keep going**
  stream after Today and its **Early reviews** are retired (ADR 0193 §10): their
  page and form addresses redirect to the language's Today and record nothing,
  Production progress is kept, and Today's daily plan is the only Study session.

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
  holding an Encounter of the word, the most recent Encounter first; then the
  Book that earned the word its tier (the Current reading for tier 1, the
  tier Book for tier 2, and none for tier 3); then the best in the Corpus.
- **No spoiler.** Study quotes only a Book's **Read text**: the sentences its
  counting, placed Read spans cover entirely, taken together across spans
  (ADR 0159). A counting span lasts at least the Encounter threshold, so a
  flipped-past page gives nothing; a sentence only partly covered by any span is
  not read, while a sentence split across two spans is read once both parts are.
  Read text is the same in every bucket: a Book with no counting span, To Read,
  On hold, Read or Started, has none. The Reading position no longer bounds it.
  No introducing sentence, for a word or an Idiom, and no Review context is
  chosen from outside Read text, at any step. A word whose only passing
  sentences lie outside it is not marked unpreparable for that reason: it waits
  and is tried again when a new counting span covers one or the analysed Books
  change, not on every plan. A waiting word also does not hold the preparation
  window: until its reading evidence changes, planning reaches past it to
  prepare and offer other new words, so a waiting head does not by itself leave
  the learner without new words. A word not yet introduced whose ready
  material's sentence now lies outside Read text has that material superseded
  on the next plan and is prepared again from Read text like any new word, as
  an Idiom's is; it then counts in the preparation window like any new word
  that is not waiting on unchanged reading evidence. Material already inside
  Read text is unchanged, material for a word already in study is never
  replaced by this rule, and a Study material refresh keeps the same occurrence
  (ADR 0154).
- Preparation is demand-led and stays about one Study day's maximum offer (30
  words) ahead of the learner, so providers are not paid for words the learner
  may never reach. It is triggered when Today is opened, when a new-word plan is prepared,
  at the Study day rollover, when a Book's analysis is published with its
  Vocabulary counts and its evidence revision, when a Device report moves a Started Book's Reading position or
  records Lookups for a Book in a study language, and when a Read span is
  placed in a Book's current analysis, in every language Study serves, whether
  or not the learner has opened Study for it yet. A prepare-ahead job also runs
  at 03:00 Europe/Berlin, two hours before each Study day starts, for every
  language the rollover plans: it queues one coalesced plan and the Review
  contexts still needed, makes no daily plan, and the plan never waits for it.
  Device triggers are coalesced like the others. The first open is then usually
  instant. The window is the
  same, so a trigger costs at most about one day's maximum offer of provider
  calls, and nothing is sent without configuration and consent.
- Preparation follows the language's Study status. Under Maintaining or Paused
  no new-word material is prepared; re-introduction still is. Every trigger
  still queues planning, and planning decides. Choosing Acquiring queues
  planning at once, as opening Today does.
- A word whose sentences all fail the sentence-quality gate, or whose meaning
  is omitted by the provider on its merits, is marked unpreparable with its
  reason and skipped. Any other provider omission is retried later.
- When the provider answers `lemma_mismatch` for a word's sentence (the
  sentence uses a different lexeme), preparation tries the word's next sentence
  in the same order, at most three provider calls per preparation (ADR 0169,
  #2723). The
  rejected sentence is remembered for the word in that analysis run, so it is
  never sent to the provider again for the word until an Analysis update gives
  it a new run. A refresh does not move on to another occurrence. When every
  sentence is rejected, or the three calls are spent, the word is unpreparable
  for its meaning; its next attempt, once its evidence changes, starts after
  the rejected sentences. The answer flags no occurrence, changes no vocabulary
  identity and is not shown to the learner: a wrong word is still repaired from
  a Wrong-word Study report.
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
  **withdrawn by a correction**. It stops coming up for review, leaves today's
  daily plan (`withdrawn`), and is shown as
  such, its progress is kept, and it returns if evidence reappears. Opening
  Study does not check withdrawn words: a background check does, after an
  Analysis update, a confirmed correction or exclusion, a withdrawal, and at
  the Study-day rollover, so a word returns when that check runs.
- The identity a correction points to is never put into study automatically.
  Corrections never create reviews.

### Study reports

Decided in [ADR 0135](../adr/0135-study-reports.md). When Study material is
wrong, the learner reports it from Today's cards. **Report** appears after
**Show answer**, in the card's More menu (see [Reviews](#reviews)). The
reported review is not graded. The learner picks one of two kinds and may add a
note.

- **Wrong word.** The occurrence belongs to another vocabulary identity, for
  example `kam … umhin` studied as `kommen` rather than `umhinkommen`.
  - The word is **held**. It gets no reviews, leaves today's daily plan
    (`held`), is not part of Today's
    finish line, and does not fall overdue. Its Study progress is kept. A new word that
    is held leaves today's plan (`held`) and is not planned again while held.
  - The repair happens on the report's **remediation screen**, which previews
    and confirms a Lemma correction or Occurrence exclusion on the reported
    occurrence and offers the matching occurrences in the Corpus to correct too.
    Each open report in the Reported words list links to its screen.
  - The report ends when a Lemma correction or Occurrence exclusion is
    confirmed on the occurrence. It also ends when an Analysis update gives the
    occurrence a different effective vocabulary identity, or when the
    occurrence no longer exists. The word is then re-introduced on the next
    Study day, as after a correction. Confirming a repair that leaves no open
    Wrong-word report in the language returns to the Study overview with the
    reported-words completion message; while another open report remains it
    returns to Reported words.
  - **Dismiss** ends the report without a repair. The word's due date moves
    later by the time it was held. Dismissing the last open Wrong-word report
    returns to the Study overview with the reported-words completion message;
    while another open report remains it returns to Reported words. A repeat
    dismissal of an ended report changes nothing and returns to Reported words
    with no completion message.
- **Unsuitable context.** The identity is right, but the context does not teach
  the word's own meaning, for example `immer` inside the Idiom *immer wieder*,
  or a wrong Gloss or translation.
  - The word is not held. The sentence is never used again as the word's Study
    material, Review context or Production cue. The reported card leaves
    today's daily plan (`reintroduced`), keeping "N left" honest. On the
    introducing material the word is re-introduced from another context on the
    next Study day; on a Review context the word's Study material is unaffected,
    nothing is re-introduced, and the next Mature review uses the next Review
    context.
  - A Production card's report applies to the sentence the card showed, its
    Study material or a used Review context, and keeps the word's Production
    progress and log. On the introducing material it replaces the material and
    leaves the active Production entry `reintroduced`: for a Production-only
    word whose recognition review is not due, the reported Study day keeps no
    Production plan entry and serves no Production card once the replacement
    material lands, while on the next Study day the daily plan includes the
    word's Production entry again with the replacement sentence and the
    recognition due time stays what it was. On a used Review context it retires
    that context, leaves the material alone, and the sentence is never chosen
    for production again.
  - The learner can undo the report while the card is still shown, as on
    Today's cards; the Undo restores the material or ends the report as undone,
    while the plan entry stays removed.
  - The rejected context's Gloss and translation are kept as evidence.
- **Nothing left.** If no valid context remains for the word's introducing
  material, the word is withdrawn as after a correction, with its own reason
  when every context was reported as unsuitable. It keeps its progress. A word
  whose Review contexts are all unsuitable keeps its Study material and
  continues to rotate from the next one.
- **Reported words.** Study lists open Wrong-word reports, each with a link to
  its occurrence and **Dismiss**.
- Reports are made on Today's cards (recognition and Production).

### Discarding

Decided in [ADR 0146](../adr/0146-learners-can-discard-study-items.md). Some
words are real but not worth learning, such as German *31er* ("the number 31
bus"). The learner can **Discard** a word or Idiom when Study introduces it or
on one of its reviews in Today, and on its Production card.

- **The action names what it discards**, for example "Discard *31er* (noun)
  everywhere". It sits in the card's More menu — on a recognition card before
  **Report**, not in its place: a wrong identity is a Wrong-word report, not a
  discard; on a Production card after Don't practise producing. It takes
  effect at once, with an undo on the next card. It counts for the card shown
  when the word's material was refreshed to another material of the same word,
  and records nothing when the material it names is unknown, belongs to another
  word, or the word's current material was replaced by a report or correction
  (ADR 0193 §B3).
- **It applies to the item everywhere** in the study language's Corpus,
  including Books added later. A word is keyed by its vocabulary identity, so
  another part of speech of the same lemma stays separate. An occurrence
  corrected to a Discarded identity is Discarded.
- **It claims no knowledge.** A Discarded item is never Mature by being
  discarded, and it is never a candidate for planned new words or Study material
  preparation.
- **In today's plan**, a discarded planned new word leaves its entry: nothing
  replaces it, and it does not count in Today's finish line.
- **An item in study is held.** It keeps its Study progress and Learned
  meaning, leaves today's daily plan (`discarded`), gets no reviews, is not
  part of Today's finish line and does not fall overdue. Undoing the Discard
  the same Study day restores the plan entry in its place; an Undo on a later
  Study day leaves the old plan as it stands. Restoring it resumes where it
  was, its due date moved later by the time it was Discarded.
- **Production progress is kept.** Discarding a word from its Production card
  keeps its Study progress and its Production progress and log; every active
  entry of the word's identity in today's daily plan — recognition and
  Production — leaves with reason `discarded`, and a same-day Undo restores
  them in place.
- **Coverage.** Discarded words leave a Book's analyzable-token total, so they
  count neither for nor against its coverage. Occurrence exclusions still stay
  in the total.
- **Restoring.** The Discarded and Marked known page
  (`/{language}/corpus/held`) lists the language's complete Discarded items,
  including Idioms and words no longer in any Book, each with **Restore**. The
  Corpus Vocabulary view shows Discarded beside Mature, in study and not yet
  introduced, with **Restore** and **Mark known**; a
  Vocabulary row's Restore returns to the same Vocabulary list position; an old
  Book detail Restore form still restores the word and opens the held page's
  Discarded section, ignoring its `/books/{id}` return address. Book detail
  summarises Discarded as a count linking into Vocabulary and offers no
  vocabulary edits. Marking a Discarded word known replaces its Discard: the word
  becomes Marked known, and its hold starts when it was Discarded (ADR 0206
  §6); a Production entry already removed from today's plan stays removed.
  Conversely, discarding a Marked known word replaces its mark and keeps its
  hold start, stops both recognition and Production, removes the word's active
  plan entries with reason `discarded` at the Discard's action time, and the
  Discard's same-day Undo restores the Marked known row and the entries that
  Discard itself removed (ADR 0207 §3).
- Discarding is offered in Today's recognition and Production cards; it is not
  offered elsewhere.

### Marked known

Decided in [ADR 0206](../adr/0206-learners-can-mark-words-known.md) and
clarified by [ADR 0207](../adr/0207-marked-known-holds-recognition-only.md).
Some words the learner already knows should not take a new-word slot or a
recognition review, while still counting as understood. The learner marks such a
word **Marked known** from its row in a Corpus Vocabulary row or a recognition
card; Book detail's **Words in this book** summary counts each state and links
into Vocabulary instead of offering the edit.

- **The action.** A **Not yet introduced**, **In study** or **Mature** word row
  offers **Mark known** in Corpus Vocabulary; a **Marked known** row offers
  **Unmark**; a **Discarded** row offers **Restore** and **Mark known**, and an
  Idiom offers neither. Corpus Vocabulary rows sit these controls in their last
  Action column, with accessible names that keep "for recognition", and a
  Vocabulary action returns to the same filters, page, loaded revision and row
  focus with its notice and **Undo** receipt rendered in every Vocabulary view
  state, including withheld, 400, 404, 409 and failed pages. Study cards keep
  their current **Mark as known for recognition** wording (ADR 0213 §1). Book
  detail's summary offers no row controls. A word is at most one of Marked
  known and Discarded: marking a Discarded word known replaces its Discard and
  keeps its hold start (ADR 0206 §6). The action applies to the word everywhere
  in the study language, by its vocabulary identity (another part of speech
  stays a separate word), and never makes the word Mature.
- **Bulk marking on a page.** Each word row has a checkbox, and with JavaScript
  a select-page checkbox checks or clears every row checkbox on the current page
  (at most 25 words, `VocabularyBrowsePageSize`). The list offers **Mark known**
  and **Unmark** for the checked rows of that page only; there is no
  confirmation and no action across pages or the whole filter. Bulk Mark known
  applies to the checked Not yet introduced, In
  study and Mature words and skips Discarded rows, Marked known words and
  Idioms; bulk Unmark applies to the checked Marked known words and skips the
  rest. The rows and buttons submit as a plain form without JavaScript; the
  select-page checkbox is not rendered without it. After a single or bulk action
  the page says what it did: a single word names itself ("Marked *Haus* (noun)
  known everywhere in German."), a bulk action counts its words ("Marked 3
  words known"), and a Mark that skipped Discarded words says so ("1 Discarded
  word skipped" or "2 Discarded words skipped"). When nothing applies the page
  says "No words to mark" (or "No words to unmark") with no batch and no
  **Undo**; otherwise one **Undo** reverses the whole batch.
- **The mark holds recognition only.** A Marked known word is held for
  recognition: it is not a new-word candidate, gets no recognition reviews, and
  no Study material or Review context is prepared for it. A word in study keeps
  its Study progress and Learned meaning while held. When a recognition or
  new-word entry of the word is active in today's Daily plan, it leaves with
  reason `marked_known`; nothing replaces it and it does not count against New
  words a day. An active **Production** entry stays in place, even if it has
  already been shown, and an otherwise eligible Mature word can still get its
  first Production attempt or its usual Production reviews, using its existing
  introducing sentence or a previously used Review context; if neither provides
  a usable sentence the card is skipped. The mark is not proof of maturity, does
  not override a Production choice, and changes no Production progress, review
  history, choice or due date; a word marked before it becomes Mature does not
  start Production while the mark is active. A Production card for a
  recognition-only held word still offers **Don't practise producing**,
  **Discard** and **Report**.
- **From a Study card.** On a word's introduction card and recognition review,
  the More menu offers **Mark as known for recognition** *word* (part of
  speech) everywhere after Discard and before Report (ADR 0206 §10, ADR 0207
  §1). Production cards do not offer it. It takes effect at once, with no
  confirmation and no keyboard key; Idiom cards do not offer it. It counts for
  the card shown when the word's material was refreshed to another material of
  the same word, and records nothing when the material it names is unknown,
  belongs to another word, or the word's current material was replaced by a
  report or correction (ADR 0193 §B3). After 05:00 the mark is saved even when
  the new day's plan has no entry for the word or its entry was not shown;
  every other staleness check still applies (ADR 0193 §B2, §B4). A word in study
  keeps its Study progress and Learned meaning and is held for recognition. On
  the word's introduction, its never-graded progress leaves and its material
  and introduced time are saved so Undo restores it. Today's active recognition
  and new-word plan entries leave with reason `marked_known`, Production entries
  stay, and the next card shows **Marked** *word* **known · Undo** while no
  later Study action followed the mark; Undo posts to the batch Undo with the
  Study page as back and restores the recognition plan entry and any removed
  introduction progress in place on the same Study day.
- **Unmarking.** **Unmark** ends the recognition hold. A word that was in study
  resumes with its Study progress and Learned meaning, its recognition due date
  moved later by the time it was held, as Restore does. A word never introduced
  becomes an ordinary new-word candidate again. Unmarking leaves Production
  progress, history and schedule untouched. Unmarking is recorded as an `unmark`
  event with the held-since time and the due-date shift applied, and a word that
  is not marked changes nothing.
- **Coverage.** Marked known tokens count as covered in both the Mature and
  In study figures and stay in the analyzable-token total; no surface shows a
  separate Marked known share.
- **In Words in this book.** Marked known is one of the five word states the
  Book detail summary counts, with a link to Vocabulary filtered to that state;
  the summary has no word rows, edits or state filter.
- **In Corpus Vocabulary.** Marked known is a word state beside Not yet
  introduced, In study, Mature and Discarded on a word row across Books; the
  row offers the same **Restore**, **Mark known** and **Unmark** controls in its
  Action column, with accessible names that keep "for recognition" and the same
  routes, and a
  submitted `back` is validated as a local in-language Vocabulary address with
  no fragment and checked against the page and evidence revision; a Mark,
  Unmark or Undo form whose `back` is a retired Book detail `/books/{id}` is
  refused with `400` and "This form did not come from a word list in this
  language. Nothing was changed.", with Corpus current and nothing changed.
  After a row action the learner returns to the same filters, page, loaded
  revision and row focus; a row that is gone shows the Vocabulary missing-row
  message and focuses the results heading; a refusal uses the Vocabulary
  word-list messages and statuses with Corpus current and a link back to the
  Vocabulary list.
- **On the Discarded and Marked known page.** Below the Discarded list, the
  page's **Marked known words** section lists the language's Marked known words
  newest first by
  when each was marked, each named by headword and part of speech. The list is
  not paged. Each row has a checkbox and **Unmark**, and the section offers one
  bulk **Unmark** for the checked rows: with JavaScript the select-page checkbox
  checks the first 25 rows (without it the checkbox is not shown, and the row
  checkboxes and **Unmark** still submit as a plain form). More than 25 posted
  words is refused, as on Corpus Vocabulary. An empty list reads "No Marked
  known words."; a failed read says the list could not be loaded instead of
  showing it empty. A form returns to the section, and after an Unmark the page
  shows what it did with **Undo** while the batch remains undoable.
- **On Study details and the overview.** The language's Study details page shows
  a **Marked known words** link beside **Discarded words**, with the count of
  marked words ("none" at zero, or unavailable when the list cannot be read, in
  which case the Discarded link says unavailable too); both counts come from the
  same list read. A served language's Study overview row shows the same
  **Marked known words** link beside **Details**, while its Discarded words link
  stays on Details. An unserved language's Study overview row keeps both links
  to the Discarded and Marked known page's lists, since a mark or discard can
  outlive the language's Study availability.
- **Undo.** After a Mark known (Mark as known for recognition on a Study card)
  or Unmark, Corpus Vocabulary or the Discarded and Marked known page shows what
  it did with **Undo**, which
  reverses exactly that action's recognition effect: the marks or unmarks, any Discard a mark
  replaced, the due-date shift an Unmark applied, and today's recognition Daily
  plan entries it removed or restored in place on the same Study day. Vocabulary
  and held-page Undo returns to the same list position and section; Book detail
  shows only a plain message notice and offers no Undo, and a Mark, Unmark or
  Undo form whose `back` is a Book detail `/books/{id}` is refused with `400`
  and the word-list refusal message, changing nothing. Undo of a
  mark restores only entries the receipt names whose plan kind is recognition,
  so an older receipt never reopens a Production entry; Production entries and
  Production progress, history and schedule are left alone.
  Undo is offered while no later Study action in the language followed: a
  graded review, a Production grade, a report, a discard, or another mark or
  unmark. A mark or unmark also closes Discard's own Undo window. Undo deletes
  the batch's mark and unmark events; an Undo on a later Study day leaves the
  old plan as it stands.

## Fluency (retired)

Fluency was the ungraded, open-ended practice that followed Today's reviews and
new words, cycling mature words through Fluency contexts. It never changed
Study progress. [ADR 0157](../adr/0157-mature-reviews-rotate-contexts.md)
retired it in D2, and #3295 dropped the Fluency tables. Nothing replaces it: a
Mature review now shows a Review context, which is a graded review, not an
ungraded practice.

### Reading is the practice

Study has two aims in Today: acquiring new words (planned new words) and
retaining them (reviews). Recognising a retained word in an unfamiliar context
is the learner's reading practice, and Today checks it: a Mature review shows
the word in a **Review context**, and its grade says whether the transfer
happened.

- **Form or sentence.** A transfer gap on same-form Review contexts means the
  sentence has been memorised; a gap only on different-form contexts means the
  forms have not been learned. The same split explains a Mature review's Again
  rate on the evidence page: a Review context is a different form when the
  ranking reached step 1, 2 or 3, and the introducing form when it reached
  step 4.
- **Other meanings.** A Review context that disagrees with the Learned meaning
  is kept with its reason, Gloss and translation, and never shown. Those
  contexts, and Lookups of Mature words on the evidence page, are the evidence
  for open question 7. There is no "this word also means…" card.

## Study evidence

Each study language has a read-only page at `/{language}/study/evidence`,
linked from the language's Study details page, Paused languages included
(ADR 0156, ADR 0195 §2). It shows whether Study is reducing the learner's dictionary use. It
is computed from current data every time it is read and stored nowhere, so it
always agrees with the learner's Devices and analyses. It is not a Study report:
that is a learner's Wrong-word or Unsuitable-context report (see
[Study reports](#study-reports)).

Above the tables it says how many new words are waiting for a sentence the
learner has read: words whose only passing sentences lie outside Read text and
that Study would still prepare. A word below the [Study frequency
floor](#where-new-words-come-from) is not counted, because Study would not offer
it; neither is a word already in study, a Discarded word, a word held by an open
report, or an Idiom.

Its first table, **Lookups per 100 Encounters**, has one row per state of the
word at the moment the learner met it:

- not in study, where a Discarded word counts;
- in study, not Mature;
- Mature, in a form Study has shown;
- Mature, in a Distinct form Study has not shown;
- Mature, in another form Study has not shown.

The last two rows split words met in a form Study has not shown by whether the
form is Distinct against the forms Study had shown before that moment
([ADR 0165](../adr/0165-distinct-forms.md) decision 6). The page does not
evaluate the reopening trigger of ADR 0165 decision 7; it only shows the
figures the trigger reads. When, for a language, Encounters of Mature words in
Distinct forms reach 100 and their Lookups per 100 Encounters are at least
twice the rate in forms Study has shown, a memory per form is reconsidered as
a decision.

The columns are Encounters, Lookups and Lookups per 100 Encounters. A rate with
no Encounters shows a dash, and the raw counts are always shown, so a rate that
rests on little evidence is visible as such.

Its second table shows the **Again rate on Mature reviews**, with one row for
reviews that used a Review context and one for reviews that used the
introducing sentence. Each row shows reviews, Again and Again rate. Readiness,
the share of those Mature reviews that used a Review context, is shown with the
count; the page only shows it. Only reviews since rotation began count: a review with no context
recorded, which is every review before D1, is left out. The Again rate is shown
but decides nothing.

A word is in study from its first graded review or Already-known answer. It is
Mature while the scheduling state after its latest review before the moment has
an interval of at least 21 days, and an Already-known answer makes it Mature
from that moment. The forms Study has shown before the moment are the target
surfaces of every Study material a graded review or Already-known answer
displayed before then, superseded material included, of every Review context a
graded review displayed. An Encounter is classified at its Read span's time and a Lookup at
its own time. Only Encounters and resolved Lookups of words in the language's
analysed Books count; Idioms are not counted.

Below the tables, a table lists the language's **Marked known** and
**Unmarked** events, newest first: each row names the word and its part of
speech, reads "Marked known", "Unmarked", or "Marked known (was Discarded)" for
a mark that replaced a Discard, and shows when it happened (ADR 0206 §11). An
undone mark or unmark is not listed, because Undo deletes its events. Marking a
word known does not change its state in the tables above: Marked known is not
Mature. The table is absent when the language has no such events.

A language with no Device data yet says that the page fills from Device reading
and links to Devices.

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
- The usual agreement check decides a Review context, with the cited senses
  added. A context that cites only a different entry disagrees at once.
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
- Audio. (Production cards, also left out of the pilot, are built in Today's
  daily plan; see [ADR 0166](../adr/0166-production-cards-in-keep-going.md).)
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
- **Already known** was an answer the learner could give when Study introduced
  a word, on its own control beside the two grades. It made the word Mature at
  once, was recorded as an event and never as a grade, completed the word's
  place in today's daily plan, and was offered only at introduction. ADR 0202
  retired it: the introduction card offers only Again and Got it, and a word
  becomes Mature only through graded reviews. Words answered before then keep
  their Mature progress, due dates and events, which the Study evidence view
  still lists.
- New words come from the **Corpus**, the analysed Books in Reading. Study
  draws Study material and Review contexts from all of it, Read Books included.
  The reading tiers and then frequency across the Books in Reading decide
  (ADR 0156), and a Book's bucket does not take it out of the frequency count.
  A Book stays in Reading for good (ADR 0167), so its Study progress is never
  lost.
- A Book's coverage counts Mature words and Marked known words, with in-study
  coverage shown as a second figure. The same coverage drives the comprehension
  bar, Analysis Insights and Reading.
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
   evidence](#study-evidence) page now carries the readiness measure.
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
9. Should the Study day hour be a learner setting?

## What to observe in the pilot

Daily time spent; whether the day's plan is completed; whether tomorrow ever
feels like a penalty.
