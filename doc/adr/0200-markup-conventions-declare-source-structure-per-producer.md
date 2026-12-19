# ADR 0200: Markup conventions declare source structure per producer

Status: **Accepted; amended by ADR 0203 (Markup conventions declare Ancillary text)** · Date: 2026-12-18 · Author: Justin + OpenCode

Decided in [#4195](https://github.com/justin-hayes/mouseion/issues/4195)
(Spec: Markup conventions declare source structure per producer, starting with
the Reclam Faust). Amends [ADR 0103](0103-source-structure-and-poetry-evidence.md):
its "typography, alignment and indentation do not become linguistic structure"
within a recognised Markup convention (§2), and its role-only and
convention-only update rule (§4). Follows the all-or-nothing recognition
discipline of [ADR 0108](0108-distributor-text-excluded-from-analysis.md) and
leaves main-text selection under
[ADR 0066](0066-main-text-selection-from-epub-structure.md) unchanged.

## Context

Poetry support ([Basic poetry support](../features/basic-poetry-support.md),
ADR 0103) was built and accepted against the Project Gutenberg *Faust*, which
breaks verse lines with `<br/>` inside one speech and marks roles with the
accepted allow-list. The Reclam edition of *Faust* (Parts I and II in one
EPUB) marks the same structure differently:

- each verse line is its own paragraph, so every block boundary became a
  line-group break and the analyzer split the Book into 17,958 sentences, only
  6 of them multiline;
- printed verse numbers are paragraphs of their own, and became 2,421
  sentences that are only a number;
- a speaker is a small-caps name opening a speech's first line, and a stage
  direction is an italic passage in parentheses, neither of which the
  allow-list recognises, so the Book has no structural roles.

The feature lists "paragraph-per-line verse whose sentences cross blocks" and
"inferred speakers" as unsupported, and ADR 0103 says typography never becomes
linguistic structure. That remains right for inference. What was missing is a
way to *declare* how one producer marks its structure, so that a Book from that
producer gets the same line, group and role behaviour a Gutenberg EPUB gets,
without Mouseion ever guessing.

ADR 0108 already recognises Project Gutenberg's Distributor text by an
all-or-nothing packaging fingerprint. A Markup convention applies the same
recognition discipline to structure inside the work. It is a different concept
from a distributor's packaging convention, which stays under ADR 0108.

## Decision

Introduce the **Markup convention**: one producer's habits for marking source
structure inside its EPUB markup. Today's allow-list becomes the **base**
convention, which applies to every Book. A producer's convention applies only
when its fingerprint in the markup matches the whole Book. The Reclam
convention, accepted against the Reclam *Faust* I and II, is the first
producer convention.

### §1 Declared, never inferred

Source structure beyond the base convention comes only from a declared Markup
convention. Generic layout or genre heuristics (vertical spacing, short lines,
capitals, small caps) may at most drive a diagnostic and never change
extraction.

### §2 What a convention may declare

- Apparatus elements that contribute no text.
- Block boundaries that are source line breaks rather than group breaks.
- Blocks that start a line group.
- Structural roles.
- Wrapper elements that are not block boundaries.

Within a recognised convention this amends ADR 0103's "typography, alignment
and indentation do not become linguistic structure", and lifts the feature's
"paragraph-per-line verse" exclusion for that convention only.

### §3 Recognition

A convention applies only when its fingerprint matches the whole Book's content
documents. Publisher metadata (`dc:publisher`, ISBN prefix) never selects or
confirms one. A partial match, or more than one match, means no producer
convention applies; the base convention still does.

### §4 Identity and update offers

The snapshot's **convention set** names every convention the extracting build
knows. A new nullable snapshot field records which producer convention matched,
and its version; empty means base. Adding or revising a convention advances the
convention set, so every v2 Book is checked once, extraction-only. A check
offers a Source structure update **only when the extracted result differs**
(text, role spans or heading resets). A changed convention set identity on its
own leaves the check *unchanged*. This amends ADR 0103's role-only and
convention-only update rule: a role-only difference is still an update; a
set-identity-only difference no longer is.

### §5 Re-walking consumers follow the recorded convention

Any consumer that re-extracts part of a snapshot, such as the KOReader position
locator, uses the convention that snapshot recorded. It never re-runs
recognition on one document, and never assumes base.

### §6 Conventions are code

Each convention is Go code behind one interface: a fingerprint, an identity
with a version, and tables for apparatus, line continuation, group starts,
transparent wrappers and roles. There is no declarative convention format until
enough conventions exist to justify one.

### §7 Fixtures and acceptance

Committed tests use hand-written XHTML that reproduces a producer's class
structure with short public-domain text. A commercial EPUB, its stylesheet and
verbatim excerpts of its editorial matter are never committed. Acceptance
against a real edition is a human run on the local instance, identified by the
file's digest.

## Alternatives considered

- **Infer structure from layout or genre.** Spacing, short lines, capitals or
  small caps would guess at verse and drama in every Book, and a wrong guess
  silently corrupts lines and roles. Rejected by §1; such signals may only feed
  a diagnostic.
- **Select a convention from publisher metadata.** `dc:publisher` and ISBN
  prefixes are editable in Calibre and do not describe the markup. Rejected by
  §3.
- **Record the matched convention without advancing the convention set.** Every
  v2 Book records the same set today, so the Reclam Book would never be
  re-checked. Advancing the set triggers one check per Book, and result-only
  classification (§4) keeps offers to Books whose extraction actually changes.
- **A declarative convention format.** One convention does not justify a
  format, a parser and its validation. Deferred by §6.
- **Fold Distributor text recognition into Markup conventions.** Distributor
  text is packaging around the work, not structure inside it; ADR 0108 stays
  as written.

## Consequences

- The text basis, separators (`\n` and `\n\n`), role-span shape and
  heading-reset shape are unchanged. Selection, Speaker attribution, Study
  context eligibility, Concordance and presentation read text and role spans
  exactly as they do for a Gutenberg Book.
- The convention set advances when the Reclam convention ships, so every v2
  Book is checked once. Books whose extraction is unchanged record *unchanged*
  and are not offered an update.
- A Book that only partly matches a producer's markup, or matches two, keeps
  the base convention. An unseen edition from a known producer falls back to
  base until its convention is extended on purpose, as a new convention
  version.
- A snapshot whose recorded convention the running build does not know falls
  back to unit precision in the KOReader position locator, as an
  unreproducible contract does today.
- The Reclam Book's missing main-text declaration, a diagnostic for verse or
  drama Books that match no convention, and other editions or publishers are
  out of scope ([#4195](https://github.com/justin-hayes/mouseion/issues/4195)).

## Related

- [#4195](https://github.com/justin-hayes/mouseion/issues/4195): the spec
- [ADR 0103](0103-source-structure-and-poetry-evidence.md): source structure
  and poetry evidence, amended here
- [ADR 0066](0066-main-text-selection-from-epub-structure.md): main-text
  selection from EPUB structure
- [ADR 0108](0108-distributor-text-excluded-from-analysis.md): Distributor text
  recognition, the recognition precedent
- [Basic poetry support](../features/basic-poetry-support.md)
