# Acquisition to My Books workflow

Status: **Canonical shipped learner-facing workflow.** A Book's EPUB arrives by
**Calibre push** (or, for a Classical Reading unit, from the built-in Classical
catalog), and moving a Book to To Read prepares it with ensure-once semantics.
OPDS catalog connections and catalog sync are retired
([ADR 0147](../../adr/0147-retire-opds-catalog-connections.md)); the
[catalog sync workflow](catalog-sync.md) is a stub. Current Reading behavior is
defined by [`../../features/reading-workflow.md`](../../features/reading-workflow.md);
Journey terminology below is historical. The historical **Add to library** label
may remain in compatibility artifacts.

## Goal

Help a learner move a Book to trustworthy current evidence by expressing reading
intent through the To Read disposition.

The product behavior is defined primarily by:

- [Calibre push](../../features/calibre-push.md)
- [Explicit Scoped-Analysis Workflow](../../archive/features/explicit-scoped-analysis-workflow.md)
- [Language Support](../../features/language-support.md)
- [ADR 0035: My Books membership and source provenance](../../adr/0035-my-books-membership-and-source-provenance.md)
- [ADR 0049: Reading intent triggers analysis](../../adr/0049-reading-intent-triggers-analysis.md)
- [ADR 0054: Retire the standalone analysis action](../../adr/0054-retire-standalone-analysis-action.md)
- [ADR 0144: Push from Calibre](../../adr/0144-push-from-calibre-and-serve-a-reading-feed.md)

## Entry and destination decision

**Calibre library settings** on `/devices` is where a learner gives a Calibre
library its credential and downloads the Mouseion plugin. The **Catalog** at
`/catalogs` browses the Classical catalog and points to those settings when it
has nothing else to show. My Books is the sole browse surface for Books.

## Primary path

```text
Calibre library credential on /devices
    -> Push books from Calibre (To Read, or Read when sent as read)
    -> Browse My Books locally
    -> Import the pushed Library file and ensure whole-book analysis
    -> Inspect Book evidence
```

A Classical Reading unit is added from the Catalog instead: Add creates or
restores the Book as To Read and prepares it from the pinned source.

### 1. Push from Calibre

**Learner question:** How do my books get into Mouseion?

The learner adds a Calibre library on `/devices`, copies its username, password
and address once into the plugin, and sends books. A push creates or restores
the Book, keeps the EPUB as the Book's Library file and queues preparation.
Re-pushing the same file changes nothing; a new file for a prepared Book is
imported again and re-analyzed.

### 2. Browse My Books and choose a Book

**Learner question:** Which of my books should I read next?

My Books owns the active-language-scoped browse, search, and paging; there is no
"All languages" default ([ADR 0050](../../adr/0050-active-study-language.md)).
The **To Read** and **Read** tabs organize chosen Books, with reading completion
retained as independent history. A learner can remove a Book from My Books
while retaining its content, analysis, provenance, and history.

### 3. Express reading intent

Moving a Book to To Read (or **Read again**) prepares it: the pushed Library file
is imported and whole-book analysis is ensured once. Re-adding a removed Book
reuses current completed or in-flight work; reordering has no analysis side
effect. Changed EPUB content creates a new current revision, but there is no
background watcher: the learner pushes again, or expresses intent again, to
refresh evidence.

A Book that was added from a retired catalog entry and never pushed has no file
to prepare from. Preparing it makes no network request and records a failure
that asks the learner to push the Book from Calibre.

## State model

| State | Required presentation | Primary action |
|---|---|---|
| No Calibre library yet | Explain that books arrive from Calibre and point to Calibre library settings. | Add a Calibre library |
| Never-pushed Book | Name the missing push; no Retry. | Push the Book from Calibre |
| Library file missing | Say the server no longer holds the pushed file. | Retry, or push again |
| Preparing or analyzing | Disable duplicate submission and announce durable progress. | View status |
| Analysis complete | Show current evidence and the optional deck action. | Inspect analysis or prepare deck |
| Stale current content | Explain that existing evidence is for an older revision. | Re-analyze from Reading |
| Unavailable preparation | Preserve the Book and its membership; mark evidence unavailable. | Retry, or push again |
| My Books request failed | Enhanced HTTP failures stay inside the results region with a retry; full-page requests show a coherent error and retry. | Retry the current request |
| My Books enhancement unavailable | Keep current results and URL, announce the failure separately, and offer retry without taking focus. | Retry the attempted request |

## Navigation and responsive rules

- Destination navigation is exactly Reading, Study, Corpus, and Catalog. The
  legacy `GET /connections` and `GET /catalogs/sources` routes permanently
  redirect to Calibre library settings at `/devices#calibre-plugin`.
- On narrow screens, Book identity precedes the preparation and refresh
  actions, which remain reachable without horizontal page scrolling.
- HTMX enhances real links and forms. A failed or unavailable enhancement must
  not turn the My Books item into an unusable raw fragment response.
- Dynamic preparation updates use scoped live regions and do not move focus on
  every update.
