# Catalog sync to My Books workflow

Current reading intent uses the **To Read** disposition and is documented in
[`../../features/reading-workflow.md`](../../features/reading-workflow.md).
Journey-specific wording in this supporting workflow is historical.

Status: **Being retired (ADR 0147, #3011): connection setup, Manage sources and Sync now no longer exist in the app; the sections that describe them are removed with the sync worker.** Formerly the canonical learner-facing workflow. It is the automated,
metadata-first path to the local My Books collection. Product behavior is defined
by the metadata-first and non-destructive contract in
[ADR 0041](../../adr/0041-catalog-sync-metadata-first.md), with its language
scope reconciled by [ADR 0043](../../adr/0043-study-languages-derived-settings-removed.md),
and by the [Catalog Sync feature](../../features/catalog-sync.md).
Reading Journey's analysis consequence is defined by [ADR
0049](../../adr/0049-reading-intent-triggers-analysis.md), with the standalone
action retired by [ADR 0054](../../adr/0054-retire-standalone-analysis-action.md).

## Goal

Help a learner connect the Calibre-Web catalog they already curate, reconcile
its studyable bibliographic metadata into My Books, find a Book locally, and
express reading intent only when they are ready for acquisition and analysis.

## Learner questions

The workflow answers these questions in order:

1. Where should Mouseion look for my collection?
2. Has this connection ever synchronized, and what happened most recently?
3. Which Books were added or updated for non-English languages whose NLP
   pipelines are ready?
4. How can I find one Book in my local collection?
5. Does this Book have content, or must Mouseion acquire it first?
6. What scope do I want to analyze?

## Primary path

```text
My Books empty state
    -> Add learner-owned catalog connection
    -> Sync now (then periodic reconciliation)
    -> Browse/search the local My Books collection
    -> Add a metadata-only Book to Reading Journey
    -> Lazily acquire validated EPUB content and ensure whole-book analysis
    -> Inspect Book or Journey evidence
```

### 1. Connect

The fresh My Books state explains that a catalog connection lets Mouseion add
ready-language bibliographic entries before content is needed. Its primary
action enters `/catalogs` through the **Catalogs** destination.

The connection remains learner-owned. The form identifies its name, URL,
username, and optional password; the saved secret is encrypted at rest and is
not displayed on edit. Deleting the connection removes future access and sync
configuration only. It never deletes My Books membership, content, analyses,
decks, or vocabulary.

### 2. Synchronize metadata

**Learner question:** Is Mouseion up to date with this catalog?

The connection surface shows one of never synced, syncing, last synced, or
failed, and reports that the run walks offered non-English languages whose NLP
pipelines are ready. **Sync now** submits the same owner-scoped River job used by
the periodic schedule. The run does not consult a saved study-language
selection: it upserts metadata-only My Books entries for every eligible
catalog language, excluding English. It never downloads EPUB content and
never removes local state. The chosen-language Books then define the learner's
derived study-language set.

The connection remains usable while sync work runs. Detailed attempts and recovery live on `/jobs`; the connection surface retains
the concise learner-relevant status.

### 3. Browse and search My Books

**Learner question:** Which local Book do I want to inspect?

After reconciliation the learner returns to My Books, which is always browsed
within the active study language ([ADR 0050](../../adr/0050-active-study-language.md)):
search and paging are scoped to it, and there is no "All languages" default.
My Books holds only chosen Books and shows the **To Read** and **Read** tabs; a
Book without a chosen language is not listed. This is the
[My Books Collection Browsing](../../features/collection-browsing.md) contract,
not OPDS search. The shipped [Book Covers](../../features/book-covers.md)
experience lets the cover lead visually while title and author remain visible,
and leaves analysis evidence to Reading Journey. The language is carried by the
page heading, not repeated per item.

### 4. Add a metadata-only Book and acquire content lazily

**Learner question:** What evidence exists for this Book, and what is required
before analysis?

Metadata-only Books remain in My Books with their bibliographic identity and
item-level refresh, Journey, and removal actions. **Add to Reading Journey**
records reversible reading intent and acquires, validates, and analyzes the EPUB
with ensure-once semantics. There is no metadata-only detail page. The item uses
the recorded owner-scoped catalog identity.

The Book becomes acquired only after a complete validated immutable snapshot is
persisted. A missing upstream entry or acquisition failure leaves the Book and
metadata intact and gives an actionable recovery path.

### 5. Analyze and recover

Sync itself remains metadata-only and never creates a Book. Choosing a Catalog entry or moving a Book to To Read ensures
current whole-book analysis once, without a background watcher. Re-adding and
reordering do not duplicate work. Sync never acquires content, enqueues
analysis, prepares a deck, or invalidates existing evidence.

## State model

| State | Required presentation | Primary action |
|---|---|---|
| No connections | Explain why a learner-owned connection is needed and that sync is metadata-first. | Add catalog connection |
| Never synced | Name the connection and explain the offered non-English ready-language scope. | Sync now |
| Syncing | Preserve existing Books, identify metadata reconciliation as in progress, and provide operational detail without turning jobs into navigation. | View job status |
| Synced with Book changes | Show the last-synced time and a factual summary of linked Books whose metadata changed without implying content was downloaded. | Browse My Books |
| Synced with no Book changes | Show the last-synced time and state that the Catalog index is current while no Book metadata changed. | Browse My Books |
| Sync failed | Name the affected connection, preserve prior state, and distinguish authentication/configuration failure from a retryable upstream failure. | Edit connection or retry |
| Metadata-only Book | Explain that bibliographic identity is present but EPUB content is not. | Retry acquisition or open the Book |
| Acquisition/analysis running | Keep Book or Journey context and identify durable progress. | View status |
| Acquisition failed or entry missing | Preserve the Book, metadata, and any Journey membership; state what could not be acquired. | Edit connection or retry |
| Current analysis complete | State that evidence is available for the current content revision. | Inspect analysis or prepare deck |
| Stale analysis | State that content changed and existing evidence is older. | Re-analyze from the Journey card |

## Navigation rules

- The authenticated shell remains exactly My Books, Reading Journey, Vocabulary,
  and Catalogs; My Books is the sole browse surface.
- `GET /catalogs/sources` and `GET /connections` permanently redirect to Calibre
  library settings (`/devices#calibre-plugin`); `/jobs` owns
  attempts, progress, cancellation, retry, and detailed failures. Neither is a
  new destination.
- My Books owns active-language-scoped browse, search, paging, and the per-Book
  acquisition intent action.
- My Books items own acquisition intent; sync owns following each linked
  entry's title, author and cover. Reading Journey owns ensure-once analysis
  consequence, current analysis, and deck actions. The language-level aggregate
  lens remains evidence-only.
- HTMX may enhance forms and status regions, but connect, sync submission,
  collection browsing, acquisition recovery, and analysis status must retain
  coherent server-rendered paths.
- Dynamic updates use scoped live regions and preserve focus. Connection names,
  status text, Book identity, and recovery actions never rely on color alone.
