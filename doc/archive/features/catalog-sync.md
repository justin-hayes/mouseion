# Catalog Sync

Status: **Retired ([ADR 0147](../../adr/0147-retire-opds-catalog-connections.md), #3011)** · Date: 2026-12-01

> **Historical archive.** This document is retained for implementation history
> and is not part of the current product contract.

Mouseion no longer connects to learner-owned OPDS catalogs. Connection setup, Manage sources, Sync now, the periodic sync, the per-connection Catalog index, Catalog entry cover retrieval and the `/jobs` Catalog sync list are gone; their queued jobs are discarded and their connection data is deleted by migrations 107 and 108. The tables stay until a follow-up drops them. It describes no current behavior. Originally implemented 2026-09-02, retired 2026-12-01.

## What replaced it

- A learner's own books arrive by **Calibre push**, not by sync: see the
  [Calibre push feature](../../features/calibre-push.md) and
  [ADR 0144](../../adr/0144-push-from-calibre-and-serve-a-reading-feed.md).
- The **Catalog** at `/catalogs` shows only the built-in Classical catalog and
  points to **Calibre library settings** on `/devices` when nothing is listed.
- A Book that was added from a retired catalog entry and never pushed asks to be
  pushed from Calibre; preparing it makes no network request. See
  [Reading workflow](../../features/reading-workflow.md).
- Covers come from the Calibre push; a cover a Book selected from a Catalog
  entry before the retirement stays until a push replaces it (ADR 0147
  decision 5). See [Book covers](../../features/book-covers.md).

The earlier metadata-first contract
([ADR 0041](../../adr/0041-catalog-sync-metadata-first.md), with its language scope
in [ADR 0043](../../adr/0043-study-languages-derived-settings-removed.md)) is
historical.
