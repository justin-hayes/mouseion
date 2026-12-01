# Book Covers

Status: **Implemented; Catalog-entry cover retrieval retired (ADR 0147).** · Date:
2026-09-23 · Updated: 2026-12-01

A Book's cover now comes from the Calibre push. OPDS catalog connections, the
sync that retrieved entry covers, and the Catalog entry cover jobs are retired
([ADR 0147](../adr/0147-retire-opds-catalog-connections.md)); the sections below
that describe retrieving covers from a Catalog entry record the earlier design.
A cover a Book had already selected from an entry stays in place, served as
before, until a push replaces it (ADR 0147 decision 5).

## Motivation

Reading is a local bibliographic collection, but its repeated text rows make a
large collection slower to recognize visually than the covers on a physical
bookshelf. Catalog-supplied cover images can make browsing more immediate while
title and author preserve trustworthy Book identity. Reading can reuse
the same images at lower prominence without becoming a second cover browser.

This feature extends [Reading Collection Browsing](collection-browsing.md). Its
persistence and source boundary were governed by
[ADR 0077](../adr/0077-catalog-supplied-book-covers.md) and are now carried by
[Calibre push](calibre-push.md).

## Goals

- Make the Book cover the leading visual element in the Reading collection
  when one is available.
- Replace the Reading result rows with one responsive cover grid rather than a
  learner-selectable grid/list preference.
- Keep title and author visible for every Book; a cover is never the sole
  learner-facing identifier.
- Communicate workflow disposition without duplicating Reading evidence or
  current-reading state.
- Add modest cover thumbnails to Reading while preserving semantic list order,
  evidence, recovery, and current-reading actions.
- Retain catalog-supplied covers locally so browsing does not depend on the
  catalog being online.

## Scope

The feature applies to active-language Reading results at `/{language}/reading`, current
and the Current reading hero and To Read Book rows. Search, alphabetical
ordering, paging, language scope, and Book identity remain unchanged.

Reading shows the active language's chosen Books in two tabs, **To Read** and
**Read**. The retired needs-language strip has no replacement: a Book without a
chosen language is not listed in Reading.

## Book cover metadata

- A Book's cover is supplied by the Calibre push that sent it (ADR 0144):
  mutable Book metadata that a later push with a cover replaces. Mouseion does
  not infer an image from title, author, ISBN, or acquired EPUB content.
- A pushed Book presents only its pushed cover. A Book with no pushed cover that
  selected a Catalog-entry cover before the retirement keeps showing it until a
  push gives it a cover of its own; a pushed Book never shows a Catalog entry's
  cover.
- Removing a Book from active Reading membership does not delete its retained
  cover, consistent with existing Book and artifact retention.

## Storage

Retained cover images are keyed by Catalog entry, not by Book (ADR 0130). This
section records the shape settled under ADR 0038 before any SQL.

- **Entry store (retired).** `catalog_entry_covers` is keyed `(owner_id,
  connection_id, entry_identifier)` and held the image a Catalog entry advertised.
  Nothing retrieves, refreshes or deletes entry covers any more. Rows a Book
  still selects remain readable; the rest are deleted with the connection data
  (ADR 0147). The table has no foreign keys, so an image a Book uses outlives
  its connection.
- **Book reference.** `book_covers (owner_id, book_id)` is only the Book's
  selection pointer into the entry store; nothing writes it any more. A Book's
  presentation state is derived (the `book_cover_states` view, which
  `my_books_evidence` joins): its pushed cover, else the selected entry's state,
  else `none`.
- **Pushed covers.** A push from Calibre may carry the book's cover (ADR 0144).
  It is normalized under the same bounds as a Catalog cover and stored per Book
  in `book_pushed_covers`, keyed `(owner_id, book_id)`. A Book with a pushed
  cover presents it ahead of any Catalog-entry cover, in Reading, Book detail
  and the cover endpoint. A later push with a cover replaces it; a push without
  one, or with an oversize or undecodable one, leaves the Book's cover as it
  was and still succeeds.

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

## Reading cover grid

The result collection is a native unordered list laid out with CSS Grid. It is
not an application-style ARIA grid and does not introduce managed arrow-key
navigation. Search and paging continue to update the same result region with a
complete server-rendered fallback.

Each Book item presents, in order:

1. A consistent portrait cover frame, approximately 2:3. The complete image is
   preserved with `object-fit: contain`; Mouseion does not crop catalog artwork
   to fill the frame.
2. The full title in the bibliographic reading face and the author when supplied,
   always visible beneath the cover. Long identity text wraps rather than being
   truncated into ambiguity.
3. One status badge for the Book's visible bucket: **Currently reading**, **To
   Read**, or **Read**. Beneath it, a concise margin note states current
   evidence when there is any: the latest completion on a Read Book, preparation
   or acquisition in progress or failed (with its recovery action), or the
   current analysis and deck state. A Book with reading history also shows its
   completion count and latest completion. The item never ranks Books or
   recommends a next action.
