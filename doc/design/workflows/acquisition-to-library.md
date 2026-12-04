# Acquisition to Reading workflow

Status: **Canonical shipped learner-facing workflow.** A Book's EPUB arrives by
**Calibre push** (or, for a Classical Work, from the built-in Classical
catalog), and a pushed or added Book enters Reading as To Read and is prepared
with ensure-once semantics. OPDS catalog connections and catalog sync are
retired ([ADR 0147](../../adr/0147-retire-opds-catalog-connections.md)); the
[catalog sync workflow](catalog-sync.md) is a stub. Reading behavior is defined
by [`../../features/reading-workflow.md`](../../features/reading-workflow.md).

## Goal

Help a learner move a Book from Calibre to trustworthy current evidence in
Reading, where it is read on a Device.

The product behavior is defined primarily by:

- [Calibre push](../../features/calibre-push.md)
- [Reading workflow](../../features/reading-workflow.md)
- [Devices](../../features/devices.md)
- [Language Support](../../features/language-support.md)
- [ADR 0049: Reading intent triggers analysis](../../adr/0049-reading-intent-triggers-analysis.md)
- [ADR 0054: Retire the standalone analysis action](../../adr/0054-retire-standalone-analysis-action.md)
- [ADR 0144: Push from Calibre](../../adr/0144-push-from-calibre-and-serve-a-reading-feed.md)

## Entry and destination decision

**Calibre plugin** on `/devices` (reached from the account menu's Devices & sync)
is where a learner gives a Calibre library its credential and downloads the
Mouseion plugin. The **Catalog** at `/catalogs` browses the Classical catalog
and points to those settings when it has nothing else to show. Reading is the
sole browse surface for the learner's Books.

## Primary path

```text
Calibre library credential on /devices
    -> Push books from Calibre (To Read)
    -> Browse Reading locally
    -> Import the pushed Library file and ensure whole-book analysis
    -> Inspect Book evidence on the Book detail page
    -> Read on a Device (KOReader)
```

A Classical Work is added from the Catalog instead: Add creates or restores the
Book as To Read and prepares it from the pinned source.

### 1. Push from Calibre

**Learner question:** How do my books get into Mouseion?

The learner adds a Calibre library on `/devices`, copies its username, password
and address once into the plugin, and sends books. A push creates or restores
the Book, keeps the EPUB as the Book's Library file and queues preparation.
Re-pushing the same file changes nothing; a new file for a prepared Book is
imported again and re-analyzed.

### 2. Browse Reading and choose a Book

**Learner question:** Which of my books should I read next?

Reading owns the browse, search and filter across every study language at
`/reading`; `?language=` narrows its book sections and their counts, its retired
per-language addresses redirect there, and there is no per-language page left
(ADR 0155). A Book appears in exactly one section (Started, On hold, To Read or
Read), and reading completion is retained as independent history. A learner can
remove a Book from Reading while retaining its content, analysis, provenance,
and history.

### 3. Express reading intent

A Calibre push or Catalog **Add** prepares a Book: the pushed Library file is
imported and whole-book analysis is ensured once. Re-adding a removed Book
reuses current completed or in-flight work. Changed EPUB content creates a new
current revision, but there is no background watcher: the learner pushes again,
or expresses intent again, to refresh evidence.

A Book that was added from a retired catalog entry and never pushed has no file
to prepare from. Preparing it makes no network request and records a failure
that asks the learner to push the Book from Calibre.

### 4. Read

Reading happens in KOReader; there is no in-app reader. A Book that has a
Library file is listed in the Reading feed, and its Book detail page says it is
read in KOReader. While its file is still being acquired the page says it is
not available for e-readers yet. Reading status, position and time come back
from the Device ([Devices](../../features/devices.md)).

## State model

Every Book is in one Book state group (`CONTEXT.md`); Books that need action
are listed in **Needs your attention** above the list.

| State | Required presentation | Primary action |
|---|---|---|
| No Books yet | Explain that books arrive from Calibre and point to the Calibre plugin on Devices. | Add a Calibre library |
| Never-pushed Book | Name the missing push; no Retry. | How to push again, or Remove |
| Library file missing | Say the server no longer holds the pushed file. | Retry, or push again |
| Queued or running | Say how long it has been queued or running; no duplicate action. | Start now, only when no job exists |
| Taking longer than usual | Say so; the job timeout ends a hung job. | None |
| Analysis complete | Show current evidence and coverage. | Read on a Device |
| Update available | Name the Analysis update, main-text update or out-of-date analysis in one calm notice. | Re-analyse or review |
| Failed or stopped | Keep the Book and its membership; mark evidence unavailable. | Retry, Restart or Start again |
| Reading request failed | Enhanced HTTP failures stay inside the results region with a retry; full-page requests show a coherent error and retry. | Retry the current request |
| Reading enhancement unavailable | Keep current results and URL, announce the failure separately, and offer retry without taking focus. | Retry the attempted request |

## Navigation and responsive rules

- Destination navigation is exactly Reading, Study, Corpus, and Catalog. Devices
  & sync, Activity and Reported words are in the account menu. The legacy
  `GET /connections` and `GET /catalogs/sources` routes redirect to
  the Calibre plugin card at `/devices#calibre-plugin`.
- On narrow screens, the four destinations become a bottom tab bar and Book
  identity precedes the preparation and refresh actions, which remain reachable
  without horizontal page scrolling.
- HTMX enhances real links and forms. A failed or unavailable enhancement must
  not turn the Reading list into an unusable raw fragment response.
- Dynamic preparation updates use scoped live regions and do not move focus on
  every update. The header's activity pill and the bottom-left ready notice
  refresh on their own while work runs.
