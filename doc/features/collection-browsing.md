# Reading Collection Browsing

Status: Implemented, including the Reading row list and Book state groups · Date: 2026-09-02 · Updated: 2026-12-04

## Motivation

Reading is the learner's broad bibliographic collection, not a queue or a
readiness ranking. As pushes from Calibre increase its size, finding a title,
author, edition, or language needs more than an unsorted list. The canonical
information architecture already promises a searchable bibliographic
collection; this feature makes that promise concrete.

## Goal

Let learners find and open a Book in a large local Reading collection through
text search and a Reading status layout across every study language, while
keeping bibliographic identity and learner intention ahead of analysis
evidence. Reading is one page at `/reading`; `?language=` narrows its book
sections and their counts (ADR 0155).

## Scope

This feature applies to Reading at `/reading`. It defines collection controls,
collection hierarchy, progressive enhancement, and accessibility. The retired
per-language Reading addresses redirect there. Reading is the sole browse
surface for Books; the Catalog at `/catalogs` separately browses the Classical
catalog. There is no live catalog browse or search surface.

## Row presentation

[Book Covers](book-covers.md) defines the presentation of the listed results:
one row per Book with its cover thumbnail, title and author always visible, its
Reading status as a Status pill, and a More actions menu. The Current reading
opens the page as a hero above the rows. Reading owns current evidence and
current-reading presentation.

## Requirements

### Language filter and scope

- Reading presents every study language's Books, with a language filter (All,
  then one option per language with a Book) that narrows the book sections and
  their counts. The Needs your attention block and the Updates notice stay
  cross-language.
- Reading holds only chosen Books: every Book is Started, On hold, To Read or
  Read. Books without a chosen language are not listed; one with reading history
  keeps its membership. See
  [Upgrading existing accounts](#upgrading-existing-accounts).
- The language filter is a finding aid carried in the address and the filter
  control; a row names its own language only when the Started Books span two or
  more languages.

### Collection search

- One text search filters the Reading collection. It is a local query and
  depends on no upstream service.
- Search combines predictably with the language filter, the status filter and
  the sort, and keeps each in the address (`q`, `language`, `filter`, `sort`).
- The page lists every Book of the collection; it has no paging.
- Empty-collection, search-empty, and no-language-results states remain distinct
  and offer an appropriate way to clear the search, revise a query, or find a
  Book in the Catalog at `/catalogs`.

### Collection hierarchy and book selection

- Items lead with the Book cover thumbnail, followed by the full title and
  author; a row names its language when the Started Books span two or more
  languages.
- Below the Current reading hero, the page shows "Needs your attention" (every
  Book whose Book state group needs action, each with its one main action), calm
  notices of Unavailable Books and Updates, and then the sections
  **Preparing**, **Started**, **On hold**, **To Read** and **Read** (a section
  with no Books is omitted). A Book appears in exactly one place: a Book that
  needs action is listed only in the attention block, and an Unavailable Book
  stays in its section. The Inbox and needs-language states and the separate
  Read-history filter are retired.
- A segmented status filter shows **All**, **Needs action** and **Preparing**
  with their counts, counted within the active language filter. It is a set of
  links that keep the choice in the address. Search does not narrow the counts,
  the attention block, the Unavailable notice or the Updates notice.
- The Unavailable notice names every Unavailable Book in the active language
  (a language this server cannot analyse, a refused Classical source, the legacy
  Classical catalog-unavailable state) and says why each cannot be prepared. It
  follows the language filter; Unavailable Books never count as Needs action.
- To Read is in title order; the optional **Most readable first** sort orders it
  by Mature coverage and is kept in the address. Every other section is in title
  order.
- The Reading status (Started, On hold, To Read, Read) is the relationship
  signal and appears as a Status pill. Evidence and current-reading state never
  turn the collection into a metric-led dashboard.
- Missing author or edition/year is stated or omitted without inventing
  metadata.
- Choosing a Book opens its detail page at `/books/{bookID}`; every row links its
  title there. Incomplete Books remain operable from their rows through their
  recovery action and the More actions menu.
- The list does not expose batch-select-then-analyze behavior.

### Removing from Reading

- **Remove from Reading** is the opposite of Catalog Add and belongs to every
  Book's More actions. It ends Reading membership and changes nothing else:
  Book identity, analysis, corrections, exclusions, completions and Study
  material all remain.
- The Current reading can be removed too: it ends membership like any other
  Book, and the Started Book with the latest qualifying Reading day becomes
  current; while no Started Book qualifies, the most recently read Started Book
  stands in.
- The Catalog offers **Add** for a Classical entry whose Book left Reading.
  Adding it again restores the same Book with its evidence. A pushed Book is
  restored by pushing it again from Calibre.
- *Proposed in [ADR 0167](../adr/0167-a-book-is-never-removed-from-reading.md),
  not yet built:* Remove from Reading retires and a Book, once it exists, stays
  in Reading for good. KOReader's Book status decides its section: an abandoned
  Book is On hold, an unopened one stays To Read.

### Classical works

- A classical Book is an ordinary row with its own actions. The row identifies
  the Book by its Work title, Edition label, Work position such as "Histories,
  Book 1" and "Book 1 of 9" for a leftover per-book Book (a whole Work has no
  position), Greek title, and Classical catalog provenance.
