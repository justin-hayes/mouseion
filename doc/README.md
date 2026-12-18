# Mouseion Documentation

## Start here

1. [README](../README.md) — what Mouseion is and why it exists.
2. [Architecture](../ARCHITECTURE.md) — processes, the analysis and Study
   pipelines, background jobs, the data model, and a code map, with diagrams.
3. [Linguistic design notes](linguistics.md) — how the text is selected and
   annotated, what counts as a word, how coverage, vocabulary, and example
   sentences are chosen, and how the results are evaluated.
4. [Product summary](product.md) — the current pipeline and stack.
5. [Domain glossary](../CONTEXT.md) — the vocabulary used consistently in code,
   interface, and documentation (Book, Reading, Current reading, Device,
   Study, Mature, Corpus, Concordance, and so on).

## Decisions worth reading first

Mouseion records its consequential decisions as
[Architecture Decision Records](adr/). They are written with context, the
alternatives considered, and consequences, and later decisions amend earlier
ones rather than rewriting them. A short path through the most representative:

**Text and language processing**

- [ADR 0066](adr/0066-main-text-selection-from-epub-structure.md) — identify a
  book's main text from declared EPUB structure, with a fail-safe fallback.
- [ADR 0059](adr/0059-persisted-normalized-corpus-for-concordance.md) and
  [ADR 0060](adr/0060-persist-dependency-parses.md) — persist the normalized
  token stream and dependency parses so the corpus can be queried without
  re-running NLP.
- [ADR 0061](adr/0061-german-separable-verb-lemmatization.md) — reattach German
  separable-verb particles so vocabulary identity is the full lexeme.
- [ADR 0065](adr/0065-german-pre-1996-sharp-s-canonicalization.md) — canonicalize
  documented pre-1996 German ß spellings without collapsing distinct lexemes.
- [ADR 0073](adr/0073-modern-greek-language-support.md) — Modern Greek with
  per-language model selection and Greek canonicalization.
- [ADR 0062](adr/0062-derived-sentence-quality-scoring.md) — GDEX-informed
  example-sentence scoring over the persisted corpus.
- [ADR 0081](adr/0081-learner-owned-occurrence-lemma-corrections.md) — learner
  corrections layered over immutable analyzer output.
- [ADR 0116](adr/0116-classical-catalog.md),
  [ADR 0122](adr/0122-ancient-greek-native-agdt-syntax.md) and
  [ADR 0132](adr/0132-classical-latin-from-opera-latina-adnotata.md) — a
  curated Classical catalog of Ancient Greek and Latin texts, imported with
  their source annotation and native AGDT syntax.
- [Basic poetry support](features/basic-poetry-support.md) and
  [ADR 0103](adr/0103-source-structure-and-poetry-evidence.md) — accepted,
  implementation-pending source-line and structural-role evidence, adopted
  explicitly without rewriting existing analysis evidence.

**Study and reading**

- [ADR 0136](adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md) —
  Study replaces Known vocabulary and the Prepared deck: knowing a word means it
  is Mature in Study.
- [ADR 0141](adr/0141-boosts-order-new-words-the-current-reading-is-a-focus.md)
  — Boosts order new words; the Current reading no longer affects Study.
- [ADR 0143](adr/0143-device-credentials-and-the-koreader-integration.md) and
  [ADR 0144](adr/0144-push-from-calibre-and-serve-a-reading-feed.md) — Device
  and Calibre library credentials, the KOReader integration, Calibre push, and
  the Reading feed.
- [ADR 0151](adr/0151-a-reading-position-comes-only-from-devices.md) and
  [ADR 0152](adr/0152-read-spans-come-only-from-what-a-screen-showed.md) — a
  Reading position comes only from Devices, and a Read span only from what a
  screen showed.
- [ADR 0153](adr/0153-book-reading-state-is-a-projection.md) — a Book's
  reading state is a projection of learner assertions and Device signals.
- [ADR 0147](adr/0147-retire-opds-catalog-connections.md) — OPDS catalog
  connections are retired; a learner's own books arrive by Calibre push.

**System architecture**

- [ADR 0001](adr/0001-go-core-python-nlp-service.md) and
  [ADR 0011](adr/0011-grpc-go-python-transport.md) — a Go core with Python NLP
  behind a typed gRPC boundary.
- [ADR 0010](adr/0010-river-job-queue.md) — durable background work in
  PostgreSQL with River instead of a separate broker.
- [ADR 0023](adr/0023-nlp-capabilities.md) — the NLP service is authoritative
  for which languages and features exist.
- [ADR 0070](adr/0070-migration-and-documentation-reboot.md) — consolidating
  migration history and documentation into a present-state baseline.
- [ADR 0201](adr/0201-mouseion-is-served-over-https.md) — Mouseion is served
  over HTTPS by a TLS proxy on the tailnet, a prerequisite for the
  [Installed app](features/installed-app.md).

## Guides

- [Operations guide](operations.md) — running, configuring, and maintaining an
  installation, including connecting [KOReader](operations.md#koreader) and
  [Calibre](operations.md#calibre).
- [Development guide](development.md) — toolchain, tests, generated code, and
  conventions.
- [Browser acceptance suite](../e2e/README.md) — the Playwright harness.

## Reference

| Directory | Contents |
| --- | --- |
| [`adr/`](adr/) | Architecture decision records; each file's title and `Status:` line are its index entry, listed with `make adrs`. |
| [`features/`](features/) | Feature specifications: behavior, motivation, and scope. |
| [`design/`](design/README.md) | Design principles, design system, information architecture, and workflows; [`design/redesign/`](design/redesign/README.md) holds the dated "Lesepult" redesign handoff the current interface implements. |
| [`research/`](research/) | Source surveys, for example [Modern Greek NLP options](research/modern-greek-nlp.md). |
| [`evidence/`](evidence/) | Reproducible measurements, for example [German separable-verb precision](evidence/german-separable-verb-precision.md). |
| [`reviews/`](reviews/) | Quality reviews of model-assisted features. |
| [`agents/`](agents/) | Conventions for the coding agents that implement changes: the issue tracker, triage labels, domain docs, and assertion and cleanup conventions; see the [autonomous change policy](autonomous-change-policy.md). |
| [`archive/`](archive/) | Retired feature documents and dated operational records. |

[Documentation governance](documentation-governance.md) explains where each kind
of document lives and which source is authoritative.
