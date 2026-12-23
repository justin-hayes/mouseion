# Reading workflow

Status: **Implemented** · Date: 2026-09-26 · Updated: 2026-12-02. Set Aside retirement and independent Hidden visibility are code-complete under ADR 0086; ADR 0117 retired Inbox as a visible state; at the Study cutover [ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md) made Reading the one page of a learner's Books and finishing a Book record history only.

The former Reading working desk, the Current-reading vocabulary snapshot, Reserved vocabulary and the Start/Switch/Read next/End/Finish confirmations are retired. There is no Known vocabulary: finishing a Book changes no vocabulary, and the Current reading's upcoming text may order new words (ADR 0156) but never changes Study progress, scheduling or grading.

## Goal

Support an explicit, reversible path from catalog discovery to reading without
turning a set of intended books into an ordered plan. Reading derives each
Book's bucket from its reading events and pins one Current reading across every
study language, showing the others in neutral title order.

## Shipped workflow

1. A Book enters Reading by a push from Calibre or by Add on the Classical
   catalog; nothing else creates a Book or Reading membership (OPDS catalog
   connections and catalog sync are retired, ADR 0147). A fresh learner's Reading
   stays empty until they push or choose an entry.
2. A push from Calibre, or Add on the Classical catalog, creates the Book as
   **To Read** and prepares it. Preparation follows Reading membership,
   not the bucket: adding a Book prepares it, the Catalog's **I've
   read this** prepares the Book it records as Read, and the switchover tries
   every Book in Reading without a current analysis (running it again only
   queues Books that still lack one). A Book that was added
   from a retired catalog entry and never pushed has no file to prepare from:
   preparing it makes no network request and asks the learner to push it from
   Calibre, with no Retry. Analysis may be queued, running, ready, stale, failed, or
   unavailable; evidence status does not create a recommendation or order.
3. Reading is one page at `/reading` across every study language; its retired
   per-language addresses redirect there permanently. Your books offers a
   language filter (All, then every language with a Book) beside the status
   filter and search. The page opens with the **Current reading** hero at the
   top with its coverage, then the Also reading cards and the More started books
   row, then **Started**, **On hold**, **To Read**, then **Read**. A Book
   appears in exactly one section. Within Started, Books read
   within the last 14 days come first, and the rest follow under a **Not read
   recently · N** subheading, absent when every Started Book is recent; a
   Started Book with no Last read is Not read recently. The Current reading's
   row joins them when it is old, while its hero stays at the top. The hero
   shows the Book's Reading since date, position and coverage (or "coverage
   unavailable"). To Read is in title order; the optional **most
   readable** sort orders it by Mature coverage, the choice is kept in the
   address (`?sort=readable`), and no other section takes it.
4. A Book's bucket follows its latest **Reading event**, ordered by the report's
   status date or the completion's UTC date, then by time. Its Reading events are
   the Book status reports of its linked Document digests, from every Device and
   every digest, and its Reading completions (a Device's Finished status, the
   retired Finish, and Previously read). No event is **To Read**, a Reading
   status is **Started**, an On hold status is **On hold**, and a Finished status
   or a completion is **Read**. A Device's first Reading report is a **Device
   opening** and is skipped when an earlier Finished or On hold report from
   another Device exists, so opening a Book on a second Device never undoes the
   first. Reopening a Read Book reports nothing; **Mark as reading** on the
   Device starts it again. On hold moves a Book aside, and Reading takes it back
   to Started.
5. The one **Current reading** across every study language is chosen in tiers,
   the first tier that yields a Book winning. The Started Book whose latest
   qualifying Reading day in its current run last ended wins first, the end of
   its latest Page visit that day deciding, whatever the Reading times (ADR
   0162); a day qualifies at 5 minutes or more.
   While no Started Book qualifies, the Started Book whose current run has the
   latest Page visit stands in. While none has a Page visit there either, the
   Started Book whose run-starting Reading status report is latest stands in, and
   a tie goes to the Book identifier. A run begins on the date of the reading
   event that made the Book Started; "Reading since" is the first qualifying
   Reading day of a tier-1 Book, the run's first Reading day for a Page-visit
   stand-in, or the run-starting report's status date for a reported one, and
   Page visits before the run do not count. A Book from a lower tier always beats
   one from a higher, so a brief look still never moves an established Current
   reading. Without a Started Book the hero gives way to the empty state, whose
   copy does not mention five minutes. The Current reading needs no analysis: an
   unanalysed Book shows coverage as unavailable. Device reading never adds a
   Book to Reading.
