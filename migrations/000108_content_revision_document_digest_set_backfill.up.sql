-- Data-only backfill of the set of Document digests a content revision accepts
-- (ADR 0149 decision 6, ADR 0038). The table and its insert-only trigger are in
-- 000107; this file inserts rows and changes no schema.
--
-- One row per (owner, revision, digest) is written from two sources:
--   (a) each revision's own document_digest, when it is not NULL. The origin is
--       library_file when a Library file of the revision's Book records the same
--       digest, otherwise catalog_file. A revision with no digest gets no row.
--   (b) each current Library file's own document_digest, for the revision the
--       file is current for (state = 'current', which implies a revision), with
--       origin library_file. When it differs from the revision's digest this adds
--       a second row for that revision.
-- The same digest from both sources is one row: the statement keeps one row per
-- (owner, revision, digest) and ranks library_file first, so the origin never
-- depends on the order of the two sources, even if a current Library file's Book
-- differs from the revision's Book.
-- In (a), a Library file of the Book in any state, pending or current, that
-- records the digest makes the origin library_file (ADR 0149): a pending file
-- still shows the bytes came from the Library.
--
-- This changes data in the set table only. source_content_revisions.document_digest,
-- document_links, reading_position_reports, reading_position_anchors and
-- kosync_documents are neither read for change nor written.
--
-- Owner: whoever runs the deploy; it runs once through the normal migration Up.
-- Idempotent and retry safe: the statement is INSERT ... ON CONFLICT DO NOTHING,
-- so a re-run inserts nothing and never updates a row (000107's trigger rejects
-- every UPDATE). Locking: one INSERT in the migration's transaction; it takes
-- row-level locks only on the rows it adds to the new table, reads the other
-- tables without row locks, and blocks neither readers nor writers of those
-- except as follows. The composite foreign key to source_content_revisions is
-- checked per inserted row, and the check takes a KEY SHARE lock on each
-- referenced revision row until the migration commits. That lock conflicts only
-- with a DELETE of the revision (or its source material, by cascade) and an
-- UPDATE that changes the revision's key; it does not conflict with ordinary
-- updates or reads. Expected deployment impact: a deletion of a Source material
-- or a key change on a revision that runs during the migration waits for it,
-- which is a short pause for one INSERT on a single-owner install (ADR 0038).
--
-- Recovery from a dirty migration: the file is one statement, so a failure rolls
-- it back and changes no row. Fix the cause, run `migrate force 107` to clear the
-- dirty flag at the last good version, and run Up again.
--
-- Recovery after it completed: forward fix. Rows are insert-only, and the rows
-- this backfill writes cannot be told apart from rows the application wrote, so
-- nothing is undone; a missing row is added by running the statement below again
-- by hand. To remove rows anyway, a hand-run transaction first drops the trigger
-- source_content_revision_document_digests_insert_only, deletes the rows, and
-- recreates the trigger from 000107_*.up.sql before COMMIT.
--
-- Completion check: this counts the (revision, digest) pairs the rule above wants
-- that the set does not yet hold. It returns 0 once the backfill has run. It
-- counts missing rows only; it does not check origins.
--   WITH wanted AS (
--       SELECT r.owner_id, r.revision_id, r.document_digest
--       FROM public.source_content_revisions r
--       WHERE r.document_digest IS NOT NULL
--       UNION
--       SELECT lf.owner_id, lf.content_revision_id, lf.document_digest
--       FROM public.library_files lf
--       WHERE lf.state = 'current')
--   SELECT count(*)
--   FROM wanted w
--   WHERE NOT EXISTS (
--       SELECT 1 FROM public.source_content_revision_document_digests d
--       WHERE d.owner_id = w.owner_id AND d.revision_id = w.revision_id
--         AND d.document_digest = w.document_digest);
INSERT INTO public.source_content_revision_document_digests (owner_id, revision_id, document_digest, origin)
SELECT DISTINCT ON (c.owner_id, c.revision_id, c.document_digest)
       c.owner_id, c.revision_id, c.document_digest, c.origin
FROM (
    SELECT r.owner_id, r.revision_id, r.document_digest,
           CASE WHEN EXISTS (
                    SELECT 1 FROM public.library_files lf
                    WHERE lf.owner_id = r.owner_id AND lf.book_id = s.book_id
                      AND lf.document_digest = r.document_digest)
                THEN 'library_file' ELSE 'catalog_file' END AS origin
    FROM public.source_content_revisions r
    JOIN public.source_materials s ON s.owner_id = r.owner_id AND s.id = r.source_material_id
    WHERE r.document_digest IS NOT NULL
    UNION ALL
    SELECT lf.owner_id, lf.content_revision_id, lf.document_digest, 'library_file'
    FROM public.library_files lf
    WHERE lf.state = 'current') c
ORDER BY c.owner_id, c.revision_id, c.document_digest,
         CASE c.origin WHEN 'library_file' THEN 0 ELSE 1 END
ON CONFLICT DO NOTHING;
