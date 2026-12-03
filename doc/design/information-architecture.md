# Information architecture

> **Study cutover.** [ADR 0136](../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md) merged the earlier Reading page into Reading (formerly My Books), moved Book-scoped vocabulary Browse to the Book detail page (`/books/{id}`), retired the Prepared deck and Known vocabulary, and made [Study](../features/study.md) the only vocabulary workflow. The shell's destinations are Reading, Study, Corpus and Catalog, with Study at `/{language}/study`. Where this document names a working desk, a prepared deck or Known vocabulary, read it as the retired design; the current contract is in the [Reading workflow](../features/reading-workflow.md).

Status: **Canonical shipped route and navigation contract, with an explicitly
marked accepted Corpus target below.** The Reading
workflow is implemented without Journey ordering, sequential forecasts, or
Primary Goal. ADR 0074 assigns deck work to the focused preparation task. ADR
0072 remains historical context for retired snapshot/forecast behavior. This document follows
the one-current-analysis contract in
[ADR 0040](../adr/0040-one-current-analysis-per-book.md) and the
reading-intent analysis trigger in
[ADR 0049](../adr/0049-reading-intent-triggers-analysis.md), with the
standalone learner action retired by [ADR 0054](../adr/0054-retire-standalone-analysis-action.md).
Language is the
app's organizing context: [ADR 0131](../adr/0131-the-url-carries-the-study-language.md)
carries the study language in the address of every language-dependent surface
(superseding the stored mode of [ADR 0050](../adr/0050-active-study-language.md)). Current reading
is scoped by study language, and catalog maintenance is a fourth
principal destination per
[ADR 0058](../adr/0058-catalog-maintenance-principal-destination.md). ADRs
continue to own persistence and historical decision details.

Mouseion is organized around literature the learner cares about and the next
reading decision. It foregrounds books, bibliographic identity, learner
intention, and independent reading history rather than backend jobs,
preparation mechanics, or a generic dashboard.

## Learner goals

The product supports these top-level goals:

1. keep a broad personal collection of books Mouseion knows about;
2. work in one active study language at a time;
3. mark a To Read Book as previously read and remove a Book from Reading;
4. see the one Current reading for the active language, which follows Device reading;
5. review current evidence bands for To Read Books without a suggested order;
6. finish a Book from a Device and retain its Read history independently from its bucket;
7. understand derived study languages and investigate vocabulary;
8. (retired, ADR 0147) maintain learner-owned catalog connections; a learner's own books arrive by Calibre push.

**Accepted target (partially shipped):** on Reading, the current Book's
vocabulary Browse lists effective identities in the active language's Current
reading Book, ranked by occurrence count after excluding already accounted-for
vocabulary by default. Concordance remains cross-Book in Corpus; saved
selections and Custom decks are retired. See the
[Vocabulary feature specification](../features/vocabulary-browse-and-concordance.md)
and [Reading-owned Book vocabulary](../archive/features/reading-owned-book-vocabulary.md).

The recurring experience rhythm is:

```text
Catalog -> To Read -> Reading chooser -> Current reading
                              <- Read history <- Finish <-
```

This rhythm does not imply a required pipeline for every Book. Catalog browsing,
Add, Calibre push, analysis, current-reading selection, reading completion, and
prepared-deck artifact work remain distinct transitions. Choosing a Classical
entry (Add) or pushing a Book from Calibre expresses reading intent and prepares
the current EPUB as part of becoming To Read. Starting current reading freezes the vocabulary
snapshot; finishing accepts eligible identities into modeled Known vocabulary
and creates an independent completion record.

## Principal learner-facing model

### Reading

**Reading** is the broad collection of books Mouseion knows about for the
learner. It can include:

- acquired and metadata-only books;
- assessed and unassessed books;
- Books the learner chose, in To Read or Read;
- currently read and previously read books;
- completed books;
- books with stale, questionable, incomplete, or unavailable evidence.