6. **Mark as previously read** is offered and accepted only on a To Read Book;
   it records one completion and moves the Book to Read. From the Catalog,
   **I've read this** creates the Classical Book as Read, or records the
   completion on the existing one. A Read Book
   is not moved back to To Read by hand: a Device's Reading status starts it
   again. Finishing claims no mastery and has no vocabulary effect.
7. Every Book is in one **Book state group** (`CONTEXT.md`). Books that need
   action (Retry, Dead end, Stopped and Maybe stuck) are listed in **Needs your
   attention** above the list, never in it, each with a group pill, its state,
   the sentence that explains it and one main action: Retry, Restart or Start
   again; for a dead end about the pushed file, "How to push again" (the
   Calibre plugin on Devices), never Retry. A job **Taking longer
   than usual** offers no action, since the job timeout ends a hung job, which
   then becomes a Retry. Updates (an Analysis update, a main-text selection
   update, an out-of-date analysis, a withdrawn catalog text) are named in one
   calm notice and stay in their Reading section. Unavailable Books (a language
   this server cannot analyse, a refused Classical source, the legacy Classical
   catalog-unavailable state) are named in their own calm notice, which follows
   the language filter, never count as Needs action, and stay in their Reading
   section with their evidence note; a Book whose language the NLP service
   reports ready again is an ordinary Retry. The rest of the list is
   grouped Preparing (queued, running or not started; "Start now" when there
   is no job), then Started, On hold, To Read and Read. A queued or running
   analysis, EPUB acquisition or Classical preparation says how long it has
   been queued or running. A segmented filter, **All**, **Needs action · N**
   and **Preparing · N**, is a set of links kept in the address
   (`?filter=needs-action|preparing`) that works without JavaScript; the
   retired `?needs=action` redirects to `?filter=needs-action`. The counts and
   the attention block cover the language's Books whatever the search; the
   search narrows only the list. The Book detail page keeps its status line.
   An Unavailable Book's detail page says why it cannot be prepared and offers
   no recovery action.
8. Every Book in Reading has a **Book detail page** at `/books/{id}`. It hosts
   the Book's analysis actions (retry, Analysis update and Source structure
   update), shows its Book language and its bucket, shows its **Reading
   position** among its key figures (below), shows its **Reading time** when the KOReader
   plugin has sent Page visits for its linked documents (the sum of their
   durations as hours and minutes, also for a Previously read Book, nothing when
   there are none; see [Devices](devices.md)) with the Book's **Reading days**
   (below), and summarises the Book's words for **Words in this book**: its
   Study-state counts linking into Vocabulary, its ten most frequent Not yet
   introduced words, and links into Vocabulary with the Book selected
   ([Vocabulary Browse and Concordance](vocabulary-browse-and-concordance.md)). A Book the Reading feed
   lists (one with a Library file) says it is read in KOReader and arrives
   through the reading feed; while its pushed file is still being acquired it
   says it is not available for e-readers yet, and any other Book says nothing
   about e-readers. There is no in-app reader. `/reading?reading={bookID}`,
   an address of the retired working desk, goes to that Book's detail page with
   only `q` passed on, and the former `/library` address redirects to Reading.
   Book detail addresses with any old word-list parameter (`q`, `state`,
   `upcoming`, `page`, `rev`, `row`) redirect to Vocabulary with the Book
   selected. Remove from Reading is
   retired by [ADR 0167](../adr/0167-a-book-is-never-removed-from-reading.md):
   a Book, once it exists, stays in Reading for good.

