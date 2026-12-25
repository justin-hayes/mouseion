# Mouseion

**A self-hosted reading environment for the languages of classical philology:
Ancient Greek and Latin, and German, French, Italian and Modern Greek.**

Mouseion takes in a learner's own books and curated classical texts, analyzes
each book linguistically, tells the learner how much of its vocabulary they have
retained, and teaches the words worth learning in Study, each in an example
sentence from the learner's own books. German, Italian, French and Modern Greek
are analyzed by the NLP service; Ancient Greek and Latin come from the curated
Classical catalog with their source annotation. Each language's literature is
worth reading for its own sake, and Mouseion is not a tool for constructing
scholarly editions
([ADR 0110](doc/adr/0110-philological-reading-competence-boundary.md)).

The name recalls the Mouseion of Alexandria, the scholarly community that housed
the Library.

![Reading for German, with the Current reading hero at the top and the Books grouped into Started and To Read below it, each with its cover; every To Read Book shows its Mature coverage.](doc/images/my-books.png)

*Reading: the Current reading hero, then the learner's Books by reading state,
with each To Read Book's Mature coverage.*

## Why

Reading literature in a foreign language becomes comfortable at roughly 95–98%
coverage of a text's running words. Below that, a learner either stops to look
words up constantly or reads graded material instead of the books they care
about. Generic frequency lists don't close that gap for a *specific* book, and
generic flashcard sentences say little about how a word is used in the text
being read.

Mouseion treats each book as a small corpus. It lemmatizes and parses the text,
measures coverage against the words the learner has retained (the Mature words
in Study), and orders new words by what the learner is reading, so the words
coming up in the current book come first. Study then reviews each word in the
sentences of the learner's own books, so studying a word means meeting it in
the context where it will be read.

## What it does

1. **Books in.** A Calibre plugin pushes books, with their EPUB and cover, from
   a learner's Calibre library into *Reading*; each Calibre library has its own
   revocable credential from the Devices page. The Classical catalog offers
   Ancient Greek and Latin Works from pinned, annotated sources. A new Book
   joins Reading as To Read and is prepared in durable background jobs, which
   the *Activity* page shows Book by Book.
