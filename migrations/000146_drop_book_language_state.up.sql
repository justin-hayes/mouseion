-- Every Book has a Book language (ADR 0167, spec #3543, ticket #3549). The
-- unknown-language state is retired, so the schema can no longer hold a Book
-- without one: this STRUCTURAL migration drops books.language_state and its
-- checks and makes books.language_tag required and non-empty.
--
-- Nothing replaces the column. `language_tag` already carries the language,
-- and a Book's language is corrected by a Calibre re-push; the stored state
-- only distinguished "the learner has not chosen a language yet", which the
-- product no longer offers.
--
-- The two views whose definitions read the column are dropped and recreated
-- without it. A view that loses an output column cannot be replaced in place,
-- and a column cannot be dropped while a view depends on it, so the views go
-- first and come back after the column. No other view or function depends on
-- either view.
--
-- Compatibility boundary (ADR 0038): the previous application version still
-- reads and writes language_state, so it must not run against this schema.
-- Stop it before the startup migration pass applies this file. The down script
-- restores the previous schema, but it is a development and recovery
-- convenience, not a production rollback path.
--
-- Precondition: every Book has a non-empty language tag. A Book without one
-- cannot be represented after this migration and is refused below, loudly,
-- before anything changes; no Book is deleted or given a guessed language.
-- Before this migration, books_check couples the two columns: a tag is allowed
-- only with language_state = 'chosen', and no tag only with 'unknown'. Fixing
-- a language-less Book therefore means setting language_tag and
-- language_state = 'chosen' together in one UPDATE; setting the tag alone
-- violates books_check.
--
-- Ownership: the release operator, through the normal startup migration pass.
-- Expected impact: two DROP VIEWs, one DROP COLUMN (which drops the two checks
-- that name it), one SET NOT NULL and one ADD CONSTRAINT on books, then two
-- CREATE VIEWs. Locks are ACCESS EXCLUSIVE on books, my_books_evidence and
-- concordance_occurrences. No rows are rewritten, but SET NOT NULL and the new
-- CHECK each validate every existing row by scanning books, and both run while
-- holding the ACCESS EXCLUSIVE lock, so writes to books wait for those scans.
-- The pause is short for a personal library and grows with the table.
--
-- Idempotent and safe to retry: golang-migrate records the version and runs
-- this file once, as one transaction. A failed run rolls the schema back apart
-- from golang-migrate's dirty version.
--
-- Recovery: a failure leaves golang-migrate's version dirty and the server
-- refuses to start. Fix the reported cause. A Book named by the precondition
-- needs language_tag set and language_state = 'chosen' set together, as above.
-- Then reconcile the recorded version with the schema: if books.language_state
-- still exists the migration did not commit, so set schema_migrations.version
-- to 145 with dirty = false; if it is gone the migration committed, so set 146
-- with dirty = false. Then restart; see doc/operations.md ("Start the rest of
-- the stack").
--
-- Failure detection: a Book without a language tag makes the precondition
-- raise; a missed dependent makes the DROP COLUMN fail; a wrong-but-valid view
-- body surfaces at startup as a Reading or concordance query error.
--
-- Rollback: forward-only in production (ADR 0038, ADR 0070). The down script
-- restores the column, its checks, the nullable tag and the previous view
-- definitions for development and recovery only. Every restored Book reads
-- 'chosen', so no formerly-unknown Book is recovered as unknown.
DO $$
DECLARE
    missing integer;
BEGIN
    SELECT count(*) INTO missing
      FROM public.books
     WHERE language_tag IS NULL OR language_tag = '';
    IF missing > 0 THEN
        RAISE EXCEPTION 'books.language_tag is required but % Book(s) have no language tag; set language_tag and language_state = ''chosen'' together before migrating', missing;
    END IF;
END
$$;

DROP VIEW public.my_books_evidence;

DROP VIEW public.concordance_occurrences;

ALTER TABLE public.books DROP COLUMN language_state;

ALTER TABLE public.books ALTER COLUMN language_tag SET NOT NULL;

ALTER TABLE public.books ADD CONSTRAINT books_language_tag_check CHECK (language_tag <> '');

CREATE VIEW public.my_books_evidence AS
 SELECT (b.id)::text AS book_id,
    (b.owner_id)::text AS book_owner_id,
    b.title AS book_title,
    b.metadata_provenance AS book_metadata_provenance,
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

CREATE VIEW public.concordance_occurrences AS
 SELECT t.owner_id,
    t.language,
    t.surface,
    t.canonical_lemma,
    t.upos,
    t.dependency,
    t.head AS head_ordinal,
    head.surface AS head_surface,
    s.sentence_text,
    (t.start_offset - s.start_offset) AS sentence_start_offset,
    (t.end_offset - s.start_offset) AS sentence_end_offset,
    t.start_offset AS unit_start_offset,
    t.end_offset AS unit_end_offset,
    (u.start_offset + t.start_offset) AS book_start_offset,
    (u.start_offset + t.end_offset) AS book_end_offset,
    (ca.book_id)::text AS book_id,
    b.title AS book_title,
    (ca.source_material_id)::text AS source_material_id,
    (ca.analysis_run_id)::text AS analysis_run_id,
    (ca.corpus_id)::text AS corpus_id,
    u.unit_id,
    u.title AS chapter_title,
    u.unit_order,
    s.sentence_ordinal,
    t.token_ordinal
   FROM (((((public.corpus_tokens t
     JOIN public.corpus_sentences s ON (((s.owner_id = t.owner_id) AND (s.analysis_run_id = t.analysis_run_id) AND (s.corpus_id = t.corpus_id) AND (s.sentence_ordinal = t.sentence_ordinal))))
     LEFT JOIN public.corpus_tokens head ON (((head.owner_id = t.owner_id) AND (head.language = t.language) AND (head.analysis_run_id = t.analysis_run_id) AND (head.corpus_id = t.corpus_id) AND (head.sentence_ordinal = t.sentence_ordinal) AND (head.token_ordinal = t.head))))
     JOIN public.current_analysis_identity ca ON (((ca.owner_id = t.owner_id) AND (ca.analysis_run_id = t.analysis_run_id) AND (ca.corpus_id = t.corpus_id))))
     JOIN public.books b ON (((b.owner_id = ca.owner_id) AND (b.id = ca.book_id) AND (b.language_tag = t.language))))
     JOIN public.source_material_units u ON (((u.owner_id = ca.owner_id) AND (u.source_material_id = ca.source_material_id) AND (u.snapshot_id = ca.snapshot_id) AND (u.unit_id = s.unit_id))));