- Two Editions of one Work are two rows, told apart by their Edition labels.
- A leftover Book on a withdrawn per-book definition stays an ordinary row. The
  learner removes it with **Remove from Reading**, one Book at a time.
  *Proposed in [ADR 0167](../adr/0167-a-book-is-never-removed-from-reading.md):*
  it stays in Reading like every other Book; none exists in production.
- Each Book carries the ordinary per-Book Analysis update notice, the current
  Reading's Book included.
- Search matches title, author, English title, or Greek title ignoring accents.
  A trailing number is ordinary search text, not a Book number. Greek title
  matching uses the Go search key, never SQL `lower()`.

### Progressive enhancement and accessibility

- The baseline is a complete server-rendered page using native links, forms,
  headings, and lists.
- HTMX may update the results region and counts without replacing the
  browser's usable URL or making JavaScript mandatory.
- The filter and sort expose their selected state in text and native semantics
  (`aria-current`); color and pill shape are not the only indication.
- Dynamic result updates use one scoped live region, preserve or deliberately
  restore focus, and do not announce every row.
- Keyboard order follows the attention block, filter, search, and results. Every
  Book is reachable without pointer gestures.
- Narrow layouts preserve title, author, edition/year, and the book link without
  page-level horizontal scrolling. Long titles and names wrap rather than being
  truncated into ambiguity.

## States

| State | Required presentation | Primary action |
|---|---|---|
| Empty collection | Explain Reading and lead to the Catalog. | Browse the Catalog |
| Collection available | Show the hero, the attention block, the language and status filters, search and the status sections for every language or the filtered one. | Open a Book from its title; More actions offer Mark as previously read (unstarted To Read) or Remove from Reading |
| Cover unavailable or pending | Keep the title and author visible beside a truthful placeholder. | The same actions as with a cover |
| Search empty | Retain the query and language filter and state that the local collection has no match. | Revise or clear search |
| Filter empty | Name the empty filter ("No books need action", "No Books … are being prepared"). | Show all books |
| Enhancement failed | Keep or restore the ordinary server-rendered form/link path. | Submit normally |

## Upgrading existing accounts

Reading holds only chosen Books. The one-time Inbox backfill and the stored
dispositions it maintained are retired (ADR 0117, ADR 0153); no operator
command remains. A Book's placement comes from its Reading events, so an
older account keeps its completions and its Books as ordinary Reading
members.

## Non-goals

- Live catalog search, discovery, or upstream pagination.
- A per-language Reading page or an address-carried active language; the
  language filter's All is the cross-language view.
- Batch selection or batch analysis.
- A default readiness ranking, recommendation, or “best next book.”
- Changing Book identity, evidence, current reading, or reading history
  contracts.
- Requiring JavaScript, drag interactions, or a spatial collection canvas.

## Acceptance criteria

- Search and the language filter narrow the book sections and their counts; the
  Needs your attention block and the Updates notice stay cross-language.
- Reading lists the Books in the sections Preparing, Started, On hold, To Read and
  Read, with Books that need action in the attention block only. The old
  `disposition` and read-history parameters are accepted and ignored, so an old
  bookmark still opens Reading.
- Query, language, status filter and sort combinations preserve their state in
  navigable URLs.
- Search covers the local collection and performs no upstream request.
- Every row links its title to the Book's detail page.
- Empty, no-match and filter-empty states are distinct.
- Remove on any Book in Reading, the Current reading included, ends membership
  only, and the Catalog then offers Add again.
- Add restores the same Book after Remove.
- The full workflow is keyboard-operable and usable without JavaScript; HTMX
  enhancement preserves focus, announcements, and URL meaning.
- Narrow and long-content cases retain bibliographic identity and usable actions.