Reading is a searchable bibliographic catalog, not a readiness ranking or a
list of obligations. Title, author, edition when relevant, and learner intent
precede analysis status. Processing state appears only to explain available
evidence or the next relevant action.

Reading is browsed within the active study language: browse, paging, and search
are scoped to it, and no "All languages" default exists. It lists one section per
bucket: **Started**, **On hold**, **To Read** and **Read**, with the Current
reading hero above them. A Book without a chosen
language is not listed in Reading. For a fresh account, its empty state leads to
`/catalogs`; Manage sources is retired. Reading holds only Books the learner
chose from the Catalog or pushed from Calibre.

### Reading

**Reading** at `/{language}/reading` owns the Current reading hero for the page's
study language and the Started, On hold, To Read and Read sections, each in
neutral title order. Coverage bands label current evidence and do not rank
candidates or predict outcomes. Reading shows no "Book N of M" line and nothing
points to a next Book. Reading state follows Device facts, so starting, setting
aside and finishing are Device Book statuses; a completion records history
without selecting the next Book.

There is at most one current Book per owner and study language. The Book's
bucket is worked out by the reading state projection and stays separate from
Read history. A Device's Reading status starts a Read Book again while earlier
completions keep their history. See the shipped
[Reading workflow](../features/reading-workflow.md). Journey ordering and
Primary Goal terminology in older ADRs is historical only.

## Supporting product objects

These objects remain important, but they do not define principal navigation:

- **Book** — owner-scoped learner-facing bibliographic identity and the center
  of Reading membership, reading, analysis, and current-reading relationships. It may
  exist without acquired content; ADR 0035 defines its identity and lifecycle.
- **Source snapshot** — immutable acquired EPUB content and extracted units;
  provenance rather than a destination. It is linked after acquisition and is
  never a metadata-only placeholder.
- **Reviewed scope** — immutable learner-confirmed source-unit selection. Scope
  review presents reliable top-level EPUB 3 TOC entries as an all-on checklist,
  or readable persisted units in flat spine order when projection is
  unreliable; TOC entries expand to existing unit IDs.
- **Analysis run** — asynchronous analysis run; queue and retry details are
  operational state.
- **Current analysis** — the one completed analysis whose evidence supports the
  Book anchor in Reading. Its immutable corpus and provenance remain
  backend facts.
- **Prepared deck** — APKG artifact from the Current reading's frozen Book
  vocabulary snapshot and exact analysis, prepared through the focused deck task
  (accepted target; historical pre-reading artifacts remain).
- **Reading vocabulary snapshot** — the immutable Book vocabulary candidate set
  frozen when current reading starts, with its selection and analysis provenance.
- **Reserved vocabulary** — the current-reading snapshot projected into selection
  state for that study language; it is not a separate study workflow.
- **Known vocabulary** — owner-scoped vocabulary accepted when a current
  reading is finished (ADR 0092 retired import).
- **Catalog connection** and **Catalog sync** — retired
  ([ADR 0147](../adr/0147-retire-opds-catalog-connections.md)): the app no
  longer creates, syncs or reads learner-owned OPDS connections, and their data
  is deleted. A learner's own books arrive by Calibre push
  ([ADR 0144](../adr/0144-push-from-calibre-and-serve-a-reading-feed.md)).
- **Study language** — a distinct normalized language tag of the owner's active
  chosen-language Books; it defines known-vocabulary language context and is
  derived rather than selected in Settings.
- **Active study language** — the study language of the per-language page in
  view, named by its address ([ADR 0131](../adr/0131-the-url-carries-the-study-language.md)).
  The **Last study language** is the one most recently viewed (or the language of
  a Book just opened from the Catalog); it only resolves addresses and links
  without a language.
- **Language lens** — historical terminology for the retired panel proposed by
  [ADR 0042](../adr/0042-derived-language-corpus-view.md). It is not a current
  object or learner-facing surface; [ADR 0057](../adr/0057-retire-language-view-panel.md)
  records the retirement.

