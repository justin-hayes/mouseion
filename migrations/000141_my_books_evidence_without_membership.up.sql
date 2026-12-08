-- Reading and Book detail list every Book (ADR 0167 decision 1, spec #3513,
-- ticket #3518). STRUCTURAL only: my_books_evidence stops joining
-- book_membership, so every Book the learner has is a row. Reading, its
-- counts and filters, Book detail, coverage and Current reading already read
-- this view; no other row changes and no other query is touched here.
--
-- The view keeps every column, its order and its aliases, so the sqlc column
-- overrides (sqlc.yaml) and every consumer stay valid. A Book's language,
-- source evidence and cover resolve exactly as before; only the membership
-- filter goes.
--
-- Compatibility boundary (ADR 0038): book_membership still exists, so an old
-- binary keeps reading and writing it. An old binary's Remove writes
-- state = 'removed'; this view ignores membership, so that write is an ordinary
-- no-op. That is harmless because nothing writes 'removed' after this release,
-- and old and new binaries see the same rows otherwise.
--
-- Ownership: the release operator, through the normal startup migration pass.
-- Expected impact: one CREATE OR REPLACE VIEW, holding a brief lock on the
-- view; no rows are rewritten.
--
-- Idempotent and safe to retry: CREATE OR REPLACE VIEW replaces the body in a
-- single statement, so re-running the migration is harmless.
--
-- Recovery: a failure rolls the statement back but leaves golang-migrate's
-- version dirty, and the server refuses to start. Fix the reported cause, set
-- schema_migrations.version back to 140 with dirty = false, then restart; see
-- doc/operations.md ("Start the rest of the stack").
--
-- Failure detection: a malformed body makes the statement fail and the
-- migration abort; a wrong-but-valid body surfaces at startup as a Reading
-- query error.
--
-- Recovery and rollback: forward-only in production (ADR 0038, ADR 0070).
-- The down migration restores the previous definition, membership join
-- included, as a development and recovery convenience.
CREATE OR REPLACE VIEW public.my_books_evidence AS
 SELECT (b.id)::text AS book_id,
    (b.owner_id)::text AS book_owner_id,
    b.title AS book_title,
    b.metadata_provenance AS book_metadata_provenance,
    b.language_state AS book_language_state,
    COALESCE(b.language_tag, ''::text) AS book_language_tag,
    b.created_at AS book_created_at,
    b.updated_at AS book_updated_at,
    COALESCE(sme.source_id, ''::text) AS source_id,
    COALESCE(sme.source_owner_id, ''::text) AS source_owner_id,
    COALESCE(sme.source_language, ''::text) AS source_language,
    COALESCE(sme.source_identifier, ''::text) AS source_identifier,
    COALESCE(sme.source_title, ''::text) AS source_title,
    COALESCE(sme.source_media_type, ''::text) AS source_media_type,
    COALESCE(sme.content_hash, ''::text) AS source_content_hash,
    COALESCE(sme.content_digest, ''::text) AS source_content_digest,
    COALESCE(sme.content_revision_id, ''::text) AS source_content_revision_id,
    COALESCE(sme.content_snapshot_id, ''::text) AS source_content_snapshot_id,
    COALESCE(sme.digest_version, 0) AS source_digest_version,
    sme.source_created_at,
    (sme.source_id IS NOT NULL) AS acquired,
    COALESCE(sme.analysis_status, ''::text) AS analysis_status,
    COALESCE(sme.analysis_state, ''::text) AS analysis_state,
    COALESCE(sme.analysis_run_id, ''::text) AS analysis_run_id,
    COALESCE(sme.corpus_id, ''::text) AS corpus_id,
    COALESCE(sme.analysis_job_id, (0)::bigint) AS analysis_job_id,
    COALESCE(b.author, ''::text) AS book_author,
    COALESCE(bcs.state, 'none'::text) AS book_cover_state,
    COALESCE(bcs.width, 0) AS book_cover_width,
    COALESCE(bcs.height, 0) AS book_cover_height
   FROM public.books b
     LEFT JOIN ( SELECT source_material_evidence.source_id,
            source_material_evidence.source_owner_id,
            source_material_evidence.source_language,
            source_material_evidence.source_identifier,
            source_material_evidence.source_title,
            source_material_evidence.source_media_type,
            source_material_evidence.book_id,
            source_material_evidence.book_title,
            source_material_evidence.content_hash,
            source_material_evidence.content_digest,
            source_material_evidence.content_revision_id,
            source_material_evidence.content_snapshot_id,
            source_material_evidence.digest_version,
            source_material_evidence.source_created_at,
            source_material_evidence.analysis_status,
            source_material_evidence.analysis_state,
            source_material_evidence.analysis_run_id,
            source_material_evidence.corpus_id,
            source_material_evidence.analysis_job_id,
            source_material_evidence.is_current_analysis,
            source_material_evidence.book_author,
            row_number() OVER (PARTITION BY source_material_evidence.source_owner_id, source_material_evidence.book_id ORDER BY source_material_evidence.is_current_analysis DESC, source_material_evidence.source_created_at DESC, source_material_evidence.source_id DESC) AS source_rn
           FROM public.source_material_evidence) sme ON (sme.source_owner_id = (b.owner_id)::text AND sme.book_id = (b.id)::text AND sme.source_rn = 1)
     LEFT JOIN public.book_cover_states bcs ON (bcs.owner_id = b.owner_id AND bcs.book_id = b.id);