The projection decides Reading state from the stored Device facts. Read next,
End, Finish and Read again are retired. Migration
`000123_drop_book_dispositions_and_primary_goals` drops the two retired tables;
their rows are intentionally discarded (spec #3119), because nothing reads or
writes them and the projection no longer needs them. Recovery is only from a
database backup taken before the migration; the down script recreates the
tables empty.

The current product and architecture decisions are [ADR
0153](../adr/0153-book-reading-state-is-a-projection.md), which amends
[ADR 0078](../adr/0078-book-dispositions-and-current-reading.md) as amended by
[ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md).
ADR 0072 records the superseded Goal/ordered-Journey model as historical
context.

## Reading days

A **Reading day** is a day the learner read a Book on KOReader. It starts at
05:00 Europe/Berlin, the Study day's boundary, computed from the Berlin calendar
date as the Study day is, and a Page visit counts for the day it started, even
when it runs past the next day's start. Book detail's Reading time section shows
how many Reading days the Book has, the last one as a date, and a paged list of
the days, newest first, each with the time read that day (ten days a page,
`?reading_days=` names the page). The days sum the Page visits of the Book's
linked documents, so they follow the Document link as the Reading time does.
Like the Reading time, they are a signal only: nothing here changes Study.

## What you've read

Book detail's **What you've read** section sits next to Reading time and shows
the shape of the learner's reading: each selected unit of the Book's main text,
in reading order, with its title, the share of its text read and when it was
last read, plus the Book's total share over the selected units. A unit's share
is the union of the placed pieces of its Read spans of at least 5 seconds in the
Book's current analysis, as a whole percentage rounded down, so overlapping and
repeated reading count once and never push a unit past 100%. Whitespace that
lies only between read pieces, or between a read piece and an end of the unit,
counts as read: a page that ends at a paragraph or sentence boundary stops just
before the separator the next page starts just after, and those few characters
must not hold a fully read unit at 99%. A gap holding any other character, such
as a skipped page, still counts as unread. A unit the learner
skipped shows 0%, and the Book total is the covered share of all selected units'
text, so a long skipped unit weighs more than a short one. The last read time is
the latest such span that showed part of the unit, in the Reading position's age
wording. A unit whose title fell back to its EPUB manifest ID has no readable
title, so it is shown by its place in reading order, "Section N", in every
learner-facing place that names it.

The section is absent when the Book has no placed Read span of at least 5
seconds in its current analysis, so a Book the learner has not read on their
Device stays uncluttered; a span still waiting for placement, one placed against
an earlier analysis, or one shorter than 5 seconds does not make it appear. What
you've read is a signal only: nothing here changes Study, coverage, the
Current reading or Reading time, and it follows the Document link as the Read
spans do. It is worked out on every read, never stored, so an analysis update or
a new link shows at once. See [Devices](devices.md#read-spans).

## Reading position

A Book in Reading has a **Reading position**: the latest known place in it, a
fraction of the whole Book. Each one is a **Position report**, and the Reading
position is the latest report by recorded time, with insertion order breaking a
tie. A Book with no report shows **No position yet**, which is not 0%. Terms are
defined in [`CONTEXT.md`](../../CONTEXT.md).

- **Device position.** KOReader's progress sync (see
  [`devices.md`](devices.md)) reports a place. A push for a Document digest
  linked to the Book is recorded as a Position report with the source progress
  sync, at the time of the push, carrying the Device that pushed it. The latest
  report wins. A push supersedes the Book's latest report only when that report
  is a progress sync from the same Device less than five minutes old; otherwise
  it adds one. A later statistics report does not replace an earlier push: it
  becomes the position, and the push is kept.
  Book detail shows a device position as the percentage, "from <Device>, <age>"
  with the age in a `<time>` element. A device report's fraction is KOReader's
  percentage rounded to six decimals, and it keeps KOReader's progress string.
  Nothing here changes a Book's bucket, the Current reading or Reading history.
- **Statistics position.** The Page visits the KOReader plugin sends (see
  [`devices.md`](devices.md)) also place the learner. For each Reading day a
  batch touches, a Document digest linked to the Book gets one Position report
  with the source statistics: its fraction is the page of the day's last visit
  over that visit's page count (rounded to six decimals, held within 0 to 1),
  it is recorded at the time that visit ended, and it carries the Device that
  sent it. The day's last visit is the one that started last, the greater page
  winning a tie. Later visits of the same day replace the report, computed over
  all the day's stored visits, so a late upload of an earlier visit changes
  nothing. A statistics report competes like any other: the latest by recorded
  time is the Reading position. Book detail and the Current reading hero show
  it as the percentage, "from <Device> statistics, <age>" with the age in a
  `<time>` element, and no chapter (the visit's page is a page of KOReader's
  layout, not a place in the analysed text). A digest linked to no Book gets
  no report. Unlinking a confirmed link deletes the Book's statistics reports
  of that digest with its device reports, and the Reading position falls back
  to the latest remaining report; linking the digest again creates them again.
- **Chapter.** When the latest report is a device report, Book detail and the
  Current reading hero add "in <chapter>" between the percentage and the source
  wording ("43% · in Zweites Kapitel · from Palma, 2 hours ago"). The chapter
  is worked out each time Book detail or the Current reading is read and is
  never stored; it is loaded only for the Current reading's Book, and
  Reading's list entries never load it. It
  appears only when the report's Document digest equals the Document digest of
  the content revision the Book's current analysis was built from, and the
  report's progress is a KOReader xpointer into a spine item
  (`/body/DocFragment[N]/…`, N counted from 1) that has a unit in that
  analysis's text. Navigation, non-linear, non-XHTML and empty spine items have
  no unit, so a position in one shows no chapter. A front or back matter unit
  still anchors. A unit titled only by its manifest ID reads "Section N", N
  being its place among the analysis's units in reading order. A report for
  another file than the analysed one, a
  Book with text but no analysis and a position outside the text add nothing.
- **Current reading.** The Current reading hero at the top of Reading shows the
  full position (or **No position yet**) with its chapter and source. It records
  no position.
- **Sentence.** Book detail quotes the sentence where the learner stopped
  reading on KOReader, under the chapter line, shortened with an ellipsis at a
  word boundary when it is long. A River job, queued by the push that adds a
  device report to a linked digest and never run inside the kosync request,
  anchors each device report that has a chapter and no anchor yet. It re-walks
  the chapter's XHTML with the extraction contract the analysis was built from,
  counts the xpointer's path and `text()` index the way KOReader does (a
  whitespace-only text node is not counted, a soft hyphen and a no-break space
  are characters), and takes the analysed sentence at that character: the one
  whose offsets contain it, the next one when it falls in a gap, the last one
  when it is past the end. Each anchor records the **precision** that placed
  it, and the quote shows for every precision but the last:
  - **exact**: the path and `text()` index match the file's XHTML.
  - **unwrapped**: the path matches once the elements crengine adds around
    content (`autoBoxing`, `floatBox`, `inlineBox`, `rubyBox`, `pseudoElem`)
    are removed from it. The character maps as for exact. Newer KOReader
    versions write none of them, so this is the rarer case.
  - **element**: the path names an element only, or its path or offset does not match but its first elements do.
    The position is the start of the text of the deepest element the file has
    on the path: the first character any text below it emits, so a `div`
    that opens with a paragraph starts where the paragraph does. An element
    with no text at all gives way to where the next text in the chapter begins,
    or to the end of the chapter's text when no text follows it, so a position
    on an empty padding paragraph at a chapter's end is the chapter's end. The
    `html` and `body` elements
    alone are no place: the start of the body is the chapter's first sentence,
    which the position is not known to be in.
  - **unit**: nothing of the path below the body is in the file (the body
    alone, a paragraph past the last, a wrong omitted index). Only the chapter
    shows, so a sentence from somewhere else is never quoted.

  The quote is made against the Book's current analysis. A chapter left out of
  Study (it has no sentences), an extraction contract the locator cannot
  reproduce, a path whose spine item is no unit, or an anchor from an earlier
  analysis, keeps only the chapter
  line. The anchor belongs to its report: thinning and unlinking delete the
  report and the anchor with it; a statistics batch replaces only its Reading
  day's statistics report, which never has one. Anchoring twice changes
  nothing, and an existing anchor is not rewritten: its precision improves
  only when its report is anchored again (a new analysis, or a new report). The
  quote changes no Study state, bucket, Current reading
  or Reading history. The Current reading shows it only when it has no chapter
  line to show, as for a classical Book's generated file, whose one unit spreads
  over many spine files.
