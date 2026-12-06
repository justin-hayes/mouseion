# ADR 0149: An unchanged Library file joins the current content revision

Status: **Accepted; implemented (#3081, #3082); decision 5 extended by ADR 0162** · Date: 2026-11-30 ·
Author: Justin + OpenCode

Amends [ADR 0144](0144-push-from-calibre-and-serve-a-reading-feed.md)
decisions 5 and 7 (new bytes are always a new content revision) and
[ADR 0142](0142-record-the-catalog-file-document-digest.md) (a content revision
records one Document digest). Reuses the extraction identity of
[ADR 0103](0103-source-structure-and-poetry-evidence.md)'s Source structure
check. Leaves [ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md)
and [ADR 0127](0127-decision-carry-over-requires-the-same-extracted-unit-snapshot.md)
unchanged.

## Context

A push is idempotent on the file's SHA-256 (ADR 0144 decision 5), so any byte
change is a new content revision and a full EPUB preparation. Calibre rewrites
the package document (`content.opf`) of the EPUBs it keeps whenever their
metadata changes. The first push of *Der ferne Spiegel*, a Book already added
from Calibre-Web, differed from its Catalog file only in `content.opf`: every
XHTML document, the NCX, the stylesheet and the cover were byte-identical. It
still started a new content revision and a full reanalysis.

That costs more than NLP time. Lemma corrections and Occurrence exclusions carry
over only within one content revision and extracted-unit snapshot (ADR 0127),
so a metadata-only push silently leaves the learner's decisions on the old
analysis. KOReader progress anchors only to a report whose Document digest
equals the current revision's, and the positions it reports (xpointers) are
resolved against the revision's own XHTML markup. Under
[ADR 0147](0147-retire-opds-catalog-connections.md) every never-pushed Book is
prepared by pushing it from Calibre, so this happens once for each Book that
came from Calibre-Web.

## Decision

1. **An Unchanged Library file.** A pushed file is unchanged when both hold
   against the Book's current content revision:
   - extracting it gives the same extraction identity (the Source structure
     check's `ResultIdentity`: unit text, offsets, hrefs, properties,
     navigation labels, landmarks, structural roles and heading resets, under
     one schema version and structure convention); and
   - every content document that extraction reads (the spine's XHTML) is
     byte-identical to the revision's, so a device's xpointers resolve the same
     way in either file.

   Metadata, the cover, images, fonts and other files the extraction never
   reads do not count. A file whose markup was reformatted, by Polish books or
   Edit book for instance, is changed even when its text is not.
2. **Compared in EPUB preparation, under one contract.** The acquisition stage
   decides, because it already extracts the pending Library file before it
   writes anything. It extracts both the pending file and the current
   revision's stored Retained EPUB under the current extraction contract, so a
   snapshot made under an older contract never makes the file look changed. A
   pending Source structure update offer is unaffected. The push itself is
   unchanged: it stays cheap and still answers `new_file`.
3. **Only against a settled Book.** The comparison runs only when the Book has a
   published analysis matching its current content. While its preparation is
   queued, running or failed, a pushed file is prepared as before.
4. **The unchanged file joins the revision.** The Book keeps its content
   revision, published analysis, snapshot, decisions and Readings, and no
   analysis is submitted. The pushed file becomes the current Library file: it
   is served in the Reading feed and to Devices, and the file it replaces is
   superseded as before. The revision's Retained EPUB and content digest stay
   those of the file it was first imported from.
5. **A content revision holds a set of Document digests.** The revision accepts
   the Document digest of its Catalog file or first Library file, and of every
   Unchanged Library file that joined it. Progress anchoring and Document
   linking accept any digest in the set; positions are resolved against the
   revision's own markup, which decision 1 makes equivalent. A digest stays in
   the set after its file is superseded, so a copy already on a device keeps
   anchoring.
6. **Storage, expand then contract.** A new table holds each digest a revision
   accepts, with the owner, the revision, the digest and its origin (Catalog
   file or Library file). Existing `document_digest` values are copied into it
   by a separate data-only backfill. Readers then move to the table, and the
   column is retired by a later change.
7. **Changed text behaves as today.** A file that fails decision 1 is a new
   content revision with a full EPUB preparation, and decisions do not carry
   over across it. Remapping decisions across a text change stays rejected
   (ADR 0126).
8. **Visible only as a result line.** The preparation's `/jobs` result reads
   that the text is unchanged and the published analysis stays. There is no
   Book notice and no new UI pattern.
9. **Going forward only.** Books already re-prepared from a byte-different push
   keep the revisions they have; nothing merges them back.

## Alternatives considered

- **Compare file bytes (today).** Free, but nearly every first push of a
  Calibre-Web Book counts as changed, and so does every later Calibre metadata
  edit.
- **Compare the Retained EPUB digest.** It still includes `content.opf`, which
  Calibre rewrites.
- **Compare only the extraction identity.** Identical text with different
  markup would keep the revision while device xpointers point into markup it
  does not have, misplacing progress.
- **A new content revision declared equivalent to the old one.** Analysis runs,
  the staleness check, decision carry-over and Reading evidence are all keyed on
  the revision; each would need an equivalence rule.
- **Ignore an unchanged file.** The Calibre copy on a device would never anchor
  progress, and Calibre-side fixes such as the cover would never reach the
  Library file or the Reading feed.
- **A `text[]` column of digests.** It makes the revision's NULL-to-value
  immutability rule awkward and loses each digest's origin.

## Consequences

- Pushing a Calibre-Web Book once, as ADR 0147 requires, costs no reanalysis and
  loses no decisions when only metadata changed.
- A Book's current Library file may differ from the file its Retained EPUB was
  derived from, but only outside the documents the analysis and device
  positions read.
- The migration and backfill touch `source_content_revisions` readers, so they
  need the schema review ADR 0038 and ADR 0070 describe.
