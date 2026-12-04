# ADR 0147: Retire OPDS catalog connections

Status: **Accepted; implemented (#3078, #3167)** · Date: 2026-11-30 ·
Author: Justin + OpenCode

Tracked by [#2997](https://github.com/justin-hayes/mouseion/issues/2997)
(Track F spec 3). Supersedes
[ADR 0041](0041-catalog-sync-metadata-first.md). Amends
[ADR 0117](0117-one-catalog-my-books-holds-chosen-books.md),
[ADR 0142](0142-record-the-catalog-file-document-digest.md) and
[ADR 0144](0144-push-from-calibre-and-serve-a-reading-feed.md) decision 10.
Leaves the Classical catalog ([ADR 0116](0116-classical-catalog.md)) unchanged.

## Context

ADR 0144 added a second way for EPUB Books to reach Mouseion: the learner
pushes them from a Calibre library, and Devices read them from the Reading
feed. It kept OPDS catalog connections, catalog sync and the Catalog index
until pushing had replaced Calibre-Web in practice. It has: new Books arrive
only by push, KOReader downloads only from the Reading feed, and Calibre-Web
can be switched off. Calibre-Web was the learner's only OPDS connection.

Deleting a connection today keeps Books, their membership and their content,
but cascades away its catalog-entry aliases, Catalog index, sync status and
the preparation failures that name it. A Book added from Calibre-Web and
never pushed would then lose the `urn:uuid:<Calibre book uuid>` identity a
push recognises it by (#2944), and pushing it later would create a duplicate.

## Decision

1. **OPDS catalog connections are retired completely.** Connections, catalog
   sync and its periodic and queued jobs, the Catalog index, Manage sources,
   the Catalog's OPDS sections and the OPDS client go. They are not frozen or
   kept as an option. A Book reaches Mouseion from a push, from the Classical
   catalog, or as Previously read.
2. **A Calibre-Web identity becomes a Calibre book identity.** Before any
   connection is deleted, every Book with a catalog-entry alias of the form
   `urn:uuid:<uuid>` gets the Calibre book alias for that UUID, the identity a
   push would have recorded. The Book is not thereby pushed: it keeps its
   title, author and cover until its first real push. A UUID that names more
   than one Book, and an alias in any other form, is skipped and reported.
3. **A Book with no acquired EPUB is prepared by pushing it.** A never-pushed
   Book from a catalog whose acquisition failed or never ran cannot be
   retried: its preparation failure stays visible and tells the learner to
   push the book from Calibre instead of offering Retry. Existing preparation
   failures that name a connection become this failure. Reanalysis of an EPUB
   the Book already has is unchanged.
4. **The Catalog holds the Classical catalog.** Its sources block, Manage
   sources action and OPDS empty state go; an empty state says the learner's
   own books come from Calibre and links to Calibre library settings.
   `/catalogs/sources` and `/connections` redirect there.
5. **Chosen covers stay.** A cover a Book selected from a Catalog entry is
   kept unchanged until a push replaces it; covers no Book selected are
   deleted.
6. **Data goes now, structure later.** A data-only migration, after the alias
   conversion, deletes every connection with its encrypted credentials, the
   Catalog index, sync status and pending catalog jobs. A separate,
   separately reviewed change drops the tables, the `catalog_entry` alias type
   and the `catalog_sync` metadata provenance once nothing reads them.
7. **Catalog file digests stay.** Document digests recorded on content
   revisions under ADR 0142 are kept, and Document links through them are
   unaffected. A never-pushed Book is not in the Reading feed until it is
   pushed once.
8. **No readiness gate.** Retirement does not wait until every Book in Reading
   has been pushed; the alias report is the only check.

## Consequences

- ADR 0041 is superseded: no catalog is synced.
- ADR 0117's "one Catalog for every source" narrows to the Classical catalog;
  its catalog index and `/catalogs/sources` are retired. Add, I've read this,
  Remove and the To Read / Read model are unchanged.
- ADR 0142 applies only to revisions already acquired; no new Catalog file is
  ever fetched.
- Generic OPDS browsing, such as Standard Ebooks or Project Gutenberg, is no
  longer possible in Mouseion; such books go through Calibre and are pushed.
- A never-pushed Book's metadata no longer changes until it is pushed.
- The OPDS connection, Catalog index and sync status tables were dropped in
  #3020; `catalog_sync` remains only on Books added before this ADR.

## Alternatives considered

- **Freeze the index read-only.** Rejected: it goes stale with no way to
  maintain it, and Add from it fails once Calibre-Web is off.
- **Keep connections as an optional feature.** Rejected: two ways in, and the
  sync, acquisition and credential code they need, for a source nobody uses.
- **Keep catalog-entry aliases with no connection.** Rejected: keeps a whole
  alias kind alive only as a fallback for the push, when the Calibre book
  alias is the identity ADR 0144 settled on.
- **Require every Book in Reading to be pushed first.** Rejected: pushing has
  already replaced Calibre-Web, and the converted alias makes a later push
  reach the same Book.
- **Drop the tables in the same change.** Rejected: dropping structure is the
  part that cannot be undone and deserves its own review; credentials should
  not wait for it.
