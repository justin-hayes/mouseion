-- Screening (ADR 0179): the words a Screening page may offer.

-- name: ListStudyScreeningIdentities :many
-- The effective vocabulary identities with at least one occurrence inside the
-- given Book-absolute Read text ranges, so Screening offers only words the
-- learner has met (ADR 0179 §3, ADR 0159). The ranges are the ones
-- domain.StudyReadTextOf returns, as parallel arrays: a Book id and the
-- half-open start and end of each range in its current analysis.
--
-- The eligibility is ListStudyCandidates': a Book in the study language whose
-- Browse counts are ready at the builder version this file reads. The same
-- vocabulary rules apply: a token on a speaker label, one inside a person
-- entity unless a learner correction names it a word, and an excluded
-- occurrence contribute nothing. A corrected token is read under its decision's lemma, as
-- the frequency forms read it; its part of speech stays the token's, and its
-- discriminator is cleared as selection.Effective clears it.
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id,
         cai.source_material_id, cai.snapshot_id
    FROM current_analysis_identity cai
    JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
     AND b.language_tag = sqlc.arg('language')::text
    JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
     AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
     AND r.language = sqlc.arg('language')::text AND r.builder_version = 5
   WHERE cai.owner_id = sqlc.arg('owner')
),
read_ranges AS MATERIALIZED (
  SELECT (sqlc.arg('books')::uuid[])[i]::uuid AS book_id,
         (sqlc.arg('starts')::bigint[])[i]::bigint AS start_offset,
         (sqlc.arg('ends')::bigint[])[i]::bigint AS end_offset
    FROM generate_subscripts(sqlc.arg('books')::uuid[], 1) AS i
)
SELECT DISTINCT COALESCE(d.canonical_lemma, t.canonical_lemma)::text AS canonical_lemma,
       t.upos::text AS upos,
       CASE WHEN d.canonical_lemma IS NOT NULL AND d.canonical_lemma <> t.canonical_lemma
            THEN ''::text ELSE t.lexical_discriminator::text END AS lexical_discriminator,
       t.dependency::text AS dependency
  FROM read_ranges r
  JOIN eligible e ON e.book_id = r.book_id
  JOIN corpus_sentences s ON s.owner_id = e.owner_id AND s.analysis_run_id = e.analysis_run_id
   AND s.corpus_id = e.corpus_id
  JOIN source_material_units su ON su.owner_id = e.owner_id AND su.source_material_id = e.source_material_id
   AND su.snapshot_id = e.snapshot_id AND su.unit_id = s.unit_id
  JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
   AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
   AND d.analysis_run_id = t.analysis_run_id AND d.corpus_id = t.corpus_id
   AND d.source_document_id = s.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = e.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
       AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE su.start_offset + s.end_offset > r.start_offset
   AND su.start_offset + s.start_offset < r.end_offset
   AND su.start_offset + t.start_offset >= r.start_offset
   AND su.start_offset + t.start_offset < r.end_offset
   AND NOT COALESCE(d.excluded, false)
   AND NOT ((d.canonical_lemma IS NULL OR d.canonical_lemma = t.canonical_lemma)
     AND EXISTS (SELECT 1 FROM corpus_named_entities pe
       WHERE pe.owner_id = e.owner_id AND pe.analysis_run_id = t.analysis_run_id
         AND pe.corpus_id = t.corpus_id AND pe.sentence_ordinal = t.sentence_ordinal
         AND pe.type = 'person'
         AND pe.first_word_ordinal <= t.token_ordinal AND pe.last_word_ordinal >= t.token_ordinal))
   AND NOT EXISTS (SELECT 1 FROM source_material_unit_role_spans rs
     WHERE rs.owner_id = e.owner_id AND rs.source_material_id = e.source_material_id
       AND rs.snapshot_id = e.snapshot_id AND rs.unit_id = s.unit_id AND rs.role = 'speaker'
       AND rs.start_offset < t.end_offset AND rs.end_offset > t.start_offset);
