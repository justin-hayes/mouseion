# mouseion — Product Summary

## What it is

Mouseion is a self-hosted web application that builds the polyglot reading ability classical philology requires: Ancient Greek and Latin, and German, French, Italian and Modern Greek. It treats each language's literature as worth reading for its own sake. It is neither a reader nor a tool for constructing scholarly editions; its learner surfaces are Study, Concordance and Sentence study ([ADR 0110](adr/0110-philological-reading-competence-boundary.md)). Latin is direction, not yet supported.

It receives a learner's Books in Reading from their Calibre library or from the Classical catalog, acquires content when a Book is added as To Read, analyzes declared main text when EPUB structure identifies it (otherwise the complete snapshot), explains current evidence, and teaches the vocabulary of the Books in Reading in [Study](features/study.md), its only vocabulary workflow. It is multi-user: books, Study progress, reading history, Calibre library credentials and Devices belong to each learner. There is no active in-application administrator role. A fresh installation allows first-account onboarding; once an account exists, users enter through normal login.

## Current learner-facing organization

The authenticated shell has four primary destinations, in this order:
**Reading** at `/reading`, **Study** at `/study`, whose
tab opens the [Study overview](features/study.md) of every study language and
shows the number of reviews still due on the current Study day across every
language Study serves that is not Paused (each language's Today stays at `/{language}/study`),
**Corpus** at `/{language}/corpus` (which opens
Concordance at `/{language}/corpus/concordance`) and **Catalog** at `/catalogs`.
The retired `/{language}/reading` and `/{language}/library` addresses redirect
to `/reading` with their language as the filter, and the old `/vocabulary/...`
addresses redirect to Corpus with their query intact.
Catalog browses the Classical catalog through one search and language filter.
The retired `/catalogs/sources` and `/connections` addresses redirect to Calibre
library settings on `/devices`. Reading is the sole browse surface for Books,
and a learner's own books arrive by Calibre push (ADR 0144, ADR 0147).
The upstream catalog browser is retired. `/` redirects to Reading.

Reading (formerly My Books) is one page at `/reading` across every study
language ([ADR 0136](adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md),
[ADR 0155](adr/0155-reading-spans-all-study-languages.md)): the one Current
reading at the top with its coverage, then **Needs your attention** (every Book
that needs action, with its one main action), a notice of optional Updates, and
the Preparing, Started, On hold, To Read and Read sections for every language.
A language filter and a segmented status filter (All, Needs action, Preparing)
narrow the book sections and their counts, though Needs your attention stays
cross-language. A Book's bucket follows its latest reading event, and a
completion records independent Read history and changes no vocabulary. To Read
can optionally be sorted by Mature coverage.
Every Book has a detail page at `/books/{id}` that hosts its analysis actions
and a read-only list of its words by Study state. The retired Reading page's
addresses (`?reading={bookID}`, `reading/switch`) redirect to Reading or to the
Book's detail page. A Book's reading state is a projection of the learner's
assertions and its Devices' signals ([ADR 0153](adr/0153-book-reading-state-is-a-projection.md)): a
Device's Reading status starts a Read Book again, and no in-app action does.
See the [Reading workflow specification](features/reading-workflow.md) and
[ADR 0078](adr/0078-book-dispositions-and-current-reading.md), as amended by ADR
0136. [ADR 0072](adr/0072-goal-owned-vocabulary-and-journey-forecast.md) is
historical and documents the retired Goal/ordered-Journey model.

The Catalog at `/catalogs` holds only the Classical catalog; OPDS catalog connections and their synchronization are retired (ADR 0147). Book preparation (acquisition and analysis) is shown on the Activity page at `/activity`, which replaced `/jobs`.

Study languages are derived from the distinct normalized language tags of the
learner's active chosen-language Books; there is no study-language preference or
Settings destination. The learner's **active study language** is a stored context
pointing into that derived set: it scopes Reading browse and search, Study,
and Corpus through a shell-level switcher; current reading is one Book per
study language (ADR 0050/0051). Study progress is owner-scoped and
language-scoped; there is no Known vocabulary and no known-vocabulary import
(ADR 0092, ADR 0136). The retired `/known-vocab` and
`/vocabulary/import` routes return 404, and `/settings` redirects to Reading.
When NLP capability discovery is degraded, the shell keeps derived languages
legible from stored display names.

## Study is the only vocabulary workflow

[ADR 0136](adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)
serves two related goals of the learner: to read particular works, and to build
general comprehension of a language. At one cutover it made
[Study](features/study.md) the only vocabulary workflow:

- Known vocabulary, the current-reading snapshot, Reserved vocabulary and the
  Anki Prepared deck are retired, and there is no Anki export. Knowledge means a
  Mature word in Study. When Study introduces a word, the learner answers
  **Again** or **Got it**; **Already known** is retired ([ADR
  0202](adr/0202-already-known-is-retired.md)), and every Known word became
  Already-known Study progress at the cutover.
- A Book's coverage counts Mature words, with in-study coverage as a second
  figure.
- The Corpus is the analysed Books in Reading. All of its Books contribute to
  the frequency order for new words, after the reading tiers of ADR 0156; a
  Book's reading state never changes what is known or scheduled.
- The separate Reading page merged into My Books (since renamed Reading), and finishing a Book records history only.
- Fixes to analysis start only from a Wrong-word Study report, on its
  remediation screen. Lemma review flags, suggestions and the Book-scoped queue
  are retired.

## Feature specifications

- [Analysis Insights](features/analysis-insights.md) — learner-facing coverage, threshold, and difficulty information after book analysis.
- [EPUB Analysis Scope — Phase 1](features/epub-analysis-scope.md) — preserves ordered EPUB units, stable identity, provenance, and navigation data for analysis.
- [Main text selection](features/main-text-selection.md) — derives the analyzed main-text run from declared EPUB structure with a whole-snapshot fallback.
- [Language Support](features/language-support.md) — capability-driven German, Italian, French, and Modern Greek analysis, deployment, and end-to-end validation.
- [Catalog Sync](archive/features/catalog-sync.md) — **retired by ADR 0147**: metadata-first reconciliation from learner-owned OPDS catalogs.
- [Reading Collection Browsing](features/collection-browsing.md) — the Reading row list, Book state groups, filter and text search scoped to the active study language.
- [Book Covers](features/book-covers.md) — covers from the Calibre push, Title plates where no cover exists, and their thumbnails in Reading; Catalog-entry cover retrieval is retired (ADR 0147).
- [Study](features/study.md) — the only vocabulary workflow: Today's graded reviews with Mature reviews rotating Review contexts, new words in the daily plan introduced with Again or Got it, Study reports and their remediation screen, and the Corpus and reading signals that choose new words.
- [Language Mode](features/language-mode.md) — the active study language scopes the shell, Reading, Study, and Corpus.
- [Reading workflow](features/reading-workflow.md) — Reading with the Current reading hero, Needs your attention, the Started, On hold, To Read and Read buckets, completion history, the Device-supplied Reading position and the Book detail page.
- [Recognition-card sentence presentation](archive/features/recognition-card-sentence-presentation.md) — **retired at the Study cutover (ADR 0136)**: the Anki card presentation of a complete bolded source sentence.
- [Durable prepared-deck translation](archive/features/durable-prepared-deck-translation.md) — **retired at the Study cutover (ADR 0136)**: resumable manifests and atomic finalization for prepared decks.
- [Prepared-deck rendering and presentation versioning](archive/features/prepared-deck-rendering.md) — **retired at the Study cutover (ADR 0136)**: the frozen deck specification and presentation versions.
- [OpenAI Batch API for prepared-deck translation](archive/features/openai-batch-translation.md) — **retired at the Study cutover (ADR 0136)**: durable asynchronous Batch translation for prepared decks.
- [Fast user-facing prepared-deck translation](archive/features/fast-user-facing-translation.md) — **retired at the Study cutover (ADR 0136)**: bounded standard translation for prepared decks.
- [LLM sense selection and fallback gloss](features/llm-sense-selection.md) — historical consented sense-selection path; replaced for new decks by contextual gloss preparation.
- [Contextual gloss preparation](features/contextual-gloss-preparation.md) — LLM-required contextual glosses grounded in versioned Wiktionary/Kaikki evidence and sentence context; replaces the optional sense-selection path for new decks. Multi-source expansion is canceled.
- [Concordance Foundation](features/concordance-foundation.md) — persists the normalized sentence/token corpus at analysis time so a future book- and study-language-scoped concordancer can query occurrences without re-running NLP.
- [Dependency Parse Foundation](features/dependency-parse-foundation.md) — persists each token's dependency relation and head at analysis time and extends the concordance query layer with grammar-aware role and dependents queries; the data prerequisite for deterministic sentence-quality scoring.
- [German separable-verb lemmatization](features/separable-verb-lemmatization.md) — reattaches German separable particles to verb lemmas in the NLP producer so vocabulary identity is the full lexeme, and excludes particles from content-word candidates.
- [Sentence-quality scoring](features/sentence-quality-scoring.md) — a deterministic GDEX-informed rubric computed at export time over the persisted corpus: a finite-verb-and-subject knock-out plus gradual ranking (subordinate-clause placement, deixis, entity density, length).
- [Dictionary gloss and morphology enrichment](features/dictionary-gloss-enrichment.md) — a built-in dictionary provider over a build-time-derived SQLite index (Wiktextract/Kaikki) supplying consent-free, deterministic English glosses and morphology (article, gender, plural) for German, Italian, and Modern Greek.
- [Vocabulary Browse and Concordance](features/vocabulary-browse-and-concordance.md) — **accepted; implemented**: the Corpus Vocabulary view across Books, Book detail's Study-state word summary with links into Vocabulary, and corpus-wide Concordance and Sentence study.
- [Ancient Greek syntax and constructions](features/ancient-greek-syntax-and-constructions.md) — **accepted; implemented**: stores native AGDT syntax for Classical Greek Books, identifies six constructions in Sentence study with Mouseion-written concept notes and Smyth 1920 citations, stays silent where precision falls below the bar, and lists construction parallels in Concordance by Book, author and other authors.
- [Reading-owned Book vocabulary](archive/features/reading-owned-book-vocabulary.md) — **retired at the Study cutover (ADR 0136)**: the frozen Current-reading snapshot and Book-deck preparation; [ADR 0085](adr/0085-reading-owned-book-vocabulary.md) and [ADR 0090](adr/0090-library-total-book-vocabulary-selection.md) are amended.
- [Learner review of analyzer lemmas](archive/features/lemma-review-and-correction.md) — **retired at the Study cutover (ADR 0136)**: the Book-scoped Lemma review page, flags and suggestions; a correction now starts only from a Wrong-word Study report ([Study](features/study.md)), and the analyzer evidence remains immutable.
- [Idiom cards](archive/features/idiom-cards.md) — **retired at the Study cutover (ADR 0136)**: Idiom cards in the Prepared deck; an Idiom is now a Study item ([ADR 0137](adr/0137-idioms-are-study-items.md)), and its detection is described in [Study](features/study.md#idiom-detection).

Retired feature records are preserved under [`doc/archive/features/`](archive/features/).

## Current pipeline

1. **Books enter Reading** — a Book reaches Reading in one of two ways: the learner pushes it, with its EPUB and cover, from a Calibre library through the Calibre plugin and that library's revocable credential ([ADR 0144](adr/0144-push-from-calibre-and-serve-a-reading-feed.md)), or adds a Classical work from the Catalog at `/catalogs`, which holds only the Classical catalog ([ADR 0147](adr/0147-retire-opds-catalog-connections.md)). Either way Add creates a To Read Book; the Catalog's I've read this records a Previously read Book instead. The resulting chosen-language Books derive the learner's study-language set.
2. **Preparation** — every Book in Reading is prepared, whatever its reading state: Mouseion acquires the current EPUB when needed and ensures one analysis for the current content revision, selecting declared main text when safe and otherwise using the complete snapshot. Adding a Book submits its preparation, and a catch-up at startup prepares any Book in Reading whose analysis is not in effect (ADR 0153). Progress and failures are shown on the Activity page.
3. **Analysis and evidence** — observe asynchronous analysis producing an immutable completed corpus, then inspect current evidence from Reading and the Book's detail page. Reading state follows Device facts: a Reading Book status starts a Book, On hold moves it aside, and a Finished status records a completion. Prior runs remain operational history.
4. **Vocabulary identity** — project each analyzed occurrence onto its effective vocabulary identity, with the learner's corrections applied; every eligible content-word lemma counts, including lemmas occurring once, while proper names, punctuation, and function words do not. The projection persists no candidate rows (ADR 0136).
5. **Coverage** — a Book's coverage is the share of its analyzable tokens whose effective vocabulary identity is Mature in Study, with in-study coverage as a lighter second figure. Confirmed Lemma corrections apply and excluded occurrences stay in the total. The Vocabulary coverage band, Analysis Insights and Reading all read it.
6. **Study** — new words are drawn from the Corpus, the analysed Books in Reading in the study language: the reading-driven tiers (upcoming in the Current reading and looked up, upcoming in the Current reading, upcoming in another Started Book, repeatedly looked up) and finally frequency across all of them (ADR 0156). Study material is prepared one word at a time by River jobs, from current evidence with the learner's corrections applied, and is reviewed in [Study](features/study.md): Today's graded reviews (Mature words rotate Review contexts, ADR 0157) and new words in the daily plan (each answered **Again** or **Got it**; **Already known** is retired, ADR 0202). A wrong word is reported there and fixed on the report's remediation screen.

There is no frozen snapshot, no Reserved vocabulary, no Prepared deck and no Anki export. Their tables were dropped after the Known-to-Study backfill had run and been checked (#2746).

## Current stack

- **Go core:** domain logic, PostgreSQL persistence, imports, coverage selection, sentence selection, Study scheduling, and the web/River worker process.
- **Python/Stanza gRPC service:** long-lived, ingest-time linguistic analysis behind a versioned Protobuf contract; authoritative for advertised language and feature capabilities.
- **PostgreSQL:** application data, per-user learning state, Calibre library and Device credentials, and River jobs.
- **Web application:** server-rendered Templ views enhanced with HTMX and styled by Mouseion's shared design system.
- **Deployment:** three processes—PostgreSQL, the Python NLP gRPC service, and the Go web application with River workers.

## Architecture decision records

Each decision is an Architecture Decision Record in [`adr/`](adr/), and its title
line and `Status:` line are the record's index entry: superseded decisions are
kept and name the decision that replaced them. `make adrs` lists every decision
with its status, current decisions first.

## Deployment and operations

Mouseion runs as three processes: PostgreSQL, the Python NLP gRPC service, and
the Go web application with River workers. The [operations guide](operations.md)
covers Compose and manual setup, configuration, NLP model provisioning, the
dictionary index, and maintenance commands; the
[development guide](development.md) covers building and testing.

The v1 service is intended for a private deployment reachable only over
Tailscale ([ADR 0009](adr/0009-home-lab-auth-corpus-isolation.md)). Mouseion
does not expose open registration or an open/closed registration setting.
Language availability is discovered from the running NLP service; it is not
configured as a separate application-managed resource. See
[documentation governance](documentation-governance.md) for the boundary
between this present-state summary, ADRs, and feature documents.
