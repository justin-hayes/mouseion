# ADR 0199: Files live in S3-compatible object storage

Status: **Accepted** · Date: 2026-12-18 · Author: Justin + OpenCode

Supersedes where files are kept in
[ADR 0077](0077-catalog-supplied-book-covers.md) (a cover's image in a
PostgreSQL relation),
[ADR 0109](0109-retained-epub-from-catalog-acquisition.md) (source bytes in
`bytea`), [ADR 0144](0144-push-from-calibre-and-serve-a-reading-feed.md)
decision 7 (the Library file on a file volume) and
[ADR 0163](0163-classical-library-files-generated-by-mouseion.md) decision 11
(the generated Library file on that volume). What each of those ADRs keeps,
and why, is unchanged. The stored shape is settled here, before any SQL is
written ([ADR 0038](0038-schema-change-governance.md),
[ADR 0070](0070-migration-and-documentation-reboot.md)).

## Context

Mouseion keeps its files in two places today:

- **PostgreSQL `bytea`:** source bytes, the Retained EPUB and extracted
  snapshots (`source_materials.content`, `source_content_revisions.content`),
  and cover images (`book_covers`, `book_pushed_covers`).
- **The `library-files` Docker volume:** Library files, pushed or generated,
  through `internal/libraryfile`, named by their SHA-256.

The owner intends to run S3-compatible object storage as part of their own
infrastructure. Mouseion should be able to move onto it by changing
configuration, without changing code, and its files should live in one kind of
store until then.

Neither smaller dumps nor simpler backups motivates this change. Measured on
2026-12-18:

- The production database is 939 MB. `corpus_tokens` (667 MB) and
  `shared_lemmas` (132 MB) dominate it.
- Every `bytea` file column together holds under 10 MB, and the Library file
  volume holds 11.4 MB.

Analysis output grows about 500 times faster per Book than its source does.
Backups stay as they are until the owner's infrastructure store exists.

## Decision

1. **One S3-compatible store holds every file Mouseion keeps:**
   - Library files (pushed and generated);
   - source bytes, the Retained EPUB and extracted snapshots;
   - cover images.

   PostgreSQL keeps only references to them, alongside the metadata and
   provenance it already holds.
2. **Garage stands in until the owner's store exists.** Compose runs a
   single-node Garage (`replication_factor = 1`) with no published ports.
   - A one-shot `garage-init` service, safe to run again, imports the access key
     from `.env`, creates the `mouseion` bucket and grants the key access to it.
   - `web` starts only after `garage-init` completes.
3. **Only the portable S3 API is used.** Mouseion calls PutObject, GetObject,
   HeadObject, HeadBucket, DeleteObject, ListObjectsV2 and multipart uploads,
   through `aws-sdk-go-v2` with path-style addressing.
   - It uses no store-specific admin API, and no versioning, object lock or
     lifecycle rules.
   - Changing the store (to RustFS, or to the owner's infrastructure) is a
     configuration change plus a bucket copy.
4. **One bucket, one prefix per kind:** `library-files/`, `sources/` and
   `covers/`, with the SHA-256 of the content as the key below the prefix.
   An object is never overwritten.
5. **Write the object, then commit the reference.** An object is written before
   the transaction that references it commits.
   - Deleting or superseding a row never deletes an object inline.
   - A periodic River job deletes objects that no row references, once they
     are older than a grace period.
   - A crash can leave an orphan object, which the sweep removes, but never a
     reference to a missing object.
   - The sweep replaces `libraryfile`'s push and deletion lock and its
     `RemoveUnreferenced`.
6. **S3 is the only backend.** A small `ObjectStore` seam takes and returns
   `[]byte`, as today's callers do; streaming is a separate decision.
   - Unit tests use an in-memory fake.
   - Integration tests use a reusable Garage container through Testcontainers,
     in the same way they use PostgreSQL.
   - `cmd/fixtureserver` is unaffected.
7. **`web` serves files itself.** Covers, the Reading feed's downloads and every
   other file reach clients through `web` as they do today. Mouseion issues no
   presigned URLs, so devices never reach the store.
8. **Configuration and failure:**
   - `web` reads `MOUSEION_S3_ENDPOINT`, `MOUSEION_S3_BUCKET`,
     `MOUSEION_S3_ACCESS_KEY_ID`, `MOUSEION_S3_SECRET_ACCESS_KEY` and
     `MOUSEION_S3_REGION`.
   - At startup `web` calls HeadBucket and exits with a clear error if the
     call fails.
   - Once `web` is running, a failed read fails that request with 503.
   - Readiness does not probe the store, so a store outage does not restart
     the app.
9. **Moving existing files:**
   - A successor migration adds the object-key columns.
   - Before `web` serves, an idempotent startup backfill copies every `bytea`
     file and every file on the `library-files` volume into the bucket and sets
     its key.
   - A later release drops the `bytea` columns and the `library-files` volume,
     once the backfill has been verified. Data backfill and structural DDL ship
     separately.
10. **What stays where it is:**
    - **Stanza and HuggingFace models stay on their volumes**
      ([ADR 0063](0063-stanza-models-on-volume.md)).
      Stanza loads only from a local directory, and the volume is already the
      cache. The NLP service gets no S3 credentials and no S3 dependency.
    - **Acquisition temp files stay on local disk.** They are scratch space,
      not kept files.
    - **The dictionary index stays a read-only bind mount.** It is a build
      artifact.

## Consequences

- PostgreSQL and the store must be backed up together. Until the owner's
  infrastructure store exists, that means `pg_dump` plus a copy of Garage's
  volumes, as the Library file volume is copied today.
- `make dev` and the integration suite need Garage running, as they need
  PostgreSQL.
- Reading a file costs a network round trip inside Compose instead of a
  `bytea` read or a local open. At ≤100 MiB per file and `[]byte` callers, this
  is acceptable.
- Every kind of file follows one rule for keeping and sweeping, where today
  each store has its own.

## Alternatives considered

- **Keep `bytea` and the volume.** This is how Mouseion stores files today. It
  would be dropped because moving onto the owner's store would then be a code
  change, and because files follow two storage rules instead of one.
- **Covers stay in PostgreSQL**, as ADR 0077 decided because Mouseion then had
  no object store. Rejected for consistency once a store exists. Covers are
  small, but they are files like any other.
- **MinIO.** Rejected: its community edition is in maintenance mode.
- **RustFS.** Its 1.0 shipped in September 2026. Rejected for now because of
  about 28 security advisories between May and December 2026 and a CLA that
  permits relicensing. Decision 3 keeps it a drop-in alternative.
- **A model mirror bucket for `nlp-init`.** Rejected: models need a local
  directory anyway, the volume already caches them, and pinned checksums
  already guard against upstream drift. ADR 0063's source swap remains
  available when there are several NLP hosts.
- **Presigned URLs.** Rejected: devices would need to reach the store over the
  tailnet, at an address that works both inside and outside Compose.
- **A filesystem backend alongside S3.** Rejected: two production paths to keep
  correct, for no current deployment that needs them.

---

## Amendment (2026-12-23): external S3 stores are supported

A Compose deployment may use an S3-compatible store outside the stack over
verified TLS (`compose.external-s3.yaml`; see the
[Operations Guide](../operations.md)), instead of the bundled `garage` service.
The bundled Garage remains the default for a self-contained installation.

The external store's certificate may come from a private CA, trusted by `web`
through `AWS_CA_BUNDLE` from `MOUSEION_S3_CA_FILE`; trust is not widened for
other connections. Backups of an external store belong to whoever runs that
store; the `garage-data` and `garage-meta` volume backups apply only to the
bundled default.

