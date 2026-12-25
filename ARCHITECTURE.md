# Architecture

This document describes how Mouseion is built: its processes, how a book
becomes an analyzed corpus and then Study material, how reading on a Device
flows back into Mouseion, how data is owned and stored, and where each
responsibility lives in the code. It describes the system as it is. The reasons
behind each decision are in the [architecture decision records](doc/adr/),
linked throughout, and the linguistic design is covered in the
[linguistic design notes](doc/linguistics.md).

## Principles

A few rules shape most of the design:

- **Product logic lives in Go; Python only does NLP.** The Python service
  turns text into annotated sentences and nothing else. Vocabulary identity,
  selection, scoring, and Study scheduling are Go code that can be tested
  without models
  ([ADR 0001](doc/adr/0001-go-core-python-nlp-service.md)).
- **Analysis output is immutable.** A completed analysis is never edited.
  Learner corrections, newer analyses, and changed presentation are layered on
  top or recorded as new runs, so every Study card can be traced to the exact
  text and analyzer version it came from
  ([ADR 0028](doc/adr/0028-explicit-scoped-analysis-lifecycle.md),
  [ADR 0081](doc/adr/0081-learner-owned-occurrence-lemma-corrections.md)).
- **Ownership is enforced by the database.** Learner-owned tables key on
  `owner_id`, and references between them are composite `(owner_id, …)`
  foreign keys, so a row cannot point at another learner's data even if
  application code is wrong
  ([ADR 0002](doc/adr/0002-multi-user-accounts.md)).
