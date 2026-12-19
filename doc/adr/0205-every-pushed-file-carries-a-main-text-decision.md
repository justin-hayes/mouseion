# ADR 0205: Every pushed file carries a Main text decision

Status: **Accepted** · Date: 2026-12-19 · Author: Justin + OpenCode

Decided in [#4293](https://github.com/justin-hayes/mouseion/issues/4293);
specified in [#4293](https://github.com/justin-hayes/mouseion/issues/4293)
(Spec: Every pushed file carries a Main text decision, with a Push check from
Calibre). Amends [ADR 0144](0144-push-from-calibre-and-serve-a-reading-feed.md):
what a push accepts (decision 4), by §1, §2 and §5 here. Records a limit on
[ADR 0066](0066-main-text-selection-from-epub-structure.md): the EPUB 2
`<guide>` it deferred is not read (§3 here). Relies on
[ADR 0147](0147-retire-opds-catalog-connections.md) for the routes by which a
Book reaches Mouseion (§6).

## Context

Mouseion analyses whatever text it decides is a Book's Main text. Unless the
EPUB declares otherwise (ADR 0066, ADR 0108, ADR 0203), that is the whole file.
A file with no usable declaration is accepted without comment and analysed
whole, Ancillary text included:

- an EPUB 2 file, because its `<guide>` is not read;
- an EPUB 3 file without a `bodymatter` landmark;
- a file with an ambiguous declaration.

Study then introduces words from a foreword, edition notes or a colophon, and
the learner finds out weeks later. In one real case, a re-pushed Greek Book had
145 Study words introduced from its foreword.

A push (ADR 0144) checks only that the file is an EPUB, its size and its
language. The learner has no way to see which sections Mouseion would analyse
before committing to a push, and unextractable files fail only later, as Book
preparation failures.

## Decision

Every pushed file must arrive with a **Main text decision**. A push of a new
file without one is refused, and pushers can ask Mouseion beforehand, with a
write-free **Push check**, what it would decide.

### §1 Main text decision

A Library file is accepted for analysis only with one of:

- *declared*: one unambiguous EPUB 3 `bodymatter` landmark, whose selected run
  is non-empty;
- *recognised*: a recognised Distributor text convention (Project Gutenberg
  today, ADR 0108) or a recognised Markup convention that declares at least one
  unit Ancillary text (ADR 0203) removes Ancillary text;
- *confirmed*: the learner confirms that the whole file is Main text.

### §2 Refusal

A push whose file is new for the Book (its bytes differ from the Book's current
Library file) and has no Main text decision is refused with
`main_text_undeclared`, and creates or changes nothing. A push whose bytes equal
the current Library file needs no decision.

This amends ADR 0144 decision 4: a push is also refused when its file is new
for the Book and has no Main text decision.

### §3 Version

The EPUB version matters only through landmarks. The EPUB 2 `<guide>` is not
read (see Alternatives considered). An EPUB 2 file is accepted when recognised
or confirmed.

This records a limit on ADR 0066, which deferred the `<guide>`: it stays unread,
and an EPUB 2 file without a recognised convention needs a confirmation.

### §4 Ambiguity is undeclared

More than one `bodymatter` landmark, or a declaration whose selected run would
be empty, counts as no decision.

### §5 Confirmation belongs to the file

A confirmation is recorded with the Library file it was given for. A later,
different file needs its own decision.

### §6 Scope

- Existing Books and their current Library files are untouched.
- Mouseion-generated classical Library files are exempt.
- A push is the only route by which a learner's EPUB reaches analysis: ADR 0147 retired
  OPDS catalog connections, and the only remaining Catalog, Classical, adds
  Books whose Library files Mouseion generates. Any future route that accepts a
  learner's EPUB must apply §1–§4.

### §7 Push check

Mouseion offers a write-free check that reports, for a file, everything §1–§4
decide. Pushers use it to ask the learner before pushing.

## Alternatives considered

- **Refuse anything not EPUB 3 with a `bodymatter` landmark.** It would refuse
  Project Gutenberg books, whose Main text the Distributor text rule already
  finds, and books with no front matter, which have nothing to mark.
- **Warnings only.** The push would still succeed, so the silent whole-book
  analysis this decision exists to prevent stays possible.
- **Read the EPUB 2 `<guide>`.** Calibre's Upgrade book internals maps `<guide>`
  entries onto EPUB 3 landmarks (`text` → `bodymatter`, plus bibliography,
  colophon, glossary, index and `other.backmatter`), so an upgrade carries
  existing EPUB 2 semantics over. In the one library surveyed, 5 EPUB 2 Books,
  only one had a guide `text` entry, and it pointed at the title page: no
  `<guide>` declared a useful main-text start, and reading it would have changed
  no Book's Main text. Rejected by §3.
- **The plugin fixes files itself.** Calibre's Polish books already upgrades
  many books in one pass, and Set semantics is the learner's Main text decision
  (§1), which a plugin dialog would only relocate. Revisit if push volume grows
  or Mouseion gains learners unfamiliar with Calibre's editing tools.

## Consequences

- Study can no longer introduce words from Ancillary text that nobody decided
  about: a new pushed file has declared, recognised or confirmed Main text.
- Well-prepared books (declared landmarks, Project Gutenberg, a recognised
  Markup convention) push with no extra step; other books need the learner to
  set semantics in Calibre or confirm the whole file.
- Re-pushing the same bytes, for a metadata or cover change, never needs a
  decision, and existing Books cause no new analyses.
- A confirmed Library file records its confirmation (§5); nothing reads it for
  analysis. Recording it needs a structural migration.
- The push guard, the Push check and import share one Main text decision, so
  they cannot disagree.
- A plugin older than 0.3.0 cannot display `main_text_undeclared` or
  `not_extractable`: it reads either refusal as an unexpected response (422)
  and shows `Mouseion answered with an unexpected response (422).`, though it
  still pushes nothing. Updating the plugin shows the readable reason. A newer
  plugin facing an older server without the Push check pushes as before.
- Inferring undeclared front matter stays rejected (#3843), and EPUB 2
  `<guide>` support stays out of scope.

## Related

- [#4293](https://github.com/justin-hayes/mouseion/issues/4293): the spec
- [ADR 0144](0144-push-from-calibre-and-serve-a-reading-feed.md): push from a
  Calibre library, amended here
- [ADR 0066](0066-main-text-selection-from-epub-structure.md): main-text
  selection from EPUB structure, limited here
- [ADR 0108](0108-distributor-text-excluded-from-analysis.md): Distributor text
- [ADR 0203](0203-markup-conventions-declare-ancillary-text.md): Markup
  conventions declare Ancillary text
- [ADR 0147](0147-retire-opds-catalog-connections.md): retire OPDS catalog
  connections
