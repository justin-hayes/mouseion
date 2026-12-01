# Reading workflow

Status: **Implemented** · Date: 2026-09-26 · Updated: 2026-12-01. Set Aside retirement and independent Hidden visibility are code-complete under ADR 0086; ADR 0117 retired Inbox as a visible state; at the Study cutover [ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md) merged the Reading page into My Books and made finishing a Book record history only.

The Reading page, the Current-reading vocabulary snapshot, Reserved vocabulary and the Start/Switch/End/Finish confirmations are retired. There is no Known vocabulary: finishing a Book changes no vocabulary, and the Current reading is a focus only and has no effect on [Study](study.md) (ADR 0141).

## Goal

Support an explicit, reversible path from catalog discovery to reading without
turning a set of intended books into an ordered plan. Reading records each
Book's workflow disposition, pins the Current reading (at most one per study
language) and shows the others in neutral title order.

## Shipped workflow

1. A Book enters Reading by a push from Calibre or by Add on the Classical
   catalog; nothing else creates a Book or Reading membership (OPDS catalog
   connections and catalog sync are retired, ADR 0147). A fresh learner's Reading
   stays empty until they push or choose an entry.
2. A push from Calibre, or Add on the Classical catalog, creates or restores the
   Book as **To Read** and starts the same preparation as moving a Book to To
   Read. A Book that was added from a retired catalog entry and never pushed has
   no file to prepare from: preparing it makes no network request and asks the
   learner to push it from Calibre, with no Retry. Analysis may be queued, running, ready, stale, failed, or
   unavailable; evidence status does not create a recommendation or order.
3. Reading, one page per study language, opens with the **Current reading** hero
   at the top with its coverage (Mature coverage and in-study coverage), then
   **To Read**, then **Read**. The Current reading is also listed under To Read,
   labelled Currently reading. To Read is in title order. The optional **most
   readable** sort orders it by Mature coverage; the choice is kept in the
   address (`?sort=readable`), and the Read tab never takes it.
4. **Read next** is on every To Read Book that has a chosen Book language and a
   current analysis. One action starts a reading or, when another Book is
   current, switches to this one and leaves the former Book in To Read. It
   takes no confirmation and freezes nothing. It is refused, with its reason,
   when the Book is not To Read, not analysed or has no Book language, and a
   Book that is already current says so. **End** ends the Current reading
   without a completion and leaves the Book in To Read. **Finish** appends a
   Reading completion, clears the current role and the To Read disposition, and
   changes no vocabulary. A Book's status turning Finished on a KOReader Device
   records the same completion for its linked Book, so finishing never has to be
   recorded twice. None of the three takes a confirmation token. Reading never
   ends from inactivity.
5. Reading shows each Book in exactly one visible workflow bucket. In
   precedence order, that is **Currently reading**, **To Read**, then **Read**
   when completion history exists. A Book with reading history appears in Read
   without changing its persisted disposition or completion provenance. A
   finished Book is not To Read underneath and projects as Read through its
   history. **Read again** moves a Read Book to To Read without starting it or
   erasing history. A **Previously read** assertion is an idempotent
   assertion-time fact. From the Catalog, **I've read this** creates or
   restores the Book as Read; Reading offers **Mark as previously read** only
   on an unstarted To Read Book and moves that Book to Read. Finishing claims
   no mastery and has no vocabulary effect.
6. A Book that needs action shows a **status line** on its entry: a failed
   acquisition or preparation, a failed or out-of-date analysis, an Analysis
   update or a main-text selection update available, or a missing Book
   language. A **needs action** filter (`?needs=…`) lists only those Books; a
   Book with nothing to do has no status line.
7. Every Book in Reading has a **Book detail page** at `/books/{id}`. It hosts
   the Book's analysis actions (retry, Analysis update and Source structure
   update), shows its Book language, holds its **Reading position** section
   (below), shows its **Reading time** when the KOReader plugin has sent Page
   visits for its linked documents (the sum of their durations as hours and
   minutes, also for a Previously read Book, nothing when there are none; see
   [Devices](devices.md)) with the Book's **Reading days** (below), and lists the Book's words in a read-only list of the Book's words by Study state
   ([Vocabulary Browse and Concordance](vocabulary-browse-and-concordance.md)).
   `/reading?reading={bookID}`, an address of the retired working desk, goes to
   that Book's detail page, and the former `/library` address redirects to Reading.