- **Books without text.** A Book with no text at all, as a Previously read
  Book added by its title alone, has nothing to find a chapter in. Book detail
  shows the Book's ordinary analysis status instead of a special hint under the
  position, so nothing tells the learner to move the Book to To Read. The
  missing chapter changes no bucket, Current reading, Reading history or
  Study.
- **Document links.** A Document link joins a Document digest to one of the
  learner's Books. A push for a digest with no link links it automatically when
  exactly one of the learner's Books carries it, in any content revision
  (current or superseded) and whether or not the Book is in Reading. Several
  Books carrying it is ambiguous and links nothing; none leaves it an Unlinked
  document. A Book acquired after the push is matched on the next push, with no
  background job. A dismissed document is never linked by a push. A new
  link's first reports are the digest's stored push, if there is one, and one
  statistics report per Reading day of its stored Page visits, if there are
  any, whichever way the link is made. Book detail lists the Book's links
  under the position: the digest, the Device that last pushed it, whether it was
  linked automatically or by the learner, and the last push. Links and reports
  belong to the Book and are kept, and a later push still reaches it.
- **List entries.** Reading shows the position on each To Read and Read entry
  as a whole percentage ("35% read"), loaded in the same query as the Book.
  A Book with no position shows nothing, never 0%.
- **Display.** The percentage is whole and rounded down, so 99.6% never reads as
  100%. A position shows where it came from: the Device and how long ago, with
  the age in a `<time>` element ("35% · from Palma, 2 hours ago"), and
  "statistics" before the age for one the Page visits of a Reading day gave.