A relationship graph, not a strict containment hierarchy, connects these
objects. Every Book in Reading is Started, On hold, To Read or Read. The Current
reading, the workflow bucket, and Read history are independent facts. Earlier
analysis runs remain addressable as operational audit records after vocabulary,
source, or scope changes; they are not parallel learner result surfaces.

## Primary navigation

The authenticated shell exposes four principal destinations:

- **Reading** — the canonical home for the Books the learner chose, with
  search, reading intent, and reading history;
- **Reading** — the current Book with its vocabulary Browse, or the To Read
  candidate chooser between Books. Older Reading Journey and Primary Goal terms
  are not used on active screens;
- **Corpus** — Concordance; the accepted target removes saved selection
  and Custom deck UI beneath this destination.
- **Catalog** — the built-in Classical catalog as an ordinary card section, with
  a pointer to Calibre library settings for the learner's own books.

Catalog shows only the built-in, read-only **Classical catalog**, as an ordinary
card section with a work page for each Work. It shows one kind of card (image,
title, author, one detail line, ownership, **Add** and **I've read this**) in a
grid ordered by title then author and paged 12 at a time; the image is a
**Title plate**. One search and one language filter cover it. The Classical
section appears when the filter is Ancient Greek or all languages; the old
Classical index and author-detail URLs permanently redirect to the Catalog
filtered to Ancient Greek. The Language filter is the Catalog's only language
control: it always offers Ancient Greek, and the shell language picker is not
shown on the Catalog. The language filter defaults to the Last study language, or
to all languages when the learner has none. When nothing is listed the Catalog
says so and points to **Calibre library settings** on `/devices`, where the
learner's own books come from.
Manage sources is retired; `/catalogs/sources` redirects to Calibre library
settings. The Catalog is not a fifth
destination. Reading remains the sole **bibliographic Book** browse surface;
the Catalog browses entries, and the Browse working desk on Reading lists
vocabulary identities, not Books or catalog entries. Marking a Book To Read
expresses the learner's reading intent and may trigger acquisition and analysis;
Add on a Classical card creates or restores its Book as To Read and starts
the same download and preparation. The upstream catalog browser is retired.

Analysis jobs, deck preparation, and historical artifact provenance are
supporting surfaces.
The **Study overview** at `/study` lists each study language with the reviews due
today (or Done), in language-name order, each a link to `/{language}/study`,
with a Study status control for each served language; Paused languages are
grouped last among the served ones, and a language Study does not serve is
last of all, marked "Study not available yet". Choosing a status is its only
write; the overview prepares nothing and does not change the Last study
language. The Study tab always
opens it, on every page, and is the one current destination on the overview, on
`/{language}/study` and on Study reports and remediation pages.

There is no Dashboard, Explore, Reading Horizon, or Learning destination in the
canonical learner-facing architecture.

The shell also carries a native **active study language** control after the four
destinations in document and keyboard order. Wide screens place it at the
trailing end; compact screens show it beside the wordmark, with the
destinations in the bottom tab bar (see Mobile navigation).
Changing it navigates to the same screen in the new language on language-scoped
screens and updates the stored mode elsewhere; it lists the derived study
languages plus any known-vocabulary-only language marked "no books", marks a
newly arrived study language "new", and never auto-switches on navigation or
sync.

There is no separate **Catalogues / Browse** sub-navigation. `/catalogs` is the
Catalog, and `/reading` is the
canonical local browse surface.

### Mobile navigation

Below 768px (`doc/design/redesign/designs/*Mobile.dc.html`) the four
destinations leave the header for a **bottom tab bar**, the same links in the
same order with an icon above each label. The header keeps the wordmark, the
study-language picker where the page has one, the activity pill (its icon and
count) and the account menu. Book (`/books/{id}`), Activity and Devices & sync
are **sub-pages**: on compact screens their header leads with a back link to
their logical parent in place of the wordmark, "Back to Reading" (the Book's
Reading search for its title, otherwise the Last study language's Reading).
The tab bar stays on sub-pages: Book marks Reading as current, as it does on
wide screens; Activity and Devices & sync, which the account menu reaches,
mark no destination. The Study session's focus layout has neither header nor
tab bar while a card shows. There is no fifth tab and no hamburger menu.

## Route and screen hierarchy

The hierarchy below records shipped conceptual and route ownership. It does not
replace the ADRs' detailed storage and compatibility decisions.

```text
Authentication
    sign in or first-account onboarding
    Devices & sync (from the account menu): add a Device, see its credential once, revoke a Device; download the Calibre plugin and follow its setup steps, add a Calibre library and see its credential once

Reading
    To Read and Read tabs
    move Books into or out of To Read

Reading (active study language)
    current Book, when present (hero)
    Started, On hold, To Read and Read sections, one ordinary entry per Book
    Book anchors for current evidence and recovery
        focused deck-preparation task
        exact-analysis compatibility redirect to the Book anchor
    current evidence only; no sequential forecast
    reading state follows Device facts

Catalog
    one search and one language filter over the Classical catalog
    Classical section (Ancient Greek or all languages): paged card grid, one
        card per Reading unit
    work page (`/catalogs/classical/works/{work-key}`)
    retired `/catalogs/classical` and author-detail URLs permanently redirect to
        `/catalogs?language=grc`
    In Reading (`/catalogs/books/{book-id}/in-my-books`)
    Calibre library settings (`/devices#calibre-plugin`) when nothing is listed

Study (active study language)
    Today: due cards, the day's New-word batch, Fluency
    Report on a revealed card: Wrong word or Unsuitable context
        Unsuitable context -> the reported card with Undo and Next
    Discard on an introduction or review card: leaves Study, Undo on the next card
        Restore from Discarded on the Corpus page, or from Book detail
    Reported words (`/{language}/study/reports`): open Wrong-word reports
        Review in Lemma review (opens the reported occurrence)
        Dismiss

Corpus (partially shipped)
    Concordance exact lookup and KWIC context (shipped landing slice)
    focused sentence study and grammar exploration (shipped)

Secondary history
    Activity: Book preparations grouped by Book (`/activity`)
    reading, preparation, and vocabulary-transition history
```

### Current route compatibility

The shipped application addresses Reading, Study, and Corpus under a
language prefix (`/de/reading`, `/de/study`, `/de/corpus`). The unprefixed
`/reading` and `/corpus` are compatibility redirects to the
prefixed form (the query's valid `?language=`, else the Last study language).
The unprefixed `/study` is the Study overview, not a redirect; it ignores
`?language=`.
`/` redirects to Reading. `/library` and `/{language}/library`, the former My Books
address, redirect to Reading and keep the query. `/journey` is a safe-GET compatibility alias to
`/reading`; obsolete mutation forms return `410 Gone` and do not mutate state. A
former `/journey/{bookID}` URL is a compatibility bookmark: after the same owner,
language, membership, and current-evidence checks, it redirects to the
corresponding Book anchor in Reading. The bookmark is Book-scoped: it redirects
under the Book's own language prefix (`/{book language}/reading`), whatever the
Last study language is (ADR 0131).
Historical artifacts remain supporting records.
The application does not present a duplicate Book-detail, analysis-result, queue,
campaign, or plan surface.

The authenticated shell therefore exposes exactly Reading, Study,
Corpus, and Catalog in the primary navigation (the top bar on wide screens,
the bottom tab bar on compact ones). **Activity** (`/activity`) is a
supporting surface, not a navigation destination: the account menu links it,
and the header's activity pill links it while Books are in preparation or need
attention. The former `/jobs` and `/jobs/{id}` addresses redirect to it, the
latter to its Book's card (`/activity?done=all#activity-book-<id>`, so an older finished Book is listed); the former job
page's polling fragment `/jobs/{id}/status` tells an open htmx poll to navigate
there (`HX-Redirect`). The account menu also holds **Devices & sync** (`/devices`),
**Reported words** (the active study language's reports) and **Log out**. Historical My Library, Learning,
queue, and learner-facing Campaign labels are not active navigation concepts;
compatibility aliases and operational terminology remain only where required by
existing routes, records, or infrastructure.

Existing nested analysis and artifact routes remain supporting routes. The
run-specific analysis route is a compatibility redirect rather than a separate
surface:

```text
/journey/{bookID} (compatibility bookmark to the Reading Book anchor)
/books/{id}/analyses/{analysis-run-id} (compatibility redirect)
/activity (the former /jobs and /jobs/{id} redirect here)
/deck-preparations/{id}/status
/deck-preparations/{id}/download
/catalogs
/connections and /catalogs/sources (compatibility redirects to `/devices#calibre-plugin`)
/settings (compatibility redirect to `/reading`)
/devices (Devices & sync in the account menu: add a Device, see its credential once, list Devices, revoke; Calibre libraries section: download the Calibre plugin and its setup steps, add a Calibre library, see its credential once, list Calibre libraries)
/corpus (Concordance)
```

Mutation, fragment, and JSON status endpoints support a parent screen; they are
not learner-facing destinations.

## Reading information hierarchy

The shipped [Book Covers](../features/book-covers.md) experience makes Reading
answer questions in this order:

1. What literature do I care about or want to find again?
2. Which Book is this, by cover, title, and author?
3. Is this Book To Read?
4. What can I do with this Book next?

The responsive collection grid lets a catalog-supplied cover lead visually while
keeping title and author visible beneath it. The language tag is carried by the
active-language heading, not repeated per item. Search remains scoped to the
active language; filtering and sorting support finding Books but do not turn
readiness into the default ranking. The cover is optional supporting metadata,
never the sole Book identity or an implicit mutation control.

Reading owns the Current reading hero, the bucket sections, current evidence, and
recovery actions. Reading communicates each Book's bucket and keeps its
explicit reading-state and removal actions. Books without a
reachable Reading anchor remain operable without a detail page. Exact analysis
history and provenance are operational facts available through Activity, not
sections on a generic learner-facing Book page. The grid remains moderately
dense and does not establish a generic large-card pattern.

The current Reading grid presents cover, title, author, bucket, and
explicit actions. Every Book is one ordinary row, classical or not: a classical
Book adds its Work title, Edition label, position and Classical catalog
provenance, and two Editions of one Work are two rows told apart by their
Edition labels. Each row carries the ordinary per-Book Analysis update notice;
there is no Work-level move, removal or update. Filters count Books.
Reading opens with the Current reading hero, with its coverage, then lists the
Started, On hold, To Read and Read sections; analysis evidence beyond coverage
bands lives on the Book detail page and Activity.

## Reading information hierarchy

Reading answers questions in this order:

1. Which Book am I reading now, if any?
2. Which Books might I read next?
3. What current coverage evidence is available for each candidate?
4. What current evidence does each Book have?

Current reading is visually distinct and book-led: a cover-led hero whose two
coverage figures are the one oversized-metric exception (`components.md`, Hero
figure). The sections list Books in neutral title order
with one ordinary entry per Book; incomplete evidence stays distinct in that
Book's margin, and each Book carries the ordinary per-Book Analysis update
notice. No learner order,
after-reading projection, forecast,
next-Book pointer, or recommendation is presented. Unassessed or otherwise
untrustworthy Books remain visible with an explicit evidence gap and no
fabricated coverage.

## Finishing a reading

Reading completion and Read history are independent of analysis and vocabulary.
A Book becomes Read from a Device's Finished Book status, or from a Previously
read assertion; the change records history and changes no vocabulary, and no
next Book starts automatically. Ending a reading is the Device's job: an On hold
status moves the Book aside, and a later Reading status starts it again. Remove
from Reading is separate and keeps the Book's evidence and history. See the
shipped [Reading workflow](../features/reading-workflow.md).

## Analysis continuity

The Reading page's Book anchor is the canonical presentation for a Book's
identity, current-reading state, current evidence, and recovery actions.
The run-specific route `/books/{book-id}/analyses/{analysis-run-id}` remains only
as a compatibility redirect to the anchor for reachable members and returns 404
otherwise, preserving valid deep links without rendering a second insight
surface. Internal threshold and top-unknown analysis data remain durable even
though their learner-facing presentation is retired.

Deck preparation is a separate focused task at
`/reading/books/{bookID}/deck/preparations/new`. It is bound to the exact current
analysis and returns to the originating Reading Book anchor; it does not replace
Book identity, start current reading, or mark vocabulary known.

Activity (`GET /activity`) is responsible for queued/running progress,
cancellation, retry, attempts, and failure recovery, grouped by Book under
Needs your attention, In progress and Done, with each Book's jobs behind
Technical details. Its actions are Reading's, through the same routes, and
return to Activity. When a Book's work completes while a page is open, the
header's ready notice links to the Book page. Activity is the operational
history surface for current and prior runs.

## Active study language, study languages, and Corpus ownership

Study languages are derived from the distinct normalized language tags of the
learner's active chosen-language Books. For a Book linked to a Catalog entry,
the entry supplies title, author and cover at each sync, while the Book keeps
the language its Add chose; there is no per-Book metadata refresh and no
separate Settings selection to maintain.

The **active study language** is the language named by the address of the page
in view (ADR 0131), drawn from that derived set — context, not configuration:
it chooses which study language the language-scoped surfaces (Reading browse
and search, Reading, Corpus) present, and never defines which languages are
studied. The **Last study language** is remembered only to resolve unprefixed
addresses and navigation links; it is set when a per-language page renders (or
a Book is opened from the Catalog), defaults deterministically (the sole study
language, else the language of the most recently activated chosen-language
Book), and resets lazily when it leaves the set. A shell-level switcher on
per-language pages navigates to the same kind of page in another language with
screen, filter, and return state reset. A newly arrived study
language appears passively in the picker (marked "new"); the Last study
language changes only when a prefixed page renders.

Corpus owns Concordance, scoped to the active language; known-vocabulary
import is retired (ADR 0092). Browse
lives on Reading for the current Book; it lists current, owner-specific effective
vocabulary evidence and distinguishes analysis coverage from an empty or filtered
inventory. It does not display Known-only identities without current occurrences.
Known-vocabulary-only languages stay selectable in the switcher as read-only
"no books" entries. Catalog metadata changes do not delete known-vocabulary
rows, books, analyses, decks, or artifact provenance. Reading and Book Prepared
deck behavior remains independent of Browse.

### Accepted Corpus target (partially shipped)

The [Vocabulary feature specification](../features/vocabulary-browse-and-concordance.md)
and [ADR 0085](../adr/0085-reading-owned-book-vocabulary.md) define the
accepted target. Keep exactly the existing four primary destinations;
The Corpus page, at `/corpus`, currently holds **Concordance** (`/corpus/concordance`; the retired `/vocabulary` addresses redirect), with no peer-view navigation.
Browse is hosted on Reading
(`/reading`) as the working desk for the active study language's Current reading
Book. Browse covers effective
vocabulary identities in that Book, not the Book catalog or only its
prepared-deck candidates. Old Browse query state on `/corpus` is not
reinterpreted as lookup. Browse identity links
and exact surface/effective/analyzer lookup with paged KWIC context are shipped.
Applied multi-Book and grammar filters plus focused, morphology-first sentence
study are shipped. Saved Browse selection and Custom decks are shipped but are
retired by the accepted Reading-centered target. Concordance exposes sentence
context without altering analyzer evidence. Return paths among the Corpus
views and from focused sentence study preserve context. Reading's only Corpus surface is the
current Book's Browse; it adds no permanent Corpus navigation or new
study-state transition. Known import retains its existing
contract rather than merging with Browse inventory or presenting a Known-only
vocabulary list.

The hierarchy above describes both shipped and target behavior; present the
implemented Concordance lookup/KWIC, grammar exploration, and sentence-study
interactions as available, not the retired Custom-deck workflows. Reading
remains the only bibliographic browse surface.

<a id="contract-changes-requiring-planneradr-work"></a>

## Architecture decisions and target reconciliation

The following decisions record shipped architecture. Accepted ADRs remain
authoritative for persistence, historical records, and compatibility details.

Broader Reading membership is resolved by
[ADR 0035](../adr/0035-my-books-membership-and-source-provenance.md): an
owner-scoped bibliographic Book and its Reading membership are distinct from
immutable acquired source evidence. Choosing a Catalog entry creates Reading
membership; moving a Book to To Read acquires validated source evidence when
needed.

1. **Retired Journey ordering** is preserved in [ADR 0034](../adr/0034-reading-journey-identity-ordering.md)
   as historical architecture context. It is not the shipped Reading model.
2. **Retired Primary Goal and sequential forecast** are preserved in [ADR 0072](../adr/0072-goal-owned-vocabulary-and-journey-forecast.md).
   Current reading freezes its own vocabulary snapshot and completion history;
   no ordered Journey forecast is shown.
3. **Campaign queue retirement and historical artifacts** follow [ADR 0056](../adr/0056-retire-campaign-learner-surface.md):
   old campaign and deck records remain supporting provenance, not active plans.
4. **Generated vocabulary** remains immutable
   provenance, not a current selection exclusion or knowledge claim.
5. **Per-book analysis evidence** retains the individual threshold and unknown
   vocabulary contract; the Reading chooser uses current coverage bands only,
   grouping a Work's To Read Books into one entry rather than ranking them.
6. **Routes and terminology** are reconciled in the shipped shell and supporting
    surfaces: Reading, Study, Corpus, and Catalog are the active
    navigation destinations; `/known-vocab`
   is retired and returns 404 without a redirect. Campaign routes
   are not learner-facing webapp routes.
7. **One current analysis per Book** follows [ADR 0040](../adr/0040-one-current-analysis-per-book.md):
     Reading Book anchors are the current evidence surface for To Read members, prior
    runs remain operational audit records, and run-specific result URLs redirect
    to the applicable Book anchor.
8. **Catalog sync** is retired by
   [ADR 0147](../adr/0147-retire-opds-catalog-connections.md); its earlier
   contract ([ADR 0041](../adr/0041-catalog-sync-metadata-first.md)) is
   historical.
9. **Language view retirement** follows [ADR 0057](../adr/0057-retire-language-view-panel.md):
    the panel proposed by ADR 0042 has no current route or screen contract.
     Per-Book evidence remains on Reading Book anchors in the shipped cover
      experience; the Reading grid does not duplicate it.
     No replacement aggregate is implied.
10. **Derived study languages and Corpus** are resolved by
    [ADR 0043](../adr/0043-study-languages-derived-settings-removed.md):
    chosen-language Books define the language set, Corpus owns
    Concordance (ADR 0092 retired known-vocabulary import), and Settings is
    removed from primary navigation.
    Any future change to the derived-language source or Corpus's destination
    must return to this checkpoint.
11. **The study language** is carried by the address, per
    [ADR 0131](../adr/0131-the-url-carries-the-study-language.md): Reading,
    Study, and Corpus live under `/{language}/…`, and the Last study
    language only resolves unprefixed addresses and navigation links. There is
    no one-request language selector. The "All languages" pill and per-row
    language tags are removed; a shell-level native switcher navigates between languages;
    new languages arrive passively; Books without a chosen language are not
    listed in Reading.
12. **Historical per-language Journey and Goal** are recorded by
     [ADR 0051](../adr/0051-reading-journeys-and-goals-per-language.md). The
     shipped Reading state is independently scoped by owner and study language;
     it has no Journey order or Goal identity.

## Cross-linking rules

Every principal or nested screen makes clear:

1. which Book, Reading state, analysis, or setting is in context;
2. which facts are current and which are conditional;
3. the learner's available next decision and why it is available;
4. how to return to the parent context without reconstructing the route through
   global navigation.

Operational identifiers, attempt counts, and historical provenance remain
available where useful, but they must not displace book title, author, learner
intention, or the next meaningful choice. Classifier and recommendation data
are compatibility history, not current scope-review concepts.
