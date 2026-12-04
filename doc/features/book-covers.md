# Book Covers

Status: **Implemented; Catalog-entry cover retrieval retired (ADR 0147).** · Date:
2026-09-23 · Updated: 2026-12-04

A Book's cover comes from the Calibre push. OPDS catalog connections, the sync
that retrieved entry covers, and the Catalog entry cover jobs are retired
([ADR 0147](../adr/0147-retire-opds-catalog-connections.md)). A cover a Book had
already selected from an entry stays in place, served as before, until a push
replaces it (ADR 0147 decision 5).

## Motivation

Reading is a local bibliographic collection, but its repeated text rows make a
large collection slower to recognize visually than the covers on a physical
bookshelf. The cover the learner's Calibre library already holds makes browsing
more immediate while title and author preserve trustworthy Book identity.

This feature extends [Reading Collection Browsing](collection-browsing.md). Its
persistence and source boundary were governed by
[ADR 0077](../adr/0077-catalog-supplied-book-covers.md) and are now carried by
[Calibre push](calibre-push.md).

## Goals

- Show the Book cover as the leading visual element of every Book row in
  Reading, and on the Current reading hero and the Book detail page, when one
  is available.
- Keep title and author visible for every Book; a cover is never the sole
  learner-facing identifier.
- Keep a cover from competing with the Book's Reading status pill, evidence or
  actions.
- Retain covers locally so browsing does not depend on anything outside
  Mouseion.

## Scope

The feature applies to the cover thumbnail of each Book row in Reading at
`/{language}/reading` and of each Needs-your-attention row in Activity, to the
Current reading hero, and to the cover on the Book detail page at
`/books/{bookID}`. Search, title ordering, language scope and Book identity are
unchanged.

Reading shows the active language's chosen Books in sections by Reading status
([Reading Collection Browsing](collection-browsing.md)). A Book without a chosen
language is not listed in Reading.

## Book cover metadata

- A Book's cover is supplied by the Calibre push that sent it (ADR 0144):
  mutable Book metadata that a later push with a cover replaces. Mouseion does
  not infer an image from title, author, ISBN, or acquired EPUB content.
- A never-pushed Book keeps the Catalog-entry cover it had selected before the
  retirement: migration 000124 copied that image onto the Book, so every
  remaining cover is the Book's own. A push with a cover replaces it; a push
  without one keeps it.
- A Book whose selection was pending or unavailable when the Catalog-entry
  store was retired has no cover and shows none.
- Removing a Book from active Reading membership does not delete its retained
  cover, consistent with existing Book and artifact retention.

## Storage

A Book's cover image is stored once per Book, in `book_covers`, keyed
`(owner_id, book_id)`. This section records the shape settled under ADR 0038
before any SQL.

- **One row per Book.** `book_covers` holds the Book's display raster:
  `media_type`, `width`, `height`, `content_hash` and `bytes`. The
  `book_cover_states` view, which `my_books_evidence` joins, reports the Book's
  cover state and dimensions from this one row, or `none`.
- **Catalog-entry store (retired).** `catalog_entry_covers` and the
  `book_covers` selection pointer are gone (migration 000127). Migration 000124
  had already copied every available selected image onto its Book, so each
  surviving cover is the Book's own row; a pending or unavailable selection
  copied nothing and now reports no cover.
- **Push writes it.** A push from Calibre may carry the book's cover (ADR 0144).
  It is normalized under the bounds in Retrieval and persistence below and
  written to the Book's `book_covers` row. In Reading, Book detail and the
  cover endpoint a Book presents that row, or no cover. A later push with a
  cover replaces it; a push without one, or with an oversize or undecodable
  one, leaves the Book's cover as it was and still succeeds.

## Retrieval and persistence

- A pushed cover accepts only content-sniffed JPEG and PNG raster images. It
  reads at most 8 MiB, rejects images above 40 megapixels, and rejects SVG,
  animated images, unsupported formats and malformed files.
- Mouseion preserves aspect ratio, does not upscale, and normalizes the selected
  cover to a JPEG or PNG no larger than 600 by 900 pixels. It retains that one
  display raster, not an unlimited original or append-only image history.
- Cover bytes live in PostgreSQL and are excluded from ordinary Book list and
  evidence projections. A dedicated authenticated, owner-scoped endpoint loads
  and serves bytes only for an active Reading member. Missing, unavailable,
  removed-from-view, and cross-owner references all return the same not-found
  response; conditional requests are evaluated only after authorization.
- The image response supplies intrinsic dimensions, a content-derived validator,
  and private browser caching. Cross-owner and missing references reveal no Book
  or Catalog metadata.
