# Main text selection for EPUB analysis

Status: Implemented · Date: 2026-09-14

## Problem

The whole-book analysis policy ([ADR 0047](../adr/0047-acquisition-folded-into-analysis.md))
sends every readable unit of the acquired EPUB to NLP. Ancillary units — declared
front matter and terminal reference material such as a bibliography, index, or
glossary — inflate the coverage denominator and recurring-vocabulary counts and
consume analyzer time without representing the work being read.

## Goal

Identify the Book's **main text** from declared EPUB structure so that analysis
processes the body of the work, while never dropping body text on a guess. When
structure cannot identify the main text, an already-admitted snapshot is
analyzed whole exactly as today; a push of a new file without a Main text
decision is refused unless the learner confirms the whole file (ADR 0205
§§2–4). A distributor's published packaging convention can also be
recognised: Project Gutenberg header, licence and post-licence text is excluded
from analysis ([ADR 0108](../adr/0108-distributor-text-excluded-from-analysis.md)).
A recognised producer Markup convention may likewise declare readable units
Ancillary text, which main-text selection removes wherever they fall
([ADR 0203](../adr/0203-markup-conventions-declare-ancillary-text.md)). The
decision and its rationale are recorded in
[ADR 0066](../adr/0066-main-text-selection-from-epub-structure.md),
[ADR 0108](../adr/0108-distributor-text-excluded-from-analysis.md), and
[ADR 0203](../adr/0203-markup-conventions-declare-ancillary-text.md).

## Non-goals

- A learned or title/text-similarity classifier. The retired
  `mouseion-epub-structure` classifier (ADR 0039) is not revived.
- Learner-facing selection, review, or override controls.
- Persisting the selection decision as part of the extracted-unit snapshot; the
  snapshot stays complete and immutable, while a matched convention's Ancillary
  declarations are recorded on its units at extraction (ADR 0203 §3).
- EPUB 2 `guide` support. Calibre's Upgrade book internals carries `<guide>` entries into EPUB 3 landmarks (`text` → `bodymatter`), and in a survey of stored EPUB 2 Books no `<guide>` declared a useful main-text start (#4292, #4293).
- Rewriting existing analyses (see Rollout).

## Structure inputs

Selection reads only provenance the extractor already persists on each readable
unit: the EPUB 3 landmark `epub:type` tokens resolved to the unit
(`landmark_types`), the manifest id (`manifest_id`), the unit text, and for a
snapshot extracted under a matched producer Markup convention the unit's
recorded Ancillary declaration (`convention_ancillary`, ADR 0203 §3). The
extractor already excludes `linear="no"`, `nav`, non-XHTML, and empty resources,
and discards href fragments, so every decision is made over whole readable units
in spine order.

The landmark rules read only `landmark_types`. Landmarks are EPUB 3
structure: an EPUB 2 package's navigation landmarks are ignored and its
`<guide>` is not read (ADR 0205 §3); an EPUB 2 file is admitted for analysis
only as recognised or confirmed. The Project Gutenberg rule reads
`manifest_id` and the fixed marker lines in unit text; it never infers from the
meaning of other text. The convention rule reads only `convention_ancillary`,
which the matched convention recorded from its declared markup classes at
extraction; selection never reads the EPUB or markup classes itself.

## Algorithm (`selection-maintext-landmarks-v1`)

- **Back-matter-class token**: one of `backmatter`, `bibliography`, `index`,
  `glossary`, `colophon`. `appendix`, `notes`, and `endnotes` are deliberately
  excluded; they are frequently desired learner content.
- **Body start `S`**: the single unit whose `landmark_types` contains one
  `bodymatter` declaration. Two `bodymatter` landmarks are ambiguous even when
  they point at fragments of the same readable document (ADR 0205 §4).
- **Back-matter start `E`**: the first unit at or after `S` whose
  `landmark_types` contains any back-matter-class token; if none, the end of the
  unit list.
- **Main text**: the units with order in `[S, E)`.
- **Ancillary text**: the units with order in `[0, S)` and `[E, len)`.

Token matching is case-insensitive.

## Project Gutenberg Distributor text (`selection-distributor-gutenberg-v1`)

**Distributor text** is text a distributor wraps around the work, recognised
only from that distributor's published packaging convention. Project Gutenberg is
the only recognised convention.

A snapshot follows the convention only when all of these hold:

- exactly one readable unit has manifest id `pg-header`;
- exactly one `*** START OF THE PROJECT GUTENBERG EBOOK … ***` line occurs in
  the snapshot, and it is in the `pg-header` unit;
- exactly one `*** END OF THE PROJECT GUTENBERG EBOOK … ***` line occurs in the
  snapshot, after the START line, in the same unit or a later one.

The `pg-footer` manifest id is not required: the END line's unit is recognised by
its text, so a licence unit with a generic manifest id still counts.

When recognised, these are excluded:

- in the `pg-header` unit, everything up to the end of the START line;
- in the END line's unit, everything from the start of the END line;
- every readable unit after the END line's unit, whole.

Unit text is never altered. The header and END units are still submitted to the
analyzer unchanged, and every sentence whose span overlaps Distributor text is
dropped before tokens, lemmas, statistics, and the artifact are derived. A
sentence crossing a marker line is dropped. Source locations of retained
sentences are identical to a whole-book analysis.

When a `bodymatter` landmark also applies, Distributor text is removed from the
landmark-selected run. If recognition fails for any reason — no `pg-header`, a
missing or repeated marker, END before START, or START outside `pg-header` —
nothing is recognised and selection is exactly the landmark rule above.

