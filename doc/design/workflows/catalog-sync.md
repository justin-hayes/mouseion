# Catalog sync to My Books workflow

Status: **Retired ([ADR 0147](../../adr/0147-retire-opds-catalog-connections.md), #3011).** Mouseion no longer connects to learner-owned OPDS catalogs: connection setup, Manage sources, Sync now, the periodic sync, the Catalog index and entry cover retrieval are gone, and the connection data is deleted. This page is kept as a stub so links to it still resolve; it describes no current behavior.

A learner's own books now arrive by **Calibre push**: the Mouseion Calibre plugin
sends each book with its EPUB and cover from a Calibre library that has its own
credential on `/devices`. The workflow is in
[`acquisition-to-library.md`](acquisition-to-library.md), and the product
behavior is in the [Calibre push feature](../../features/calibre-push.md)
([ADR 0144](../../adr/0144-push-from-calibre-and-serve-a-reading-feed.md)).

The metadata-first sync contract it once described
([ADR 0041](../../adr/0041-catalog-sync-metadata-first.md), with its language
scope in [ADR 0043](../../adr/0043-study-languages-derived-settings-removed.md))
is historical.