- **A signal only.** A Position report never finishes, starts or ends a
  reading and never changes a bucket or the Current reading, and 100% does
  not finish a Book. Reports belong to the Book and are kept.
- **Stored per Book**, owner-scoped, never per language or per reading, and
  every report is kept. A statistics report is replaced only by a later batch
  of its Reading day. A push supersedes the Book's latest report only when that
  report is the same Device's progress sync less than five minutes old;
  otherwise it is added and kept, even when a later statistics report becomes
  the position.

## Lookups resolve to a word in the Book's text

A **Lookup** (see [`devices.md`](devices.md)) is the raw strings KOReader sent:
the word the dictionary was asked for, the selected text and 15 words of
context either side. KOReader's word is not a lemma, so Mouseion ties each
Lookup of a linked, analysed Book to the **Annotation occurrence** the learner
selected, and shows that occurrence's effective vocabulary identity. This is
display only: it never changes Study, an order or a bucket.

- **The matching rule.** The surface is the selection, or the word when there
  is none. Mouseion looks for the context before, the surface and the context
  after, in that order, in the text of each extracted unit of the Book's
  current completed analysis. Texts compare Unicode-normalised (NFC), with every
  run of whitespace as one space, a typographic apostrophe as a straight one
  and case kept, so `Haus` is not `haus` and a line break differs from a space
  in nothing.
  - **The context sits immediately around the surface.** The only tolerance is
    one space at each join between a context and the surface, because KOReader
    joins its words with spaces and the text may have none where punctuation or
    an elision comes: `(` and `Das`, or the Italian `dell'` and `anima`. A join
    with no space never splits a word, so the contexts `foo` and `baz` around
    `bar` do not match inside `foobarbaz`; word boundaries are not required
    otherwise.
  - **Where a context may differ.** A context may end differently from the
    unit only where the unit starts or ends: KOReader's context runs on into
    the neighbouring chapter, or is empty because the surface is the unit's
    first or last word. That cut needs no separator. Anywhere else an empty
    context matches nothing, a context that starts or ends inside a word does
    not match, and punctuation between the surface and its context that the
    unit does not have does not match either.
- **One match.** The matching function returns the surface's one span in a
  unit, or no match: a context found twice in a unit is no span. Exactly one
  unit with exactly one match resolves the Lookup. A context found twice (a
  repeated phrase, in one unit or in two) is **ambiguous** and a context found
  nowhere is **not found**; both stay unresolved rather than guess.
  Other Books and the Corpus are never searched, so a common word is never
  attributed to the wrong place.
- **The occurrence.** The match's start offset (in code points of the unit's
  text, the analyzer's own offsets) picks the analysed occurrence that covers
  it, preferring one that covers the whole surface. A match inside text the
  analysis dropped, such as a Distributor's front matter, has no occurrence and
  is **not found**.
- **One card per occurrence.** Lookups that name the same occurrence show as
  one card when the list is read, whichever word each sent: a dictionary retry
  of the lemma after the inflected form found nothing is not a second card. It
  takes its date, Device and raw strings from its newest Lookup, so the list
  stays newest first. A resolved Lookup's occurrence is the token it resolved to
  in the Book's current analysis; a Lookup that is unresolved or not tried yet
  has no token, and Lookups of the same Document digest with the same selection,
  context before and context after show as one card. Two occurrences of one word
  stay two cards.