4. One visible, labeled Reading action, **View in Reading**, on the current
   Book and on every To Read Book. A Read Book has no visible Reading action.
5. A labeled native **More actions** disclosure containing **Mark as previously
   read** for an unstarted To Read Book, **Read again** for a Book with reading
   history, and **Remove from Reading**, which is disabled with a reason for
   the current Book. Remove ends membership without
   changing the Book's evidence, history, or artifacts. There is no per-Book
   metadata refresh: a catalog-linked Book follows its entry's title, author,
   and cover at the next sync.

When a Reading anchor exists, the cover and title form one link to that
anchor. Otherwise neither performs an implicit action; the explicit Reading
control remains the only way to add membership. There is no Book detail page and
the cover never triggers a context-dependent mutation.

The grid uses a medium-density auto-fitting layout with items approximately
10-12rem wide where space permits and two columns at ordinary compact widths.
It reduces columns rather than introducing horizontal page scrolling. The
25-Book page size remains unchanged until measured image and layout performance
provides evidence for another value.

## Reading thumbnails

The current Book and each To Read candidate reserve one modest,
consistently sized thumbnail column before the existing Book identity. A real
cover uses the same complete-image fitting rule as Reading; a missing or
unavailable image uses a subdued placeholder so titles and controls remain
aligned across the ordered list.

The thumbnail is supporting identity. Reading retains its semantic list, title,
author, current-reading state, evidence, recovery,
preparation, and consequential-action behavior. This feature does not simplify
or reorder those contracts.

## Cover presentation states

| State | Reading presentation | Reading presentation |
|---|---|---|
| Valid retained cover | Complete image in the fixed-ratio frame | Complete image in the thumbnail frame |
| No cover advertised | Title plate with **No cover available** | Subdued aligned Title plate |
| Retrieval pending | Title plate with **Cover pending** | Subdued aligned Title plate |
| Advertised cover unavailable with no prior valid image | Title plate with **Cover unavailable** | Subdued aligned Title plate |
| Replacement pending | Existing validated image | Existing validated image |
| Replacement invalid or retrieval failed | Existing validated image | Existing validated image |

The Title plate (ADR 0130) composes the text's own title, Greek title when it has
one, and author on a tinted surface. It replaces the former title initial in the
Catalog, Reading and Reading, and is the image of every Classical Reading unit,
which has no catalog cover. It is presentation, not metadata: never stored or
called a cover. The Catalog card shows the retained entry cover, or the Title plate while none
is retained.

These are quiet visual metadata states, not Book status badges. Cover failures do
not displace title, author, disposition, or the learner's current task.

## Accessibility and progressive enhancement

- Real cover images use empty alternative text because the adjacent visible
  title supplies Book identity. Title plates are hidden from the accessibility
  tree; their state is not required to identify or operate the Book.
- A linked cover and title create one focus stop whose accessible name comes
  from the visible title. Do not create duplicate image and title links.
- Reading and disclosure controls retain visible text in every layout, and every
  action has an accessible name. Controls are never available only on hover,
  focus, or pointer gesture.
- Native list, link, button, `details`, `summary`, and form behavior remains
  usable without JavaScript. Keyboard order follows document order from Book
  identity to Reading action to secondary actions.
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
- A new Book detail page or making the cover an implicit mutation control.
- Changing search, alphabetical ordering, active-language scope, or paging.
- Moving Reading evidence, recovery, or current-reading controls
  into Reading.
- Making Catalog sync wait for optional image retrieval or treating a cover
  failure as a sync failure.

## Acceptance criteria

- Catalog image links are discovered without exposing owner credentials or
  allowing cross-origin/redirect escape, and validated images remain available
  when the Catalog is offline or its connection is deleted.
- Multiple Catalog aliases do not make a displayed cover change according to
  ordinary sync order; concurrent initial success, replacement, explicit
  absence, invalid-image, and failed-refresh cases follow the selected source
  contract.
- Retrieval accepts only decoded JPEG/PNG input within the 8 MiB and 40-megapixel
  limits and stores one aspect-preserving display raster no larger than 600 by
  900 pixels; rejected input leaves Book and sync state usable.
- Reading renders an active-language, searchable, paged native list as a
  responsive cover grid while retaining complete title and author identity.
- Reading communicates workflow disposition, not analysis evidence or current
  reading, and offers labeled Reading, refresh, and removal paths.
- Reading shows aligned modest thumbnails without changing its semantic list,
  evidence, recovery, or current-reading behavior.
- Missing, pending, unavailable, and replacement cover states remain stable,
  truthful, and usable without JavaScript.
- Cover and placeholder semantics do not duplicate Book names for assistive
  technology; all actions remain keyboard- and touch-operable.
- Owner-scoped image requests cannot retrieve another learner's bytes, ordinary
  collection queries do not load image bytes, and bounded lazy images do not
  introduce page-level horizontal overflow or avoidable layout shift.
