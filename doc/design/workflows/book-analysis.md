# Book analysis workflow

Status: **Canonical support workflow.** The filename keeps its earlier "and
deck" wording so existing links resolve; the Prepared deck is retired
([ADR 0136](../../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md))
and this page describes analysis only. Vocabulary from a Book is learned in
[Study](../../features/study.md). Reading behavior is defined by
[`../../features/reading-workflow.md`](../../features/reading-workflow.md).
Moving a Book to To Read ensures current analysis once under
[ADR 0049](../../adr/0049-reading-intent-triggers-analysis.md), and the
standalone learner action is retired by
[ADR 0054](../../adr/0054-retire-standalone-analysis-action.md).

## Goal

Help a learner see that a Book's analysis is being prepared, what state it is
in, and what its current evidence says, while keeping reading intent, analysis
refresh and Study distinct.

The product behavior is defined primarily by:

- [Analysis Insights](../../features/analysis-insights.md)
- [EPUB Analysis Scope](../../features/epub-analysis-scope.md)
- [Reading workflow](../../features/reading-workflow.md)
- [ADR 0028: Explicit scoped-analysis lifecycle](../../adr/0028-explicit-scoped-analysis-lifecycle.md)
- [ADR 0040: One current analysis per book](../../adr/0040-one-current-analysis-per-book.md)
- [ADR 0049: Reading intent triggers analysis](../../adr/0049-reading-intent-triggers-analysis.md)
- [ADR 0054: Retire the standalone analysis action](../../adr/0054-retire-standalone-analysis-action.md)

## Starting state and outcome

The path starts with a Book in Reading whose Library file has been pushed from
Calibre, or a Classical Work added from the Catalog. It ends with an immutable
completed analysis whose evidence the learner can inspect on the Book's page.

Analysis never marks reading finished or a word Mature. Finishing a Book
changes no vocabulary; a word becomes Mature only through graded reviews in
Study.

## Primary path

```text
Push from Calibre, or Add a Classical Work (To Read)
    -> Get the book file and ensure whole-book analysis
    -> Monitor on Activity (and the header's activity pill)
    -> Book detail page and Reading with current evidence
    -> Read on a Device; learn the Book's words in Study
```

### 1. Ensure analysis

**Learner decision:** None. A push or Add is the learner's intent; preparation
follows Reading membership.

Preparation gets the Book's file (or, for a Classical Work, prepares it from the
pinned source) and ensures one whole-book analysis for the current content
revision. Duplicate submission resolves to the existing run rather than
enqueuing competing work. There is no separate "Analyze" button.

### 2. Monitor analysis

**Learner question:** What is happening to the Book I added?

Activity (`/activity`; `GET /jobs` and `GET /jobs/{id}` redirect to it) lists
each Book with background work, grouped **Needs your attention**, **In
progress** and **Done**. A preparing Book shows three steps (get the book file,
analyse the text, finish up) with the time elapsed, and a queued or running job
says how long it has waited or run. The header's activity pill links to
Activity while work runs or fails, and a notice at the bottom left says when a
Book became ready to read.

Each Book's state is in plain words. Attention states offer one main action
(Retry, Restart, Start again; for a dead end about the pushed file, how to push
again). A job taking longer than usual offers no action; the job
timeout ends a hung job, which then becomes a Retry. Job codes, stages,
attempts and UTC times sit behind **Technical details**; times elsewhere are
local. The actions run through Reading's routes (`POST /jobs/{id}/retry` and
`/cancel`, and `POST /reading/books/{id}/reanalyze`).

### 3. Inspect current Book evidence

**Learner question:** What current evidence does this Book have?

Every Book in Reading has a Book detail page at `/books/{id}`. It shows the
Book's state, its coverage (Mature, then in study, as one comprehension bar; or
"coverage unavailable"), its words in a table filtered by Study state, its
Reading time and what the learner has read, and a hint that the Book is read in
KOReader. A newly completed re-analysis replaces the current analysis; earlier
runs remain operational records under Technical details.

The compatibility route `/books/{id}/analyses/{runID}` redirects to the Book's
Reading page when `runID` is the current analysis of a To Read Book and returns
404 otherwise; it does not present a separate result page. A published analysis can
also be downloaded as CoNLL-U (`/books/{id}/analysis.conllu`).

Mouseion does not claim a CEFR level, a general reading level or a composite
difficulty score. Coverage is evidence, not a recommendation.

## Alternate and edge paths

- Repeated Calibre push of the same file resolves to the existing Book and
  changes nothing.
- Failed acquisition never presents an invalid source as ready for analysis; a
  dead-end state names the pushed file and offers how to push again.
- Metadata-only edits preserve current evidence. Changed EPUB bytes create a new
  content revision, and the Book shows an out-of-date analysis until the learner
  re-analyses; there is no background watcher.
- An **Analysis update** (a newer analysis of the same text) and a **Source
  structure update** are offered on the Book detail page, each as a native
  confirmation naming what changes; nothing is adopted until the learner
  confirms.
- Failed or cancelled analysis is retryable only when the server can establish
  viable work.
- Degraded language-capability discovery does not erase derived language context
  or stored display names, but blocks unsupported new operations.

## Accessibility and responsive contract

- Use native headings, links, buttons, labels, fieldsets, legends, and
  checkboxes before introducing custom interaction semantics.
- Preserve a usable server-rendered initial state before HTMX or other
  JavaScript enhancement runs.
- Announce asynchronous state changes (the activity pill, the ready notice)
  without repeatedly stealing focus.
- Do not rely on color alone for status or error; every status pill carries a
  word.
- At narrow widths, preserve the reading order: identity and state, explanation,
  primary action, then supporting provenance. Tables must not force page-level
  horizontal scrolling; the Vocabulary list becomes a list whose rows expand. Book detail's word summary reflows without horizontal scrolling and its links work without JavaScript.
- Long-running analysis must remain understandable when a learner leaves and
  returns later.