- **Why a Lookup stays unresolved.** Each unresolved Lookup records a reason:
  **no link** (its document is linked to no Book), **no text** (the Book has
  no acquired text, as a Previously read Book added by its title alone),
  **no analysis** (it has text but no current completed analysis), **not
  found** or **ambiguous**. A Lookup that waited for text reads as waiting for
  the analysis as soon as the Book has its text, without a new resolution.
- **The word shown.** The occurrence's effective vocabulary identity is read
  whenever the Lookups are listed, never stored, so a confirmed correction to
  the lemma changes the word shown and an excluded occurrence is not listed at
  all. A proper noun, a particle, a function word (ADR 0140) or a speaker label
  of the snapshot's recorded structure is such an occurrence: it is not listed
  and is not counted, and a later correction that gives it a word brings it
  back. A Multiword Lookup is listed while at least one of its words is a word.
  Unresolved and not-yet-tried Lookups stay listed. The list drops the others
  before it pages, so a page stays full and "more" stays true only when another
  listed card follows. An imported classical word shows its citation headword,
  as a Vocabulary row does.
- **Counts are per occurrence.** "looked up N×" on a Vocabulary row and the
  Study evidence page's Lookup events count each occurrence once, however many
  times it was looked up; an evidence event takes the occurrence's newest
  Lookup time. Confirmed Lemma corrections and Occurrence exclusions apply to
  the count as to the word shown, and a Lookup that is unresolved or counts as
  no word counts for nothing.
- **How a Lookup is counted.** A Lookup counts towards the same words that keep
  its card listed, at the occurrence it resolved to. A Lookup of a Multiword
  token (*zum* = *zu* + *dem*) counts once towards each of its words that has an
  effective vocabulary identity, so a token whose first word has none still
  counts towards the others (a Lemma correction can give a word one). Several Lookups of one occurrence
  count once per word (ADR 0177), and the Study evidence page's Lookup event
  takes the occurrence's newest Lookup time. A word with no identity counts
  towards nothing, and a confirmed Lemma correction or Occurrence exclusion
  applies to each word, as it does on the list. "looked up N×" on a
  Vocabulary row and the evidence page's Lookup events both read this one count.
- **Too rare to study.** A resolved word below the Study frequency floor
  (ADR 0160) that is not in study shows the neutral status badge "Too rare to
  study" beside it, titled "Used less than about once per million words of
  <the Book's language>". Each word of a multiword Lookup is judged on its
  own. A word already in study, a word above the floor, an unresolved Lookup
  and a Book in a language with no frequency data show nothing. The list reads
  the page's Corpus forms and the learner's progress when it renders; the badge
  changes nothing.
- **When it runs.** A River job resolves one Book's Lookups, in its own queue
  and never inside the plugin's request. The write that makes a Lookup
  resolvable queues the job in its own transaction, so a crash cannot store the
  Lookups and lose the job: storing Lookups for a linked digest, a push that
  links a Book that carries the digest, the learner linking or resolving an
  Unlinked or ambiguous document, and publishing an analysis. Starting the
  server also queues any Book with Lookups still to resolve, which catches up
  anything queued by no write. A Lookup is still to resolve when it has no
  resolution against the Book's current analysis, or its resolution waited for a
  link, the Book's text or its analysis (**no link**, **no text**, **no
  analysis**), so linking a digest again, to the same or another Book, queues the
  resolution whether or not that Book is analysed. The job is idempotent and safe
  to retry: it stores nothing if the analysis changes while it runs. A
  resolution records the analysis run it was made against, so a Lookup resolved
  against an earlier analysis is not shown as resolved and is tried again.

## Highlights resolve to the sentences they cover