8. **Remove from Reading** is the opposite of Add: it ends membership without
   erasing the Book, its evidence or history, and the Current reading is
   refused with a reason. It never costs Study progress. Read history is
   append-only.

The current product and architecture decisions are [ADR
0078](../adr/0078-book-dispositions-and-current-reading.md) as amended by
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

## Reading position

A Book in Reading has a **Reading position**: the learner's latest known place
in it, a fraction of the whole Book. Each entry is a **Position report**, and
the Reading position is the latest report by recorded time, with insertion order
breaking a tie. A Book with no report shows **No position yet**, which is not
0%. Terms are defined in [`CONTEXT.md`](../../CONTEXT.md).

- **Entry.** On Book detail, any Book in Reading can take a position by page
  and page count ("page 120 of 340") or by percentage, whatever its
  disposition, analysis or Book language. The page count is at least 1 and the
  page is from 0 to the page count; the fraction is `page / count`, cut off
  (not rounded) at six decimals so it never rounds up a whole percent. The
  percentage is from 0 to 100 with at most one decimal place. When both a page
  and a percentage are given, the page wins. Entry is a CSRF-protected
  `POST /library/books/{id}/position` that redirects back to Book detail with a
  message. A refusal (nothing entered, a page without a page count, a page or
  page count that is not a whole number, a page count below 1 or beyond nine
  digits, a page below 0 or
  past the page count, a percentage that is not a number or outside 0 to 100)
  redirects with its reason and keeps the input in the form.
- **Current reading.** The Current reading hero at the top of Reading shows the
  full position (or **No position yet**) and the same compact form, with the
  same fields and prefilled page count. It posts to the same route without a
  return target, so a success message or a refusal reason, with the input kept,
  comes back on Reading. Entering a position there changes neither the role
  nor the disposition.
- **Device position.** KOReader's progress sync (see
  [`devices.md`](devices.md)) also reports a place. A push for a Document digest
  linked to the Book is recorded as a Position report with the source progress
  sync, at the time of the push, carrying the Device that pushed it. It joins
  the manual entries on the same rule: the latest report wins, so a later push
  replaces an earlier manual entry and a later manual entry replaces a push.
  Book detail shows a device position as the percentage, "from <Device>, <age>"
  with the age in a `<time>` element, and no **Undo last entry**: the learner
  cannot remove a device report, and **Undo** is offered only when the latest
  report is manual. A device report's fraction is KOReader's percentage rounded to six decimals
  (a manual entry is cut off instead), and it keeps KOReader's progress string.
  A device report never supplies the remembered page count.
  Nothing here changes disposition, the Current reading or Reading history.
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
  layout, not a place in the analysed text). **Undo last entry** is never
  offered for it. A digest linked to no Book gets no report. Unlinking a
  confirmed link deletes the Book's statistics reports of that digest with its
  device reports, and the Reading position falls back to the latest remaining
  report; linking the digest again creates them again.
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
  still anchors. A unit titled only by its manifest ID reads "section N of M",
  N being its place among the analysis's units in reading order and M their
  number. A manual report, a report for another file than the analysed one, a
  Book with text but no analysis and a position outside the text add nothing.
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
    with no text at all gives way to its parent. The `html` and `body` elements
    alone are no place: the start of the body is the chapter's first sentence,
    which the position is not known to be in.
  - **unit**: nothing of the path below the body is in the file (the body
    alone, a paragraph past the last, a wrong omitted index). Only the chapter
    shows, so a sentence from somewhere else is never quoted.

  The quote is made against the Book's current analysis. A chapter left out of
  Study (it has no sentences), an extraction contract the locator cannot
  reproduce, a path whose spine item is no unit, or an anchor from an earlier
  analysis, keeps only the chapter
  line. The anchor belongs to its report: thinning, unlinking and a statistics
  replacement delete the report and the anchor with it. Anchoring twice changes
  nothing, and an existing anchor is not rewritten: its precision improves
  only when its report is anchored again (a new analysis, or a new report). The
  quote changes no Study state, disposition, Current reading
  or Reading history, and the Current reading never shows it.
- **Needs the Book's text.** A Book with no text at all, as a Previously read
  Book added by its title alone, has nothing to find a chapter in. When such a
  Previously read Book's latest report is a device report, Book detail says
  "Needs the Book's text: add it to To Read" under the position, which tells
  the learner how to get chapter positions. The hint shows for no other reason
  a chapter is missing (another file, no analysis yet, a manual report, a
  position outside the text), is only a note with no link, and changes no
  disposition, Current reading, Reading history or Study.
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
  linked automatically or by the learner, and the last push. Removing a Book
  from Reading keeps its links and reports, and a later push still reaches it.