## Convention-declared Ancillary text (`selection-convention-v1`)

A recognised producer Markup convention may declare whole readable units
**Ancillary text** when its markup classes satisfy the convention's unit rule
(ADR 0203 §2–§3). Extraction records that declaration on each extracted unit as
`convention_ancillary`; the base convention records none, and a unit not so
declared reads as not ancillary.

Main-text selection removes every unit recorded as `convention_ancillary`
wherever it falls in the spine, after landmark selection and alongside the
Distributor whole-unit exclusions. Distributor trimmed ranges are unchanged and
still apply inside the remaining units. A snapshot that records no Ancillary
unit selects exactly as it did before this rule existed. When the convention
excludes nothing, the existing selection identities are unchanged.

## Fail-safe

The fail-safe applies after all exclusions (landmark, Distributor and
convention). If any of the following holds, there is no identified main text and
every unit is analyzed under the default identity:

- no unit carries `bodymatter`; or
- more than one `bodymatter` landmark is declared, including two on one unit; or
- the back-matter start is the body start (an empty main-text run); or
- nothing would remain selected after the convention and Distributor
  exclusions.

When the last case occurs, the whole snapshot is selected and nothing is
reported as excluded by the convention, so the configuration identity falls back
to `selection-default-v1`.

Ambiguity is judged only over emitted units: a landmark whose target did not
survive extraction is not visible and is not by itself a trigger. Fragments are
discarded at extraction, so a boundary that pointed into a document is treated as
that whole document. This can include a document's leading ancillary text (a
false negative) but never drops a later body document (a false positive).

## Analysis identity

Selection is derived, not persisted: a pure function of the immutable snapshot
and the algorithm version, computed at analysis time. The algorithm version
travels in the analysis configuration identity:

- `selection-maintext-landmarks-v1` when landmark selection alone excludes
  units;
- `selection-distributor-gutenberg-v1` when recognised Distributor text alone
  excludes something;
- `selection-maintext-landmarks-distributor-gutenberg-v1` when both rules
  exclude something;
- `selection-convention-v1` when convention-declared Ancillary text alone
  excludes units;
- `selection-maintext-landmarks-convention-v1` when landmark and convention
  rules both exclude units;
- `selection-convention-distributor-gutenberg-v1` when convention and
  Distributor rules both exclude something;
- `selection-maintext-landmarks-convention-distributor-gutenberg-v1` when all
  three rules exclude something;
- `selection-default-v1` when the result is a no-op (fail-safe, no ancillary
  units, or no recognised Distributor text), so those books stay byte-identical
  to the existing whole-book analysis and are not re-run.

When the convention excludes nothing, the landmark and Distributor identities
are exactly those above. An existing Book is offered an **Analysis update** when
the selection identity derived from its unchanged snapshot differs from the
published run's identity. The text scan runs only for snapshots with a
`pg-header` unit; all of ADR 0107's confirmation, eligibility, and
frozen-evidence rules still apply.

The analyzer name and version are unchanged.

## Provenance

The run records the applied selection in its existing processing-history detail:
algorithm version, `S` and `E`, the excluded unit IDs, and the selected/total
unit counts. For recognised Distributor text it also records the convention,
the trimmed offset ranges in the header and END units, and the whole-unit
exclusions. For convention-declared Ancillary text it records the excluded unit
IDs (`convention_excluded_unit_ids`) and the snapshot's matched convention as
`identity/version` (`markup_convention`, empty for the base convention). The
selection record itself adds no table or column; the unit's
`convention_ancillary` declaration is part of the snapshot unit row.

## Coverage and presentation

Coverage, threshold, and unknown-vocabulary statistics are computed from the
analyzed main text, exactly as they are computed from the analyzed corpus today.
A selection that excludes units therefore changes the reported basis; that is
the point of the feature. The learner-facing text continues to describe the
metric without a separate scope-detail section.

## Rollout

Lazy and per-book. Existing completed analyses are not backfilled or
invalidated. A Book adopts main-text, Distributor or convention-declared
Ancillary selection when it is next analyzed; a Book whose snapshot now derives
a different selection identity is offered a learner-confirmed Analysis update
([ADR 0107](../adr/0107-analysis-pipeline-identity-and-analysis-updates.md)).
Adopting a changed extraction that records convention-declared Ancillary units
queues the analysis under the derived selection identity; an already-published
run whose snapshot's derived identity differs from its recorded identity is
offered an Analysis update. Until it publishes, the Book keeps its earlier
result. Coverage bases can therefore differ between books that selection
helped and books it did not. This is an accepted, documented consequence, not
normalized away.

## Verification

Fixtures and tests alongside the existing extraction fixtures:

- `epub3-main-text` provides a real imported EPUB with a linear front-matter
  unit before the `bodymatter` target and a terminal `bibliography` landmark,
  proving `[0, S)` and `[S, E)` are excluded from the analysis corpus while the
  extraction snapshot remains complete;
- `epub3-gutenberg` provides a synthetic Gutenberg-shaped EPUB (no real Gutenberg
  file) with a `pg-header` preamble and START line, book text in the header
  unit, a chapter, a `pg-footer` END line and licence, and a post-licence "back"
  page, proving only book sentences reach the corpus with unchanged offsets;
- no `bodymatter`, duplicate `bodymatter`, and a back-matter token on the
  body-start unit, each asserting the whole snapshot is analyzed;
- missing `pg-header`, repeated or missing markers, END before START, and START
  outside `pg-header`, each asserting the landmark fallback;
- a licence unit with a generic manifest id, and landmark plus Distributor
  exclusion combined.