A **Highlight** (see [`devices.md`](devices.md)) is a passage the learner marked
in KOReader, kept with the xpointers that bound it and its text. Mouseion finds
each Highlight of a linked, analysed Book in the Book's text and records the
exact span and every sentence it touches (spec #2896). A Highlight is a signal
only: it never changes Study, an order or a bucket. It only lets
later features ask whether a sentence is highlighted.

- **The unit.** `DocFragment[N]` in `pos0` and `pos1` names the Nth spine item,
  counted from 1; the unit is the one of the Book's current completed analysis
  with spine index N-1. Different fragments in the two xpointers mean the
  Highlight **crosses chapters**, and an xpointer that is not a `DocFragment`
  location is **not found**. Element paths after the fragment are not walked. A
  spine item with no unit, or whose unit is left out of Study (front and back
  matter), is **outside the analysed text**: a Highlight there is never forced
  onto unrelated text.
- **The matching rule.** The Highlight's text is looked for in that unit's text
  alone. Texts compare Unicode-normalised (NFC), with every run of whitespace
  (line breaks included) as one space, soft hyphens (U+00AD) removed, a
  typographic apostrophe as a straight one and case kept. This is the rule the
  Lookups use, which also ignores soft hyphens. Exactly one match gives the
  span (in code points of the unit's text, the analyzer's own offsets); a text
  found twice is **ambiguous** and one found nowhere is **not found**, so a
  guess never picks the wrong place. A Highlight whose text the learner edited
  on the device is **text edited on the device**: edited text is never matched.
- **Covered sentences.** A resolved Highlight covers every sentence of the unit
  whose offsets overlap its span, in order, so a passage over several sentences
  covers them all and one that starts or ends mid-sentence covers those
  sentences too. The first is its study sentence. A match with no analysed
  sentence under it, such as trimmed front matter, is **outside the analysed
  text**. A table of the covered sentences, indexed by owner, answers "is this
  sentence highlighted?".
- **Why a Highlight stays unresolved.** Each records a reason: **no link** (its
  document is linked to no Book), **no text** (the Book has no acquired text, as
  a Previously read Book added by its title alone: Book detail says "Needs the
  Book's text: add it to To Read"), **no analysis**, **crosses chapters**,
  **outside the analysed text**, **text edited on the device**, **not found** or
  **ambiguous**. A Highlight that waited for text reads as waiting for the
  analysis as soon as the Book has its text.
- **When it runs.** A River job resolves one Book's Highlights, in its own queue
  and never inside the plugin's request. The write that makes a Highlight
  resolvable queues the job in its own transaction: storing, editing or
  deleting Highlights of a linked digest, a push or statistics that link a Book
  that carries the digest, and the learner linking or resolving an Unlinked or
  ambiguous document. Starting the server also queues any Book with Highlights
  still to resolve. Storing a Highlight again clears its previous resolution, so
  an edited Highlight resolves again to its new sentences. A Highlight is still
  to resolve when it has no resolution against the Book's current analysis, or
  its resolution waited for a link, the Book's text or its analysis. The job is
  idempotent and safe to retry: it stores nothing if the analysis changes while
  it runs, and a resolution records the analysis run it was made against.

## Interaction and recovery contract

- Reading has no learner-authored sequence, ranking, forecast, or suggested
  next Book. The most readable sort is optional, and coverage describes current
  evidence only.
- Server-rendered links, forms, labels, and status text remain usable without
  enhancement. Mutation outcomes preserve a useful route and announce feedback;
  focus and keyboard order follow document order.
- Empty To Read, failed or stale analysis, unsupported-language, and recovery
  states retain a clear path back to Reading, Catalog, or the relevant retry.
- The Book detail words summary keeps its states distinct and never turns one
  into a successful zero: no completed analysis shows the present message with
  no counts or links; **Updating vocabulary counts** and **Vocabulary counts
  unavailable** (bounded retries exhausted) withhold counts and preview with a
  plain **Refresh status** link that only re-checks and never requeues work or
  reruns analysis plus **Browse all words**; a failed or timed-out read says
  **Words could not be loaded** with **Try again** and the page returns 200. A
  Book with no words says so with no links; no Not yet introduced words keeps
  the counts and links and says **No words left to introduce in this Book.**
  Vocabulary keeps the matching filters, recovery and paging states above.
- Compact and desktop layouts retain Book identity, status, and primary actions
  without page-level horizontal scrolling. Reduced-motion preferences are
  respected.

## Acceptance coverage

Playwright browser smoke covers the catalog-to-Reading path, bucket
controls, Read history, the Book detail
page, language-change recovery, recovery states, keyboard/focus semantics, and
compact/desktop layouts. PostgreSQL integration tests cover bucket and
completion/history provenance. See
[`../design/screen-inventory.md`](../design/screen-inventory.md) for current
screen responsibilities and [`../../e2e/README.md`](../../e2e/README.md) for
running browser acceptance.