- **Remembered page count.** The form offers the page count of the Book's latest
  manual report that has one, which is not necessarily the latest report, so
  after a percentage entry the earlier count is still offered. The learner can
  change it, and the changed count is what is remembered next. A Book not in
  Reading, or another learner's, is not found. The time recorded is when the
  learner entered it; there is no backdating.
- **List entries.** Reading shows the position on each To Read and Read entry
  as a whole percentage ("35% read"), loaded in the same query as the Book.
  A Book with no position shows nothing, never 0%. Removing a Book from Reading
  keeps its reports, so the percentage returns when it is added back.
- **Display.** The percentage is whole and rounded down, so 99.6% never reads as
  100%. A report entered by page reads "35% · page 120 of 340 · entered
  November 28, 2026 · entered by you"; a percentage entry shows no page. The
  section shows the date entered (a `<time>` element, the same date
  format as "Reading since") and "entered by you". A lower entry than before is
  allowed and becomes the position.
- **A signal only.** Recording a position never finishes, starts or ends a
  reading and never changes a disposition or the Current reading, and 100% does
  not finish a Book. Finish, End, Read next, Read again and Remove leave the
  reports unchanged; reports belong to the Book, so they return if it is added
  back.
- **Undo last entry.** A learner who mistyped withdraws the latest report with
  **Undo last entry** on Book detail, a CSRF-protected
  `POST /library/books/{id}/position/withdraw` with no confirmation. It deletes
  that report, so the previous one becomes the Reading position again, or **No
  position yet** if there was none. Only the latest report, and only when it was
  entered by hand, can be withdrawn; the button shows only then, and a refused
  undo says why. No other report is ever removed.
- **Stored per Book**, owner-scoped, never per language or per reading, and
  every report is kept except the latest manual one, which Undo last entry can
  withdraw, and a statistics report, which only a later batch of its Reading
  day replaces.

## Lookups resolve to a word in the Book's text

A **Lookup** (see [`devices.md`](devices.md)) is the raw strings KOReader sent:
the word the dictionary was asked for, the selected text and 15 words of
context either side. KOReader's word is not a lemma, so Mouseion ties each
Lookup of a linked, analysed Book to the **Annotation occurrence** the learner
selected, and shows that occurrence's effective vocabulary identity. This is
display only: it never changes Study, Boost, an order or a disposition.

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
- **Why a Lookup stays unresolved.** Each unresolved Lookup records a reason:
  **no link** (its document is linked to no Book), **no text** (the Book has
  no acquired text, as a Previously read Book added by its title alone),
  **no analysis** (it has text but no current completed analysis), **not
  found** or **ambiguous**. A Lookup that waited for text reads as waiting for
  the analysis as soon as the Book has its text, without a new resolution.
- **The word shown.** The occurrence's effective vocabulary identity is read
  whenever the Lookups are listed, never stored, so a confirmed correction to
  the lemma changes the word shown and an excluded occurrence shows **no
  word**. A proper noun, a particle, a function word (ADR 0140) or a
  speaker label of the snapshot's recorded structure is such an occurrence: it
  is listed, resolved to its sentence, but is no word and is not counted. An
  imported classical word shows its citation headword, as the word list does.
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
only: it never changes Study, Boost, an order or a disposition. It only lets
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
- The Book detail word list keeps its dependency states distinct and never
  turns one into a successful zero: a Book with no completed analysis lists no
  words and points to its analysis actions; **Updating vocabulary counts** and
  **Vocabulary counts unavailable** (bounded retries exhausted) both offer a
  plain **Refresh status** link that only re-checks and never requeues work or
  reruns analysis; a no-match prefix is retained with **Clear prefix**.
- Compact and desktop layouts retain Book identity, status, and primary actions
  without page-level horizontal scrolling. Reduced-motion preferences are
  respected.

## Acceptance coverage

Playwright browser smoke covers the catalog-to-My-Books path, disposition
controls, Read next, Finish and End, Read history and rereading, the Book detail
page, language-change recovery, recovery states, keyboard/focus semantics, and
compact/desktop layouts. PostgreSQL integration tests cover disposition and
completion/history provenance. See
[`../design/screen-inventory.md`](../design/screen-inventory.md) for current
screen responsibilities and [`../../e2e/README.md`](../../e2e/README.md) for
running browser acceptance.