2. **Analysis.** Selects the book's main text, lemmatizes, tags, and parses it
   with [Stanza](https://stanfordnlp.github.io/stanza/), and persists the
   normalized sentence and token stream with dependency relations, Multiword
   tokens and Named entities. A classical Book keeps its source's own
   annotation instead. Any Book's analysis can be downloaded as CoNLL-U.
3. **Reading.** One page at `/reading`, across every study language: the
   Current reading at the top, the Books that need attention, and every other
   Book under Preparing, Started, On hold, To Read or Read, each analysed Book
   with its Mature coverage; `?language=` narrows the book sections and their
   counts. The retired `/{language}/reading` and `/{language}/library`
   addresses redirect there. Study and Corpus keep their per-language
   addresses. The reading state is worked out from the learner's Devices: a
   Reading Book status starts a Book, On hold puts it aside, and Finished
   records it in the Reading history; the learner can also mark a Book
   previously read. It can order new words by what the learner is about to read
   ([ADR 0156](doc/adr/0156-reading-driven-new-words.md)) but never changes Study
   progress, scheduling or grading
   ([ADR 0153](doc/adr/0153-book-reading-state-is-a-projection.md)).
4. **Devices.** KOReader, signed in with a Device credential, sends its
   progress sync, and the Mouseion KOReader plugin reports Book statuses, page
   visits (Reading time), Highlights, dictionary Lookups, and the stretches of
   text the screen showed. Mouseion places them in the Book's sentences and
   counts the words met as Encounters. The Reading feed lets the Device sync
   the Books in Reading.
5. **Book detail.** Each Book's words by Study state with their Encounters, what
   was read, Reading time, Highlights and Lookups, and its analysis actions.
6. **Corpus and Concordance.** A keyword-in-context view of every occurrence of
   a lemma across the learner's analyzed Books, with the learner's own reading
   history for the word, and Sentence study of each occurrence's morphology,
   dependency relations and Constructions.
7. **Study.** Reviews vocabulary in context on a phone-first page, scheduled
   with FSRS: Today's graded reviews and new words in the daily plan, in every
   study language. Each introduction offers Again and Got it; Already known is
   retired (ADR 0202).
   New words come first from what the learner is reading, then by frequency
   across the Corpus. Study is the only measure of what the learner knows
   ([ADR 0136](doc/adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)).
   A learner who meets a wrong lemma while studying reports it and corrects it
   on the report's remediation screen.

## Screenshots

The screenshots below come from a real run of Mouseion's analysis on public-domain
German novels, not from mock data. The novels are pinned Project Gutenberg
editions, and every author died before 1956. The run pushes them the way the
Calibre plugin does and reports Book statuses the way the KOReader plugin does.
It is reproducible with `make screenshot-my-books`
([how to regenerate](doc/development.md#regenerating-screenshots)).

![The Book detail page of the Current reading, with its title, figures and a table of the Book's words by Study state.](doc/images/reading.png)

*Book detail: the Current reading's figures and its words by Study state.*

![Concordance of the forms of the German verb aufstehen across several analyzed Books, each occurrence shown in its sentence with a link to study it.](doc/images/concordance.png)

*Concordance: every analyzed occurrence of a lemma's forms across the learner's
Books, in context.*

![Sentence study of a sentence containing a form of aufstehen, with the complete text alternative open, listing each analyzed word's part of speech, analyzer and effective lemma, stored morphology, and dependency relation.](doc/images/sentence-study.png)

*Sentence study: each word's analysis, with the complete analyzer evidence in a
named disclosure.*

![Reading in the dark color scheme, showing the same Books and sections as the light view.](doc/images/my-books-dark.png)

*Reading in the dark color scheme, from the same run.*

## Language and text processing

The language-specific work lives in a Go core
([`internal/canonicalization`](internal/canonicalization),
[`internal/gdex`](internal/gdex)) and a Python NLP producer
([`nlp/`](nlp/src/mouseion_nlp)). Each behavior is specified in a feature
document and decided in an ADR. The
[linguistic design notes](doc/linguistics.md) explain them together, with
evaluation and known limitations:

- **Main-text selection.** EPUB 3 landmark declarations identify body matter
  and exclude front matter, bibliographies, indexes, and colophons from
  analysis. Notes and appendices are kept on purpose, and the selector falls
  back to the whole book rather than guessing
  ([spec](doc/features/main-text-selection.md),
  [ADR 0066](doc/adr/0066-main-text-selection-from-epub-structure.md)).
- **German separable verbs.** Detached particles are reattached to their verbs
  from dependency data, so *fängt … an* is counted as *anfangen*. A closed list
  of separable prefixes guards the reattachment, and its precision is
  [measured on Goethe's *Werther*](doc/evidence/german-separable-verb-precision.md)
  ([spec](doc/features/separable-verb-lemmatization.md),
  [ADR 0061](doc/adr/0061-german-separable-verb-lemmatization.md)).
- **Historical orthography.** Documented pre-1996 German ß spellings
  (*daß* → *dass*) map to their reformed lemmas without merging distinct lexemes
  ([ADR 0065](doc/adr/0065-german-pre-1996-sharp-s-canonicalization.md)).
- **Modern Greek.** The Greek Dependency Treebank models with a Greek-BERT
  parser, final-sigma canonicalization, expansion of contractions such as
  *στο*/*στην*, and noun gender
  ([research](doc/research/modern-greek-nlp.md),
  [ADR 0073](doc/adr/0073-modern-greek-language-support.md)).
- **Ancient Greek and Latin.** Classical Books are imported from pinned,
  treebank-annotated sources rather than analyzed by Stanza, keeping the
  source's native AGDT syntax, from which Sentence study names Constructions
  such as the genitive absolute
  ([ADR 0116](doc/adr/0116-classical-catalog.md),
  [ADR 0122](doc/adr/0122-ancient-greek-native-agdt-syntax.md),
  [ADR 0132](doc/adr/0132-classical-latin-from-opera-latina-adnotata.md)).
- **Example-sentence quality.** A deterministic rubric informed by
  [GDEX](https://github.com/zentrum-lexikographie/gdex) runs over the persisted
  parses. It rejects fragments without a finite verb and subject, then ranks
  candidates by clause position, deixis, named-entity density, and length
  ([spec](doc/features/sentence-quality-scoring.md),
  [ADR 0062](doc/adr/0062-derived-sentence-quality-scoring.md)).
- **Persisted corpus.** Analysis output is immutable, so concordance and
  grammar-aware queries never re-run NLP
  ([spec](doc/features/concordance-foundation.md),
  [ADR 0059](doc/adr/0059-persisted-normalized-corpus-for-concordance.md),
  [ADR 0060](doc/adr/0060-persist-dependency-parses.md)).
- **Dictionary evidence with provenance.** Glosses, gender, plurals, IPA, and
  principal parts come from a local dictionary index derived from
  [Kaikki](https://kaikki.org/) Wiktionary data, with LSJ for Ancient Greek and
  Lewis & Short for Latin. The index records its sources, pins, and licenses.
  LLM glosses are grounded in that evidence and the source sentence
  ([spec](doc/features/dictionary-gloss-enrichment.md),
  [ADR 0079](doc/adr/0079-contextual-glosses-require-llm.md)).
- **Learner corrections.** Corrections to analyzer lemmas are stored as an
  owner-scoped layer over the immutable analysis rather than edits to it
  ([spec](doc/features/study.md),
  [ADR 0081](doc/adr/0081-learner-owned-occurrence-lemma-corrections.md)).

## Architecture

```mermaid
flowchart LR
    browser[Browser] -->|HTML over HTTPS| proxy[Tailscale sidecar]
    proxy -->|HTTP| web
    subgraph go[Go web server]
        web[templ + htmx views] --> core[Domain core]
        river[River workers] --> core
    end
    core <-->|SQL| pg[(PostgreSQL<br/>learner state, corpus, jobs)]
    river -->|gRPC / Protobuf| nlp[Python NLP service<br/>Stanza]
    calibre[Calibre plugin] -->|push EPUB| web
    koreader[KOReader plugin<br/>on a Device] -->|progress, statuses,<br/>reading signals| web
    web -->|Reading feed| koreader
    core --> dict[(Dictionary index<br/>SQLite)]
    river -.->|optional| llm[OpenAI-compatible LLM]
```

- **Go core** owns the product logic: domain model, persistence, the reading
  state, vocabulary selection, sentence scoring, and Study scheduling. Python
  is used only where the NLP libraries require it
  ([ADR 0001](doc/adr/0001-go-core-python-nlp-service.md)).
- **Python NLP service** is a long-lived Stanza producer behind a versioned
  Protobuf contract ([`proto/`](proto/),
  [ADR 0011](doc/adr/0011-grpc-go-python-transport.md)). It also decides which
  languages are available ([ADR 0023](doc/adr/0023-nlp-capabilities.md)).
- **PostgreSQL** stores per-learner state, the normalized corpus, and the
  [River](https://riverqueue.com/) job queue, which runs acquisition,
  analysis, enrichment, Study material and Review-context preparation, and
  the placing of Device reports in the text, without a separate broker
  ([ADR 0010](doc/adr/0010-river-job-queue.md)).
- **Web interface** is server-rendered with [templ](https://templ.guide/) and
  enhanced with [htmx](https://htmx.org/). Core workflows also work without
  JavaScript.
- **Device protocols** take a revocable Device or Calibre library credential,
  never the learner's password: KOReader's progress sync, the KOReader
  plugin's own endpoints, the Calibre push, and the Reading feed, an OPDS
  catalog the Device syncs
  ([ADR 0143](doc/adr/0143-device-credentials-and-the-koreader-integration.md),
  [ADR 0144](doc/adr/0144-push-from-calibre-and-serve-a-reading-feed.md)).

[ARCHITECTURE.md](ARCHITECTURE.md) covers the analysis and Study pipelines,
background jobs, the data model, and a map of the code.

## Engineering practices

- **Architecture decision records** in [`doc/adr/`](doc/adr/), each file carrying
  its own status; `make adrs` lists them, current decisions first. Superseded
  decisions are kept and linked to the decisions that replaced them.
- **A domain glossary** ([`CONTEXT.md`](CONTEXT.md)) used consistently in code,
  interface, and documentation.
- **Tests at every boundary.** Go unit tests, run in parallel; PostgreSQL
  integration tests on per-test cloned databases with Testcontainers; pytest
  for the NLP producer and the Calibre plugin; busted for the KOReader plugin;
  JavaScript unit tests; and a Playwright suite over a deterministic in-memory
  server, run in Chromium and WebKit across desktop and compact viewports in
  light and dark schemes.
- **Generated code checked in CI.** templ views, Protobuf and
  [sqlc](https://sqlc.dev/) output, and the compiled stylesheet are regenerated
  in CI and must match the committed files. CI also fails on code no `main`
  package reaches and runs `govulncheck`. Toolchains and dependencies are
  pinned.
- **Schema governance.** An immutable baseline migration, with explicit review
  for consequential schema changes
  ([ADR 0038](doc/adr/0038-schema-change-governance.md),
  [ADR 0070](doc/adr/0070-migration-and-documentation-reboot.md)).

## How this project is built

Mouseion is also an experiment in agent-driven software development, and
part of its purpose was to learn how to do that well. I own the product
direction, the domain model, and the architecture decisions. Coding agents
implement against them through issues and pull requests, under explicit review
gates:

- Accepted ADRs and feature documents set the scope for each change, and
  [`CONTEXT.md`](CONTEXT.md) fixes the vocabulary.
- Every change goes through a pull request with required CI checks.
- `CODEOWNERS` requires human review for anything touching security, data
  integrity, build trust, or deployment: workflows, migrations, authentication,
  dependency manifests, containers, and quality-gate configuration and process
  documents ([autonomous change policy](doc/autonomous-change-policy.md)).
- Agent-facing conventions are kept in the repository
  ([`AGENTS.md`](AGENTS.md), [`doc/agents/`](doc/agents/)).

Many commits are therefore authored by an agent account. The decision records
and their revision history show how the design evolved and why.

## Getting started

Mouseion runs as three processes: PostgreSQL, the NLP service, and the web
server. The quickest path is Docker Compose, which puts a Tailscale sidecar in
front of the web server so it is served over HTTPS on your tailnet:

```sh
cp .env.example .env   # set a strong MOUSEION_DB_PASSWORD, TS_AUTHKEY, and MOUSEION_PUBLIC_URL
docker compose up -d --build
```

The sidecar joins your tailnet as `mouseion` (enable MagicDNS and HTTPS
certificates in the tailnet first), obtains a `ts.net` certificate, and serves
`https://mouseion.<tailnet>.ts.net`; the web container publishes no host port.
Then open `https://mouseion.<tailnet>.ts.net`. A fresh installation creates the
first account at sign-in. The first start downloads the Stanza models for
German, Italian, Modern Greek, and French, and the Greek BERT model the Modern
Greek parser uses, into Docker volumes.

- [Operations guide](doc/operations.md): configuration, language models, the
  dictionary index, and maintenance.
- [Development guide](doc/development.md): toolchain, tests, generated code, and
  conventions.
- [Documentation index](doc/README.md): where to start reading.

## Status

Mouseion is a personal project in active use. It is built for a small,
trusted, self-hosted deployment reachable only over a private network such as
a Tailscale tailnet, over HTTPS ([ADR 0009](doc/adr/0009-home-lab-auth-corpus-isolation.md),
[ADR 0201](doc/adr/0201-mouseion-is-served-over-https.md)).
It is not hardened for public internet exposure; see [SECURITY.md](SECURITY.md).
German, Italian, French, and Modern Greek are the supported analysis languages;
Ancient Greek and Latin are read from the Classical catalog.
This is a personal project and is not seeking outside contributions.

## Citation

Version 2.0.0 is archived on Zenodo with the DOI
[10.5281/zenodo.24823918](https://doi.org/10.5281/zenodo.24823918), and
version 1.0.0 with
[10.5281/zenodo.23268985](https://doi.org/10.5281/zenodo.23268985). To cite
Mouseion in general, use the concept DOI
[10.5281/zenodo.23268984](https://doi.org/10.5281/zenodo.23268984), which always
resolves to the latest version. [CITATION.cff](CITATION.cff) has the metadata.

## License

Copyright © 2026 Justin Hayes.

Mouseion is free software: you can redistribute it and/or modify it under the
terms of the [GNU Affero General Public License, version 3](LICENSE)
(`AGPL-3.0-only`). If you run a modified version as a network service, the AGPL
requires you to offer its users the corresponding source.

Bundled third-party assets keep their own licenses, recorded beside them in
[`internal/webapp/static/vendor/`](internal/webapp/static/vendor/): htmx under
0BSD, and Literata and Commissioner under the SIL Open Font License. The
compiled stylesheet includes output of Tailwind CSS and daisyUI, both under MIT,
which are used only at build time. The optional dictionary index is not
distributed with the source. It is published separately as the
`ghcr.io/justin-hayes/mouseion/dictionary` image with its attribution and
licence texts, and holds Wiktionary-derived data under CC BY-SA 4.0 / GFDL and
LSJ and Lewis & Short data under CC BY-SA 4.0, as described in the
[operations guide](doc/operations.md#dictionary-index) and
[ADR 0211](doc/adr/0211-dictionary-publication-rights.md).

The language models, treebanks, dictionaries and texts a deployment provisions
or imports are not covered by the AGPL and keep their own terms. Some are
non-commercial, including models in the default warm set. The
[third-party data register](doc/third-party-data.md) lists each one.
