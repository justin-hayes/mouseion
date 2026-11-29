-- Data-only backfill of the Document digest on existing content revisions (ADR
-- 0142, ADR 0038). The column and the narrowed immutability trigger are in
-- 000084; this file changes data only and no schema.
--
-- The digest is KOReader's partial MD5 of the Catalog file: twelve 1024-byte
-- samples at offsets 0, 1 KiB, 4 KiB, 16 KiB, ... 1 GiB (each 4x the last), an
-- offset at or past the end contributing nothing and a short last sample
-- contributing the bytes that exist. It must equal what internal/download's
-- PartialMD5 computes; the migration test proves that byte for byte.
--
-- A missing digest is acceptable and a wrong one never is, so a revision is
-- filled only when its stored bytes are certainly the Catalog file:
--   * its source is an EPUB (media_type) and the bytes start with the ZIP
--     magic, which excludes Classical revisions (UTF-8 unit text, no
--     epub.import row) even on an EPUB source; and
--   * document_digest IS NULL (idempotency); and
--   * either (A) the owner's epub.import history for the source records a
--     catalog_digest equal to the revision's content_digest, so the stored bytes
--     are, by SHA-256, the Catalog file, whatever the removed_items list says;
--     or (B) the source's history records no catalog_digest (a direct import or
--     an acquisition before ADR 0109, which stored the file as downloaded),
--     lists no removed items anywhere, and the revision is the only ZIP
--     revision of its source.
-- epub.import history names a source, not a revision, so (B) cannot tell which
-- of several revisions a row describes; it fills only when there is exactly one.
-- Slimmed revisions (removed_items non-empty, content_digest not the Catalog's)
-- stay NULL, as do revisions that cannot be matched.
--
-- Owner: whoever runs the deploy; it runs once through the normal migration Up.
-- Idempotent and retry safe: only NULL digests are written, so a re-run fills
-- nothing twice and never overwrites a digest. Locking: one UPDATE in the
-- migration's transaction; it row-locks only the revisions it fills and blocks
-- writers to those rows, not readers. Cost: it hashes at most 12 KiB per row.
-- The 000084 trigger permits exactly NULL -> value on document_digest, so the
-- trigger is not disabled here.
--
-- Recovery from a dirty migration: the file is one statement, so a failure
-- rolls it back and changes no row. Fix the cause, run `migrate force 84` to
-- clear the dirty flag at the last good version, and run Up again.
--
-- Recovery after it completed: forward fix. Rows left NULL are filled when the
-- Catalog file is acquired again. To undo, clear the column in a hand-run
-- transaction; a recorded digest is otherwise never cleared (000084's trigger),
-- so the transaction first replaces public.reject_source_content_revision_change()
-- with a function that allows the UPDATE, then restores 000084's body:
--   BEGIN;
--   CREATE OR REPLACE FUNCTION public.reject_source_content_revision_change() RETURNS trigger
--       LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
--   UPDATE public.source_content_revisions SET document_digest = NULL;  -- or a narrower WHERE
--   -- Then restore the function body from 000084_*.up.sql before COMMIT.
--   COMMIT;
-- Backfilled and acquisition-written digests cannot be told apart: both are the
-- same partial MD5 of the same bytes, and nothing records which wrote it. So
-- clearing removes both, and the acquisition-written ones return when their
-- Catalog file is acquired again; no learner-visible state depends on them.
--
-- Completion check: this counts the revisions the rule above still lets this
-- migration fill and that are NULL. It returns 0 once the backfill has run (and
-- again after any later acquisition fills); revisions the rule leaves NULL (slimmed,
-- ambiguous, unmatched) are not counted.
--   WITH imports AS (
--       -- The epub.import history, defined once: one row per import, naming its
--       -- source (not its revision), whether it recorded a catalog_digest, and how
--       -- many removed items it listed.
--       SELECT h.owner_id,
--              h.details->>'source_material_id' AS source_material_id,
--              h.details->>'catalog_digest' AS catalog_digest,
--              h.details ? 'catalog_digest' AS has_catalog_digest,
--              CASE WHEN jsonb_typeof(h.details->'removed_items') = 'array'
--                   THEN jsonb_array_length(h.details->'removed_items') ELSE 0 END AS removed_count
--       FROM public.processing_history h
--       WHERE h.operation = 'epub.import')
--   SELECT count(*)
--   FROM public.source_content_revisions r
--   JOIN public.source_materials s ON s.owner_id = r.owner_id AND s.id = r.source_material_id
--   WHERE r.document_digest IS NULL
--     AND s.media_type = 'application/epub+zip'
--     AND substring(r.content FROM 1 FOR 4) = '\x504b0304'::bytea
--     AND (
--       EXISTS (
--           SELECT 1 FROM imports i
--           WHERE i.owner_id = r.owner_id AND i.source_material_id = r.source_material_id::text
--             AND i.catalog_digest = r.content_digest)
--       OR (
--           EXISTS (
--               SELECT 1 FROM imports i
--               WHERE i.owner_id = r.owner_id AND i.source_material_id = r.source_material_id::text)
--           AND NOT EXISTS (
--               SELECT 1 FROM imports i
--               WHERE i.owner_id = r.owner_id AND i.source_material_id = r.source_material_id::text
--                 AND (i.has_catalog_digest OR i.removed_count > 0))
--           AND NOT EXISTS (
--               SELECT 1 FROM public.source_content_revisions o
--               WHERE o.owner_id = r.owner_id AND o.source_material_id = r.source_material_id
--                 AND o.revision_id <> r.revision_id AND o.content IS DISTINCT FROM r.content
--                 AND substring(o.content FROM 1 FOR 4) = '\x504b0304'::bytea)));
--
WITH imports AS (
    -- The epub.import history, defined once: one row per import, naming its
    -- source (not its revision), whether it recorded a catalog_digest, and how
    -- many removed items it listed.
    SELECT h.owner_id,
           h.details->>'source_material_id' AS source_material_id,
           h.details->>'catalog_digest' AS catalog_digest,
           h.details ? 'catalog_digest' AS has_catalog_digest,
           CASE WHEN jsonb_typeof(h.details->'removed_items') = 'array'
                THEN jsonb_array_length(h.details->'removed_items') ELSE 0 END AS removed_count
    FROM public.processing_history h
    WHERE h.operation = 'epub.import')
UPDATE public.source_content_revisions r
SET document_digest = (
    SELECT md5(COALESCE(string_agg(substring(r.content FROM o.off + 1 FOR 1024), ''::bytea ORDER BY o.off), ''::bytea))
    FROM unnest(ARRAY[0, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304,
                      16777216, 67108864, 268435456, 1073741824]::integer[]) AS o(off)
    WHERE o.off < octet_length(r.content))
FROM public.source_materials s
WHERE s.owner_id = r.owner_id
  AND s.id = r.source_material_id
  AND r.document_digest IS NULL
  AND s.media_type = 'application/epub+zip'
  AND substring(r.content FROM 1 FOR 4) = '\x504b0304'::bytea
  AND (
    EXISTS (
        SELECT 1 FROM imports i
        WHERE i.owner_id = r.owner_id AND i.source_material_id = r.source_material_id::text
          AND i.catalog_digest = r.content_digest)
    OR (
        EXISTS (
            SELECT 1 FROM imports i
            WHERE i.owner_id = r.owner_id AND i.source_material_id = r.source_material_id::text)
        AND NOT EXISTS (
            SELECT 1 FROM imports i
            WHERE i.owner_id = r.owner_id AND i.source_material_id = r.source_material_id::text
              AND (i.has_catalog_digest OR i.removed_count > 0))
        AND NOT EXISTS (
            SELECT 1 FROM public.source_content_revisions o
            WHERE o.owner_id = r.owner_id AND o.source_material_id = r.source_material_id
              AND o.revision_id <> r.revision_id AND o.content IS DISTINCT FROM r.content
              AND substring(o.content FROM 1 FOR 4) = '\x504b0304'::bytea)));