- An unusable pushed cover is dropped and the push still succeeds. It does not
  add a per-Book error banner, a new primary destination, or a learner-facing
  retry action.

## Reading rows

Each Book in Reading is a row of a native unordered list, not a grid. A row
presents, in order:

1. The cover in a consistent portrait frame (a thumbnail). The complete image is
   preserved with `object-fit: contain`; Mouseion does not crop artwork to fill
   the frame.
2. The full title, linked to the Book detail page, and the author when
   supplied, always visible beside the cover. Long identity text wraps rather
   than being truncated into ambiguity.
3. The Book's Status pill: its Reading status (**Started**, **On hold**, **To
   Read** or **Read**), or its preparation state while the text is being
   prepared. Beside it, how far the Book is read when a Device has reported a
   Reading position.
4. A concise margin note of current evidence when there is any: Mature and In
   study coverage, preparation or acquisition in progress or failed (with its
   recovery action), an Analysis update notice, and the completion count and
   latest completion of a Book with reading history. The row never ranks Books
   or recommends a next action.
5. A labeled native **More actions** disclosure containing **Mark as previously
   read** for a Book that can be marked and **Remove from Reading** on every
   Book, the Current reading included. Remove ends membership without changing
   the Book's evidence, history or artifacts.

The Current reading hero and the Book detail page show the same cover in a
larger frame, with the same fitting rule. The cover is supporting identity: it
never triggers a mutation, and the title link is the one way into the Book
detail page.

## Cover presentation states

| State | Presentation (row, hero and Book detail) |
|---|---|
| Valid retained cover | Complete image in the fixed-ratio frame |
| No cover | Title plate with **No cover available** |
| Retrieval pending | Title plate with **Cover pending** |
| Cover unavailable with no prior valid image | Title plate with **Cover unavailable** |
| Replacement pending, invalid or failed | Existing validated image |

The Title plate (ADR 0130) composes the text's own title, Greek title when it has
one, and author on a tinted surface. It is the image of every Book without a
cover, including every Classical Reading unit, which has no catalog cover. It is
presentation, not metadata: never stored or called a cover. The Catalog's cards
and Activity's rows for a Book without a cover draw a composed cover of the same
kind (language, original title and author) instead.

These are quiet visual metadata states, not Status pills. Cover failures do not
displace title, author, Reading status, or the learner's current task.

## Accessibility and progressive enhancement

- Real cover images use empty alternative text because the adjacent visible
  title supplies Book identity. Title plates are hidden from the accessibility
  tree; their state is not required to identify or operate the Book.
- The title is the one link to the Book detail page, so a cover never adds a
  second, duplicate link for the same Book.
- Reading and disclosure controls retain visible text in every layout, and every
  action has an accessible name. Controls are never available only on hover,
  focus, or pointer gesture.
- Native list, link, button, `details`, `summary`, and form behavior remains
  usable without JavaScript. Keyboard order follows document order from Book
  identity to status to secondary actions.
- Focus indicators, control targets, contrast, and live-region behavior follow
  the existing WCAG 2.2 AA design-system contract.
- Images reserve intrinsic space and load lazily when below the viewport. The
  fixed frame prevents layout shift; reduced motion is respected and no shimmer
  or animated loading treatment is introduced.

## Non-goals

- External image or bibliographic providers.
- Extracting covers from acquired EPUBs.
- Learner cover upload, editing, cropping, or source selection.
- A saved or temporary list/grid preference.
- Generated imitation covers presented as a cover. The Title plate is the one
  composed image; it is labelled as no cover and never retained.
- Making the cover an implicit mutation control.
- Changing search, title ordering or active-language scope.
- Making Catalog sync wait for optional image retrieval or treating a cover
  failure as a sync failure.

## Acceptance criteria

- A pushed cover accepts only decoded JPEG/PNG input within the 8 MiB and
  40-megapixel limits and is stored as one aspect-preserving display raster no
  larger than 600 by 900 pixels; rejected input leaves the Book and the push
  usable.
- A validated cover stays available with no external service involved.
- Each Reading row shows an aligned thumbnail beside its complete title and
  author, without changing its semantic list, evidence, recovery or
  current-reading behavior.
- Missing, pending, unavailable, and replacement cover states remain stable,
  truthful, and usable without JavaScript.
- Cover and placeholder semantics do not duplicate Book names for assistive
  technology; all actions remain keyboard- and touch-operable.
- Owner-scoped image requests cannot retrieve another learner's bytes, ordinary
  collection queries do not load image bytes, and bounded lazy images do not
  introduce page-level horizontal overflow or avoidable layout shift.