- **Long work is durable.** Book preparation, analysis, the resolution of
  Device signals against an analysis, and Study material preparation run as
  [River](https://riverqueue.com/) jobs in PostgreSQL. Jobs are inserted in the
  same transaction as the state they act on, survive restarts, and record
  progress in ordinary tables
  ([ADR 0010](doc/adr/0010-river-job-queue.md)).
- **Reading state is derived, not stored.** A Book's Reading bucket and the
  Current reading are a projection of stored facts: Book status reports from
  Devices, Reading completions and Page visits
  ([ADR 0153](doc/adr/0153-book-reading-state-is-a-projection.md)). A Reading
  position comes only from Devices
  ([ADR 0151](doc/adr/0151-a-reading-position-comes-only-from-devices.md)).
- **The NLP service decides what is possible.** Languages and features are
  discovered from the running service, not configured in the web application
  ([ADR 0023](doc/adr/0023-nlp-capabilities.md)).
- **The interface is server-rendered.** Pages are HTML from templ components,
  enhanced with htmx and a few small scripts; core workflows also work without
  JavaScript
  ([ADR 0083](doc/adr/0083-concordance-server-rendering-and-htmx-4.md)).

## System overview

```mermaid
flowchart LR
    learner([Learner]) -->|browser, private network| web

    subgraph host[Mouseion deployment]
        subgraph server[Go server process]
            web[Web interface<br/>templ + htmx]
            devapi[Device and Calibre<br/>endpoints]
            workers[River workers]
            core[Domain core<br/>selection, scoring, Study]
            web --> core
            devapi --> core
            workers --> core
        end
        nlp[NLP service<br/>Python + Stanza]
        pg[(PostgreSQL<br/>learner data, corpus,<br/>River jobs)]
        files[(S3-compatible object store<br/>Library files, sources, covers)]
        dict[(Dictionary index<br/>SQLite, read-only)]
    end

    calibre[Calibre plugin] -->|push EPUB| devapi
    koreader[KOReader plugin<br/>on a Device] <-->|sync, signals,<br/>Reading feed| devapi
    llm[OpenAI-compatible<br/>LLM provider]

    core <--> pg
    core <--> files
    workers -->|gRPC: Analyze,<br/>GetCapabilities| nlp
    core --> dict
    workers -->|Glosses and<br/>sentence translation| llm
```

| Process | Responsibility |
| --- | --- |
| Go server ([`cmd/server`](cmd/server)) | Web interface, Device and Calibre endpoints, authentication, domain logic, and River workers in one binary. Applies database migrations at startup. Embeds the Calibre and KOReader plugins and serves them as downloads. |
| NLP service ([`nlp/`](nlp/src/mouseion_nlp)) | Long-lived gRPC server whose parent process loads no models: at startup it checks each configured language in a short-lived model process, then runs one language's models in a child model process started on demand and stopped when idle, returning tokenized, tagged, lemmatized, and parsed sentences with Multiword tokens and Named entities. A one-shot provisioner downloads models into a volume ([ADR 0063](doc/adr/0063-stanza-models-on-volume.md)). |
| PostgreSQL | All learner state, the analyzed corpus, Device signals, Study progress, and the River job tables. |
| Object store | S3-compatible bucket holding Library files (the EPUBs exactly as Calibre pushed or generated), source materials and Book covers, each keyed by its content hash ([ADR 0199](doc/adr/0199-files-live-in-s3-compatible-object-storage.md)). |
| Dictionary index | Optional SQLite file derived at build time from Wiktionary and the classical lexica, mounted read-only ([ADR 0064](doc/adr/0064-dictionary-enrichment-provider.md)). |
| Calibre plugin ([`calibre-plugin/`](calibre-plugin)) | Pushes a Book's metadata, cover and EPUB from a Calibre library with that library's revocable credential. |
| KOReader plugin ([`koreader/`](koreader)) | Runs on the learner's e-reader and sends Lookups, Highlights, Page visits, Read spans and Book statuses with the Device credential. |

[ADR 0210](doc/adr/0210-cluster-deployment-contract.md) records how the web
server and NLP service run on a cluster: the published packages, what the chart
and the platform each supply, and every outbound connection.

Other commands in [`cmd/`](cmd) are development and release tools:
[`cmd/fixtureserver`](cmd/fixtureserver) serves the browser acceptance
fixture, [`cmd/classicalmanifest`](cmd/classicalmanifest) generates and
verifies the Classical catalog manifest,
[`cmd/constructioncheck`](cmd/constructioncheck) runs the Construction release
check ([ADR 0123](doc/adr/0123-constructions-are-a-derived-reading.md)), and
[`cmd/glossreview`](cmd/glossreview) and
[`cmd/greekhitrate`](cmd/greekhitrate) measure Gloss quality and Greek
dictionary coverage.

The Go↔Python boundary is a single versioned Protobuf contract,
[`proto/mouseion/v1/normalized_corpus.proto`](proto/mouseion/v1/normalized_corpus.proto),
with two calls: `Analyze` and `GetCapabilities`
([ADR 0011](doc/adr/0011-grpc-go-python-transport.md)).

### Devices and Calibre

The server mounts four machine-facing surfaces beside the session-authenticated
web interface. None of them reads the session cookie or the learner's password;
each takes a revocable credential the learner creates on the Devices page
([ADR 0143](doc/adr/0143-device-credentials-and-the-koreader-integration.md),
[ADR 0144](doc/adr/0144-push-from-calibre-and-serve-a-reading-feed.md)).

| Prefix | Client and credential | What it does |
| --- | --- | --- |
| `/calibre/v1` | Calibre plugin, Calibre library credential | `POST /books` keeps the EPUB as a Library file, creates the To Read Book or updates it, and submits its preparation ([`internal/calibrepush`](internal/calibrepush)) |
| `/kosync` | KOReader progress sync, Device credential | The kosync protocol: progress becomes Position reports for the Document digest |
| `/koreader/v1` | Mouseion KOReader plugin, Device credential | Batches of Lookups, Highlights, Page visits, Read spans and Book statuses; `GET /plugin` reports the current plugin version |
| `/opds` | KOReader OPDS browser, Device credential over HTTP Basic | The Reading feed: one syncable list of every Book in Reading that has a Library file, with its file and cover ([`internal/readingfeed`](internal/readingfeed)) |

Every Device signal belongs to a Document digest, KOReader's identity for a
file. A digest is linked to a Book automatically when it equals the digest of
the Book's Library file, or by the learner on the Devices page; signals of an
Unlinked document wait until it is linked. Signals that need positions in the
text are resolved against the linked Book's current analysis by their own
River jobs (see [Background jobs](#background-jobs)), and again whenever a new
analysis is published.

## Web interface

The web interface lives in [`internal/webapp`](internal/webapp). Handlers are
plain `net/http` with Go 1.22 route patterns; views are
[templ](https://templ.guide/) components kept in one `.templ` file per feature,
with the generated `*_templ.go` committed beside them.

- **Shell.** Every signed-in page renders through `ShellLayout`
  ([`layout.templ`](internal/webapp/layout.templ)) and the shared header
  ([`site_header.templ`](internal/webapp/site_header.templ)): the wordmark, the
  four sections (Reading, Study, Corpus, Catalog), the study-language switcher,
  the activity pill and the account menu. Below 768px the sections become a
  bottom tab bar, and a sub-page shows a back link in place of the wordmark.
- **Study language in the address.** Reading, Corpus and the per-language Study
  pages live under `/{language}/…`
  ([ADR 0131](doc/adr/0131-the-url-carries-the-study-language.md));
  `/study` is the Study overview across every study language.
- **Book states.** [`internal/domain/book_state.go`](internal/domain/book_state.go)
  classifies every Book in Reading into one Book state group (Fine, Wait, Maybe
  stuck, Retry, Dead end, Stopped, Unavailable, Updates, Degraded) and one
  condition, from its preparation, analysis and active job;
  [`book_job.go`](internal/domain/book_job.go) holds each job kind's typical
  duration and stuck threshold. Reading's filter and "Needs your attention",
  the header's attention count, Book detail and Activity all read the same
  classification; [`internal/webapp/book_state.go`](internal/webapp/book_state.go)
  turns it into pills and phrases.
- **Activity** (`/activity`, [`activity.go`](internal/webapp/activity.go))
  lists each Book's preparation jobs, grouped as Needs your attention, In
  progress and Done. `/jobs` and `/jobs/{id}` redirect to it. The header's
  activity pill polls `/shell/activity` with htmx while Books are in
  preparation, and that poll carries the ready notice.
- **Book detail** (`/books/{id}`, [`book_page.go`](internal/webapp/book_page.go)
  and [`book_detail.templ`](internal/webapp/book_detail.templ)) shows the Book's
  state, its Comprehension bar
  ([`comprehension_bar.go`](internal/webapp/comprehension_bar.go): the Mature
  share, the further in-study share, and the gap to the next coverage band),
  its words with Encounters and Lookups, Highlights, Reading time, Document
  links, the Reading feed hint, and the CoNLL-U export at
  `/books/{id}/analysis.conllu`.
- **Styles.** The CSS sources are
  [`internal/webapp/styles/*.css`](internal/webapp/styles): `tokens.css` holds
  the design tokens, `shell.css` and `building-blocks.css` the shared shell and
  components, and one file per area. `app.css` imports them into cascade layers
  with Tailwind CSS v4 and a small subset of daisyUI (button, input, alert);
  `make frontend-css` compiles it with the mise-pinned Tailwind binary to the
  committed [`static/app.css`](internal/webapp/static/app.css), and
  `make check-frontend-css` fails when the output is stale.
- **Scripts.** htmx 4 is vendored under `static/vendor`. The few scripts are
  progressive enhancement only: `book.js` (Book detail word rows and filter),
  `devices.js` (credential dialog and copy buttons), `layout.js` (disclosure
  menus, network recovery and focus restoration), `my-books.js` (Reading
  network recovery), `ready-notice.js` (the ready notice) and `study.js`
  (Study keyboard shortcuts). Their tests run under `node --test`
  (`make test-js`).

The design rules behind these pages are in [`doc/design/`](doc/design/).

## From book to corpus

A Book reaches Reading by a Calibre push or by adding a Classical work from the
Catalog. Preparation follows Reading membership, not the Reading bucket, so
every Book in Reading without a current analysis is prepared, Read Books
included ([ADR 0153](doc/adr/0153-book-reading-state-is-a-projection.md)). A
push, a Retry, or the startup catch-up enqueues durable EPUB acquisition and
returns. The acquisition worker imports the pushed Library file and records an
analysis run; the analysis worker does the analysis. A Book that was never
pushed gets no import: the worker records a failure that asks for a push from
Calibre and contacts no network. A Classical Book is prepared instead by the
Classical preparation job, which fetches and verifies the pinned source and
publishes an ordinary analysis
([ADR 0116](doc/adr/0116-classical-catalog.md)).

```mermaid
sequenceDiagram
    actor L as Learner
    participant W as Calibre endpoint or Web handler
    participant F as Object store
    participant DB as PostgreSQL
    participant A as Acquisition worker
    participant R as Analysis worker
    participant N as NLP service

    L->>W: Push from Calibre, or Retry
    W->>F: Keep the pushed EPUB (push only)
    W->>DB: Insert EPUB acquisition job
    W-->>L: Accepted

    A->>DB: Claim acquisition job
    A->>DB: Confirm the Book is still in Reading
    A->>F: Read the pending Library file
    A->>A: Extract reading-order units<br/>with source offsets
    A->>DB: Store content revision and unit snapshot,<br/>or join an unchanged file to the current revision
    A->>DB: Clear the Book's preparation failure
    A->>DB: Insert analysis run + River job (one transaction)

    R->>DB: Claim job, load unit snapshot
    R->>R: Select main text from EPUB landmarks
    loop each unit, in size-bounded chunks
        R->>N: Analyze(language, text)
        N-->>R: Sentences with tokens, lemmas, UPOS,<br/>morphology, dependencies, entities, offsets
        R->>DB: Update progress
    end
    R->>DB: Persist corpus, sentences, tokens,<br/>and statistics (one transaction)
    R->>DB: Publish: carry decisions over, build Browse counts,<br/>promote run, queue follow-up jobs
```

- **Extraction** ([`internal/epub`](internal/epub)) walks the EPUB spine,
  skips non-linear and navigation documents, and keeps each unit's text,
  title, landmarks, and character offsets. The snapshot is immutable; a new
  content revision gets a new snapshot. A pushed file identical to the current
  one joins the current content revision and is not analysed again
  ([ADR 0149](doc/adr/0149-an-unchanged-library-file-joins-the-current-content-revision.md)).
- **Main-text selection** uses declared EPUB 3 landmarks to drop front and back
  matter, falling back to the whole book when the structure is ambiguous
  ([ADR 0066](doc/adr/0066-main-text-selection-from-epub-structure.md)).
- **Chunking** keeps each gRPC request bounded and shifts offsets so every token
  still points at its exact place in the source
  ([ADR 0013](doc/adr/0013-size-based-nlp-chunking.md)).
- **The normalized corpus** (`corpus_sentences`, `corpus_tokens`,
  `corpus_multiword_tokens`, `corpus_named_entities`) stores every token's
  surface form, raw and canonical lemma, UPOS, the language-specific Native tag
  when the run records a tagset, morphology, dependency relation and head, and
  source offsets, plus the run's Multiword tokens and Named entities
  ([ADR 0148](doc/adr/0148-named-entities-from-the-analysis.md)). Coverage, the
  Concordance, sentence scoring, Study preparation, the resolution of Device
  signals and the CoNLL-U export all read this data instead of calling the NLP
  service again
  ([ADR 0059](doc/adr/0059-persisted-normalized-corpus-for-concordance.md),
  [ADR 0060](doc/adr/0060-persist-dependency-parses.md)).
- **Publication** carries the learner's decisions over to identical tokens,
  builds the Book's Browse counts, and points the Book at its newest completed
  analysis in one transaction. Earlier runs stay as history. In the same
  transaction it queues the Book's Idiom candidate counts, the resolution of
  its Lookups and Highlights, the anchoring of its Position reports, the
  placement of its Read spans, and Study preparation planning for the language.

### Analysis run lifecycle

```mermaid
stateDiagram-v2
    [*] --> queued: run recorded + job inserted
    queued --> running: worker claims job
    running --> completed: corpus persisted and promoted
    running --> failed: error or timeout
    queued --> cancelled
    running --> cancelled
    failed --> queued: retry (new attempt, same run)
    cancelled --> queued: retry
    completed --> [*]
```

A run's identity stays stable across retries; each attempt is recorded
separately in `analysis_run_attempts`. Cancellation commits in the database
before the River job is cleaned up, so a late-finishing worker cannot resurrect
a cancelled run. A job interrupted by a server shutdown runs again instead of
being recorded as failed ([`internal/jobstop`](internal/jobstop)).

## From reading to Mouseion

Reading happens on a Device. What the Device reports is stored as facts, and
everything learner-facing about reading is derived from them.

```mermaid
flowchart TD
    dev[KOReader on a Device] --> status[Book status reports]
    dev --> visits[Page visits]
    dev --> spans[Read spans]
    dev --> sync[Progress sync and statistics]
    dev --> lk[Lookups and Highlights]
    status --> proj[Reading state projection<br/>bucket and Current reading]
    status --> done[Reading completions]
    done --> proj
    visits --> time[Reading time per Reading day]
    time --> proj
    sync --> pos[Position reports]
    pos --> anchor[resolve_position_anchors<br/>Reading position sentence]
    spans --> place[place_read_spans]
    place --> enc[Encounters]
    lk --> res[resolve_book_lookups,<br/>resolve_book_highlights]
```

- **Reading state.** A Book in Reading is To Read, Started, On hold or Read
  after its latest reading event: a Book status from a Device (Reading is
  Started, On hold is On hold, Finished is Read) or a Reading completion. A
  Finished status records a Reading completion; Mark as previously read records
  one without a Device. The Current reading of a language is the Started Book
  with the latest Reading day of at least five minutes of Reading time in its
  current run; while no Started Book of the language qualifies, the Started Book
  whose run has the latest Page visit stands in, and while none has a Page visit
  there either, the most recently reported Started Book. A lower tier always
  wins.
  The projection is computed from the stored facts on each read
  ([`internal/domain/reading_state.go`](internal/domain/reading_state.go),
  [`internal/persistence/reading_projection.go`](internal/persistence/reading_projection.go),
  [ADR 0153](doc/adr/0153-book-reading-state-is-a-projection.md)).
- **Reading position.** A Position report from progress sync or reading
  statistics is anchored to a sentence of the current analysis by its own job
  ([ADR 0151](doc/adr/0151-a-reading-position-comes-only-from-devices.md)).
- **Encounters.** A Read span is the text a screen showed
  ([ADR 0152](doc/adr/0152-read-spans-come-only-from-what-a-screen-showed.md)).
  Placement maps its ends into the current analysis; Encounters are the
  Annotation occurrences that begin inside a placed span, counted only where
  the span newly shows them, so a redraw does not count a word twice. They are
  derived by query, not stored.
- **Lookups and Highlights** resolve to the occurrence or sentences they name
  in the current analysis. They are signals only: they never add a word to
  Study or change its order.

## From corpus to Study

Study ([`internal/study`](internal/study)) is the only vocabulary workflow
([ADR 0134](doc/adr/0134-study-in-mouseion-vocabulary-review.md),
[ADR 0136](doc/adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)).
Nothing about a Book's vocabulary is frozen: there is no Current-reading
snapshot, no Reserved or Known vocabulary and no Prepared deck.

```mermaid
flowchart TD
    corpus[Corpus<br/>analysed Books in Reading] --> order[Order new words<br/>reading-driven tiers,<br/>then frequency]
    order --> batch[New-word batch<br/>taken or declined on Today]
    batch --> plan[study_plan_preparation]
    plan --> mat[study_prepare_material<br/>one word at a time]
    plan -. sentence changed by an Analysis update .-> refresh[Study material refresh<br/>same occurrence, new sentence]
    refresh --> mat
    mat --> card[Study material<br/>context, Gloss, translation]
    card --> today[Today<br/>Again, Got it, Report, Discard]
    today --> fsrs[(Study progress<br/>FSRS state and review log)]
    fsrs --> review[study_prepare_review_context<br/>Review contexts for Mature reviews]
    today -. Wrong word .-> remed[Remediation screen<br/>correct or exclude, plus ticked matches]
    remed -. Lemma correction or Occurrence exclusion .-> corpus
```

- **The Corpus** is the analysed Books in Reading in the study language. Study
  material and Review contexts draw on all of it, Read Books included. New
  words come first by the reading-driven tiers, then by frequency across the
  Corpus
  ([ADR 0156](doc/adr/0156-reading-driven-new-words.md)). The order is computed
  from current evidence each time.
- **Study languages** each have a Study status; the Study overview orders itself
  from each language's status, cards left today and latest recognition or
  Production review (ADR 0195 §4), and lists them at `/study`, each with its own
  Today ([ADR 0145](doc/adr/0145-each-study-language-has-a-study-status-and-priority.md)).
- **Candidates** are effective vocabulary identities
  ([`internal/domain`](internal/domain) owns the eligibility rule;
  [`internal/selection`](internal/selection) projects occurrences onto them) and
  Idioms ([ADR 0137](doc/adr/0137-idioms-are-study-items.md)) that are not in
  study; held and discarded items stay excluded
  ([ADR 0146](doc/adr/0146-learners-can-discard-study-items.md)).
- **Study material** is prepared one word at a time by River jobs shortly before
  Today needs it, from current evidence with the learner's Lemma corrections and
  Occurrence exclusions applied. The language's card policy
  ([`internal/cardpolicy`](internal/cardpolicy),
  [ADR 0133](doc/adr/0133-per-language-card-policy.md)) picks the route: a
  provider-route language gets a contextual Gloss and translation; a
  source-evidence language (Ancient Greek, Latin) gets a Gloss from the
  Evidence-assisted provider pass that cites the dictionary
  ([`internal/sourceevidence`](internal/sourceevidence),
  [ADR 0138](doc/adr/0138-study-for-source-evidence-languages.md)). Enrichment
  ([`internal/enrichment`](internal/enrichment)) runs inside these jobs.
- **Study material refresh.** When planning finds that an Analysis update
  changed the sentence holding a word's introducing token, a word not yet
  introduced is prepared again, and a word in study gets a replacement from the
  same occurrence in its new sentence. The earlier material stays in use until
  the replacement is ready, Study progress is kept, and the new Gloss becomes
  the Learned meaning. A Review context whose sentence changed is hidden and
  replaced
  ([ADR 0154](doc/adr/0154-study-material-follows-its-occurrence-across-analysis-updates.md)).
- **Progress** is one FSRS state per learner, language and Study item, with an
  append-only review log of graded answers. **Already known** is retired (ADR
  0202): it was answered at an introduction, wrote review-state progress with
  an interval of at least 21 days so the word was Mature at once, and recorded
  the answer in its own event table, never as a grade. Recorded answers and
  events stand and the evidence page still reads them; nothing writes them now.
- **Coverage** is the share of a Book's analyzable tokens whose effective
  vocabulary identity is Mature, with in-study coverage as a second figure
  ([`internal/analysisinsights`](internal/analysisinsights)). Coverage counts
  word tokens only; the Comprehension bar draws it.
- **Fixes** start only from a Wrong-word Study report. Its remediation screen
  uses the preview-and-confirm step in
  [`internal/lemmareview`](internal/lemmareview) for the reported occurrence
  and for matching occurrences the learner ticks, each decided in its own Book's
  analysis; nothing becomes a language-wide rule
  ([ADR 0081](doc/adr/0081-learner-owned-occurrence-lemma-corrections.md)).
- **Finishing a Book** records a Reading completion. It does not read or write
  vocabulary.

## Background jobs

All background work runs in River inside the Go server process, on named
queues so a long analysis never blocks Study work or the resolution of Device
signals. Every queue has one worker except `study`, which has two.

| Queue | Job kinds | Work |
| --- | --- | --- |
| `epub_acquisition` | `epub_acquisition` | Import one Book's pushed Library file into a content revision and unit snapshot, then submit its analysis |
| `analysis` | `analyze_corpus`, `rebuild_vocabulary_browse_counts` | Book analysis and publication; rebuilding a Book's Browse counts |
| `prepare_books_in_reading` | `prepare_books_in_reading` | Startup catch-up: prepare every Book in Reading that has no current analysis ([ADR 0153](doc/adr/0153-book-reading-state-is-a-projection.md)) |
| `classical_preparation` | `classical_preparation`, `rebuild_construction_occurrences` | Serial import of one Classical Book's Reading unit: fetch and verify the pinned work file, cut the unit, and publish an ordinary analysis ([ADR 0116](doc/adr/0116-classical-catalog.md)); rebuilding a run's Construction occurrences after a detector version change |
| `classical_translation` | `classical_translation` | Fetch and parse one pinned reference translation, stored once per installation |
| `idiom_counts` | `rebuild_idiom_candidate_counts` | One Book's Idiom candidate counts for a published analysis |
| `lookup_resolution` | `resolve_book_lookups` | Resolve a Book's Lookups to Annotation occurrences |
| `highlight_resolution` | `resolve_book_highlights` | Resolve a Book's Highlights to the sentences they cover |
| `position_anchor` | `resolve_position_anchors` | Anchor a Book's Position reports to sentences |
| `read_span_placement` | `place_read_spans` | Place a Book's Read spans in its current analysis |
| `study` | `study_plan_preparation`, `study_prepare_material`, `study_prepare_review_context` | Plan the next Study material, including refreshes; prepare one word's material; prepare Review contexts ([ADR 0134](doc/adr/0134-study-in-mouseion-vocabulary-review.md)) |
| `source_checks` | `check_source_structure` | Extraction-only comparison of existing EPUB snapshots with the configured extraction contract ([ADR 0103](doc/adr/0103-source-structure-and-poetry-evidence.md)) |

Jobs are idempotent: each records its outcome in ordinary tables, so a retry
after a crash resumes from persisted state rather than repeating finished work.
Signal-resolution jobs are unique per Book and revision while they wait or run,
so a burst of signals is one job.

## Data model

The core entities and their relationships. Learner data is owned by a user,
either directly through `owner_id` or through the owned row it extends.
Shared reference data has no owner: `normalized_corpus_artifacts`,
`shared_lemmas`, `supported_languages`, `frequency_datasets` and
`frequency_entries`, `lsj_sense_summaries`, `classical_sources`,
`reference_translations`, and the
`works`/`editions`/`reading_units` registry.

```mermaid
erDiagram
    users ||--o{ books : owns
    books ||--o{ library_files : "pushed as"
    books ||--o{ source_materials : "acquired as"
    source_materials ||--o{ source_content_revisions : "has revisions"
    source_materials ||--o{ source_material_units : "unit snapshots"
    source_materials ||--o{ analysis_runs : "analyzed by"
    analysis_runs ||--o{ analysis_run_attempts : attempts
    analysis_runs ||--o| corpora : produces
    corpora ||--o{ corpus_sentences : contains
    corpus_sentences ||--o{ corpus_tokens : contains
    books ||--o| book_current_analyses : "current analysis"
    book_current_analyses }o--|| analysis_runs : "points to"
    books ||--o{ reading_history : completions
    books ||--o{ occurrence_lemma_corrections : "learner corrections"
    users ||--o{ devices : "reads on"
    users ||--o{ calibre_libraries : "pushes from"
    books ||--o{ document_links : "linked digests"
    devices ||--o{ book_status_reports : reports
    devices ||--o{ page_visits : records
    devices ||--o{ read_spans : records
    read_spans ||--o{ read_span_placements : "placed in a run"
    devices ||--o{ lookups : records
    devices ||--o{ highlights : records
    books ||--o{ reading_position_reports : positions
    users ||--o{ study_progress : studies
    study_progress ||--o{ study_review_log : "graded answers"
    users ||--o{ study_material : "prepared for"
    study_material ||--o| study_material : "refreshes"
    works ||--o{ editions : contains
    editions ||--o{ reading_units : contains
    books ||--o| book_reading_units : "one Reading unit"
    reading_units ||--o{ book_reading_units : "held by"
    books ||--o| classical_prepared_definitions : "prepared as"
    classical_prepared_definitions }o--|| classical_sources : "imported from"
    books ||--o| book_preparation_failures : "last failure"
```

Notes on naming and grouping:

- `books` is the learner's Book, and every Book is in Reading (ADR 0167).
  `source_materials` is an acquired EPUB or Classical source, and
  `library_files` the pushed EPUBs, with `book_push_provenance` naming the
  Calibre library a Book came from. Vocabulary identity throughout is
  `(language, canonical_lemma, upos)`.
- **Device signals** belong to a Document digest, not to a Book:
  `book_status_reports`, `page_visits`, `read_spans`, `lookups`, `highlights`,
  `statistics_documents` and `kosync_documents` all carry the digest, and
  `document_links` maps a digest to a Book. Their resolutions against an
  analysis are `read_span_placements`, `lookup_resolutions`,
  `highlight_resolutions` with `highlight_sentences`, and
  `reading_position_anchors`. `reading_history` holds Reading completions,
  with the Device and status report when a Device recorded them. Reading state
  and Encounters are derived from these tables and are not stored.
- **Study** is `study_material` (with `refresh_of_id` for an in-flight
  refresh), `study_progress`, `study_review_log`, `study_already_known_event`,
  `study_report`, `study_discard`, `study_language_setting`,
  `study_review_context` and its
  `study_review_context_scan`.
- **Projections** rebuilt by jobs are `vocabulary_browse_counts`,
  `idiom_candidate_counts` and `construction_occurrences`, each with its
  readiness or run marker table.
- The `works`, `editions` and `reading_units` tables are the Classical catalog
  registry: the embedded manifest reconciles into them at startup, and a Book's
  `book_reading_units` association is immutable. `classical_sources` keeps one
  verified copy of each pinned work file, `classical_prepared_definitions`
  records the definition revision and source pin a Book's published analysis
  came from, `book_preparation_failures` records one settled Book preparation
  failure per Book for either kind, and `reference_translations` holds one
  installation-wide English translation per pinned citation
  ([ADR 0116](doc/adr/0116-classical-catalog.md),
  [ADR 0121](doc/adr/0121-book-preparation-status-vocabulary-and-durable-epub-acquisition.md)).

The schema starts from a single baseline migration with numbered successors
([ADR 0070](doc/adr/0070-migration-and-documentation-reboot.md)); schema
changes follow [ADR 0038](doc/adr/0038-schema-change-governance.md).
Queries are hand-written SQL through `pgx`, with
[sqlc](https://sqlc.dev/)-generated code in [`gen/sqlc`](gen/sqlc) from the
annotated queries in [`sqlc/queries`](sqlc/queries).

## Code map

```mermaid
flowchart TB
    subgraph entry[Entry points]
        server[cmd/server]
        fixture[cmd/fixtureserver]
        tools[cmd/classicalmanifest, cmd/constructioncheck,<br/>cmd/glossreview, cmd/greekhitrate]
    end
    subgraph web[Web and devices]
        webapp[webapp]
        readingintent[readingintent]
        webauth[webauth]
        auth[auth]
        calibrepush[calibrepush]
        readingfeed[readingfeed]
    end
    subgraph jobs[Durable work]
        analysis[analysis]
        study[study]
        sourcecheck[sourcecheck]
    end
    subgraph lang[Language and text]
        epub[epub]
        analyzer[analyzer<br/>gRPC client]
        canonicalization[canonicalization]
        selection[selection]
        sentencequality[sentencequality]
        gdex[gdex]
        idiom[idiom]
        syntax[syntax]
        agdt[syntax/agdt]
        constructions[constructions]
        dictionary[dictionary]
        enrichment[enrichment]
        sourceevidence[sourceevidence]
    end
    subgraph data[Data]
        domain[domain]
        persistence[persistence]
        libraryfile[libraryfile]
        classical[classical<br/>catalog manifest]
        sqlcgen[gen/sqlc<br/>generated queries]
    end
    subgraph shared[Shared helpers]
        checked[checked]
        txcleanup[txcleanup]
        reqtiming[reqtiming]
        jobqueue[jobqueue]
        studyrules[studyrules]
    end
    server --> webapp & webauth & calibrepush & readingfeed
    server --> analysis & study & sourcecheck & studyrules
    fixture --> webapp & studyrules
    webapp --> webauth --> auth
    webapp --> readingintent & studyrules & classical
    server --> persistence & libraryfile
    calibrepush --> readingintent & libraryfile & epub
    readingintent --> classical & domain & jobqueue
    analysis --> epub & analyzer & selection & persistence & classical & study & jobqueue
    sourcecheck --> epub & domain
    study --> enrichment & sentencequality & sourceevidence & idiom & persistence & studyrules
    sentencequality --> gdex
    constructions --> syntax
    analyzer --> canonicalization
    persistence --> domain & classical & analyzer & auth & canonicalization & checked
    persistence --> constructions & idiom & reqtiming & selection & agdt & txcleanup & sqlcgen
```

`persistence` also hosts the projection logic behind derived state it owns:
Corpus Idiom candidate counts, Browse counts, and each Lookup's effective
vocabulary identity. That is why it depends on `analyzer`, `canonicalization`,
`idiom` and `selection` rather than only on `domain` and `classical`.

| Package | Responsibility |
| --- | --- |
| [`domain`](internal/domain) | Core models: corpus, Book, Book state and jobs, reading state projection, Device signals, Study, and occurrence eligibility |
| [`persistence`](internal/persistence) | PostgreSQL repositories with explicit ownership boundaries, including the projection logic for derived state |
| [`libraryfile`](internal/libraryfile) | Library files kept on the configured directory ([ADR 0144](doc/adr/0144-push-from-calibre-and-serve-a-reading-feed.md)) |
| [`classical`](internal/classical) | Embedded Classical catalog manifest: Reading-unit definitions, pinned source layers, and translation pins ([ADR 0116](doc/adr/0116-classical-catalog.md)) |
| [`classicalmanifest`](internal/classicalmanifest) | Generation and verification of that manifest, used by `cmd/classicalmanifest` |
| [`ancientgreek`](internal/ancientgreek), [`olaarchive`](internal/olaarchive) | Import adapters for the Classical sources: the reviewed OGA CoNLL-U dialect and range reads from the Opera Latina Adnotata archive |
| [`download`](internal/download) | Bounded, digested HTTP downloads for pinned Classical sources |
| [`epub`](internal/epub) | Reading-order extraction with reproducible source locations; main-text selection; locating Device positions in the text |
| [`analyzer`](internal/analyzer) | The project-owned analysis boundary and its gRPC client |
| [`analysis`](internal/analysis) | Durable analysis and Book preparation jobs: chunking, persistence, publication, Classical and EPUB preparation, Device-signal resolution, and projection rebuilds |
| [`readingintent`](internal/readingintent) | A Book's preparation route (Classical or EPUB), the classification of its submission, and the startup catch-up ([ADR 0049](doc/adr/0049-reading-intent-triggers-analysis.md)) |
| [`calibrepush`](internal/calibrepush) | The server side of a Calibre push |
| [`readingfeed`](internal/readingfeed) | The Reading feed, an OPDS 1.2 catalog for KOReader |
| [`sourcecheck`](internal/sourcecheck) | Extraction-only checks of existing EPUB snapshots against the configured contract |
| [`conllu`](internal/conllu) | The CoNLL-U export of a Book's published analysis |
| [`canonicalization`](internal/canonicalization) | Language-specific canonical lemma profiles |
| [`selection`](internal/selection) | The projection of occurrences onto vocabulary identities |
| [`lemmadisplay`](internal/lemmadisplay), [`textmatch`](internal/textmatch) | Learner-facing lemma formatting and Unicode-safe text matching |
| [`syntax`](internal/syntax), [`constructions`](internal/constructions) | The source-neutral dependency tree and the Ancient Greek Construction detectors ([ADR 0123](doc/adr/0123-constructions-are-a-derived-reading.md)) |
| [`idiom`](internal/idiom) | Dictionary-evidenced Idioms in an analysed sentence |
| [`analysisinsights`](internal/analysisinsights) | Coverage and threshold metrics for a learner and a Book |
| [`gdex`](internal/gdex) | GDEX-informed example-sentence scoring for German |
| [`sentencequality`](internal/sentencequality) | The sentence-quality gate and representative-sentence selection for Study material |
| [`dictionary`](internal/dictionary) | Read-only access to the dictionary index (Wiktionary, LSJ, Lewis & Short, idioms) |
| [`enrichment`](internal/enrichment) | Dictionary and LLM enrichment and the external-provider privacy boundary |
| [`cardpolicy`](internal/cardpolicy), [`sourceevidence`](internal/sourceevidence), [`studycard`](internal/studycard) | Each study language's card policy, the dictionary and passage evidence of source-evidence languages, and card text helpers |
| [`study`](internal/study) | Study: New-word batches, Study material and Review-context preparation and refresh, Study item persistence, Idioms |
| [`studyrules`](internal/studyrules) | Database-free Study rules: FSRS scheduling, Study reports, availability and dictionary pin |
| [`lemmareview`](internal/lemmareview) | The preview-and-confirm step for a Lemma correction or Occurrence exclusion, used by the remediation screen |
| [`bookcover`](internal/bookcover) | Cover normalization for pushed covers |
| [`auth`](internal/auth), [`webauth`](internal/webauth) | Local accounts, Argon2id passwords, sessions, Device and Calibre library credentials, and the kosync, KOReader and Calibre endpoints |
| [`webapp`](internal/webapp) | Handlers, templ views, styles, and static assets |
| [`jobstop`](internal/jobstop), [`txcleanup`](internal/txcleanup), [`reqtiming`](internal/reqtiming), [`checked`](internal/checked) | Shared helpers: shutdown-cancelled jobs, transaction rollback, request timing, integer conversions |
| [`jobqueue`](internal/jobqueue) | Shared River queue and kind names for `analysis` and `readingintent` |
| [`fixtures`](internal/fixtures) | In-memory data for the browser acceptance suite |
| [`storecontract`](internal/storecontract), [`testutil`](internal/testutil), [`testwrite`](internal/testwrite) | Test support: store contract scenarios run against both the PostgreSQL store and the fixtures, and shared test helpers |

The Python side is small: [`server.py`](nlp/src/mouseion_nlp/server.py) is the
model-free parent that serves gRPC, checks configured languages at startup and
manages the model process, [`model_process.py`](nlp/src/mouseion_nlp/model_process.py)
runs one language's models in a child process started on demand and stopped
when idle, [`producer.py`](nlp/src/mouseion_nlp/producer.py) maps Stanza output
to the Protobuf contract and applies the producer-side normalization,
[`model_config.py`](nlp/src/mouseion_nlp/model_config.py) selects models per
language, and [`provision.py`](nlp/src/mouseion_nlp/provision.py) downloads
them.

## Testing

| Layer | How it is tested |
| --- | --- |
| Domain and language logic | Go unit tests, including a shared parity fixture that keeps German normalization identical in the Go runtime and the Python dictionary-index builder |
| Persistence and jobs | Integration tests against real PostgreSQL via Testcontainers; each test gets its own database cloned from a migrated template, and tests run in parallel |
| NLP producer | pytest with fake pipelines, plus a reproducible precision measurement against real Stanza models ([evidence](doc/evidence/german-separable-verb-precision.md)) |
| Scripts | `node --test` over the static scripts (`make test-js`) |
| Plugins | pytest for the Calibre plugin; luacheck and busted for the KOReader plugin (`make koreader-plugin-check`) |
| Interface | Playwright against [`cmd/fixtureserver`](cmd/fixtureserver), an in-memory server with no database or NLP, in Chromium and WebKit, desktop and compact, light and dark ([ADR 0033](doc/adr/0033-browser-acceptance-harness.md)) |

See the [development guide](doc/development.md) for commands.
