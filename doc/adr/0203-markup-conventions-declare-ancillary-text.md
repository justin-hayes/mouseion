# ADR 0203: Markup conventions declare Ancillary text

Status: **Accepted** · Date: 2026-12-18 · Author: Justin + OpenCode

Decided in [#4196](https://github.com/justin-hayes/mouseion/issues/4196);
specified in [#4244](https://github.com/justin-hayes/mouseion/issues/4244)
(Spec: Markup conventions declare Ancillary text, starting with the Reclam
Faust). Amends [ADR 0066](0066-main-text-selection-from-epub-structure.md): what
main-text selection may exclude, and that Main text is one contiguous run (§1,
§4). Amends
[ADR 0200](0200-markup-conventions-declare-source-structure-per-producer.md):
what a convention may declare (§2, by §1 here) and which differences offer a
Source structure update (§4, by §5 here). Composes with Distributor text under
[ADR 0108](0108-distributor-text-excluded-from-analysis.md), and reaches
existing Books through the Analysis update path of
[ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md).

## Context

The Reclam *Faust* (Parts I and II in one EPUB) declares no body-matter
landmark and no `epub:type` at all, and its EPUB 2 `<guide>` names only the
cover and the table of contents. Under ADR 0066 the Book therefore has no
identified Main text and its whole snapshot is analysed. Eight readable units
are the publisher's own matter: the title page, the copyright page, both
`Inhalt` tables of contents, both Part title pages and both "Zu dieser
Ausgabe" edition notes, about 4,100 of about 522,600 characters. They enter
vocabulary, coverage, Browse and Study material, and the edition notes put
modern editorial vocabulary into a Classical Book's coverage.

This is not Distributor text (ADR 0108): it is the publisher's ancillary matter
inside the work's package. ADR 0066 excludes only what the EPUB declares, and
[#3843](https://github.com/justin-hayes/mouseion/issues/3843) rejected
inferring undeclared front matter. But the Reclam convention (ADR 0200) already
recognises the whole Book by an all-or-nothing fingerprint, and the paragraphs
of these eight units use classes the play never uses. The markup does declare
them; what was missing is a way for a recognised convention to say so.

## Decision

A recognised Markup convention may declare readable units **Ancillary text**,
by the classes its markup uses, never by reading the text. Main-text selection
removes those units wherever they fall.

### §1 Conventions may declare Ancillary text

A recognised Markup convention may declare whole readable units Ancillary text.

This amends ADR 0200 §2: what a convention may declare gains "readable units
that are Ancillary text". It amends ADR 0066: "exclude only units the EPUB
declares ancillary" becomes "exclude only units the EPUB or the Book's
recognised Markup convention declares ancillary", and Main text need not be
contiguous.

### §2 The unit rule

A readable unit is Ancillary text under a convention when it has at least one
paragraph with text and every paragraph with text carries a class the
convention marks ancillary. A paragraph with no class, or with a non-ancillary
class, keeps the whole unit in Main text. The decision is never made by
manifest id, filename, title, text, length or position.

### §3 Recorded at extraction

The extracting convention records the units its rule finds ancillary in the
snapshot. Selection reads only the snapshot, so it stays a pure function over
the snapshot's persisted provenance (ADR 0066).

### §4 Selection

Convention-declared ancillary units are removed wherever they fall in the
spine. Landmark selection (ADR 0066), Distributor text (ADR 0108) and
convention ancillary units all apply, and each only removes text. If nothing
would remain, the whole snapshot is analysed.

### §5 Identity, provenance and updates

- **Identity.** When the convention removes anything, the run's selection
  configuration identity names it: `selection-convention-v1` alone, or composed
  with the landmark and Gutenberg identities the way ADR 0108 composes its own:
  `selection-maintext-landmarks-convention-v1`,
  `selection-convention-distributor-gutenberg-v1` and
  `selection-maintext-landmarks-convention-distributor-gutenberg-v1`. When it
  removes nothing, the existing identities are unchanged.
- **Provenance.** The processing history records the convention and the
  excluded unit ids, alongside the existing landmark and distributor detail.
- **Convention version.** Adding or changing a convention's ancillary classes
  advances that convention's version, and so the convention set (ADR 0200 §4).
- **Result comparison.** ADR 0200 §4's result comparison includes ancillary
  units: a check offers a Source structure update when text, role spans,
  heading resets or ancillary units differ.
- **Existing Books.** Adopting the updated extraction queues analysis under the
  derived selection identity. A published analysis of a snapshot whose derived
  selection identity differs from its recorded identity is offered an Analysis
  update through ADR 0107/0108's path. There is no backfill.

## Alternatives considered

- **EPUB 2 `<guide>`.** The Reclam *Faust*'s guide names only the cover and the
  table of contents, so it would catch only the two `Inhalt` units. ADR 0066
  still defers it.
- **A separate publisher-packaging concept.** It would duplicate the Markup
  convention's fingerprint, and this matter is not packaging around the work in
  the sense of ADR 0108; it is the producer's markup inside the package.
- **Manifest-id or filename matching.** Ids and filenames are packaging,
  renamed by conversions, and lie outside the convention fingerprint. Rejected
  by §2.
- **Re-reading the EPUB at selection time.** Selection would depend on the
  stored file and the running build's tables, breaking ADR 0066's pure function
  over the snapshot and changing selection without a version. Rejected by §3.
- **Won't fix.** The edition notes put modern editorial vocabulary into a
  Classical Book's coverage, and the convention already recognises the Book
  without inference, so leaving the matter in Main text keeps a known error
  that a declaration can remove.

## Consequences

- Main text is no longer necessarily one contiguous run of readable units.
- Books that match no producer convention are unaffected, and #3843 stays
  rejected: undeclared front matter is still never inferred.
- A unit that mixes ancillary-class paragraphs with anything else stays in Main
  text, so a wrong declaration can never drop part of the work. An unseen
  edition that only partly matches a convention falls back to base and has
  nothing excluded.
- The fail-safe now applies after every exclusion, not only after landmark
  selection.
- "What you've read" is unaffected, because the reading share ignores every
  main-text selection rule today (landmarks and Distributor text included).
  Making it follow Main text is a separate decision.
- Snapshots recording an older convention version, such as `reclam/1`, resolve
  as unknown to the re-walking position locator, which falls back to unit
  precision until the Source structure update is adopted (ADR 0200 §5).
- Excluding blocks or sentences inside a unit by convention, EPUB 2 `<guide>`
  support, and per-unit `epub:type` ancillary exclusion without a `bodymatter`
  boundary stay out of scope.

## Related

- [#4244](https://github.com/justin-hayes/mouseion/issues/4244): the spec
- [#4196](https://github.com/justin-hayes/mouseion/issues/4196): the triage
- [ADR 0066](0066-main-text-selection-from-epub-structure.md): main-text
  selection from EPUB structure, amended here
- [ADR 0200](0200-markup-conventions-declare-source-structure-per-producer.md):
  Markup conventions, amended here
- [ADR 0108](0108-distributor-text-excluded-from-analysis.md): Distributor text
- [ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md): analysis
  pipeline identity and Analysis updates
- [Excluding undeclared front matter from Main text](../../.out-of-scope/front-matter-without-landmarks.md)
