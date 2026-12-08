-- Restore the previous Books shape and view definitions for a development or
-- recovery rollback (ADR 0038, ADR 0070). Not a production rollback path.
--
-- It puts books.language_state back with its two original checks, fills every
-- existing Book with 'chosen' because the forward migration guaranteed a
-- non-empty language tag, and makes language_tag nullable again. The two views
-- return to their previous definitions, including the column and the
-- 'chosen'-only concordance filter.
--
-- The unknown state is not recovered: every Book reads 'chosen'. Rows removed
-- by the forward migration (there were none) and the prior per-Book state are
-- not restored.
DROP VIEW public.my_books_evidence;

DROP VIEW public.concordance_occurrences;

ALTER TABLE public.books DROP CONSTRAINT books_language_tag_check;

ALTER TABLE public.books ALTER COLUMN language_tag DROP NOT NULL;

ALTER TABLE public.books ADD COLUMN language_state text;

UPDATE public.books SET language_state = 'chosen';

ALTER TABLE public.books ALTER COLUMN language_state SET NOT NULL;

ALTER TABLE public.books ADD CONSTRAINT books_check CHECK ((((language_state = 'chosen'::text) AND (language_tag IS NOT NULL) AND (language_tag <> ''::text)) OR ((language_state = 'unknown'::text) AND (language_tag IS NULL))));

ALTER TABLE public.books ADD CONSTRAINT books_language_state_check CHECK ((language_state = ANY (ARRAY['unknown'::text, 'chosen'::text])));

CREATE VIEW public.my_books_evidence AS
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
     JOIN public.books b ON (((b.owner_id = ca.owner_id) AND (b.id = ca.book_id) AND (b.language_state = 'chosen'::text) AND (b.language_tag = t.language))))
     JOIN public.source_material_units u ON (((u.owner_id = ca.owner_id) AND (u.source_material_id = ca.source_material_id) AND (u.snapshot_id = ca.snapshot_id) AND (u.unit_id = s.unit_id))));
