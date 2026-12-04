-- Reading-driven new words (spec #3261): where a Started Book's Reading
-- position is in reading order, and the word tokens after it.

-- name: ListStudyReadingStarts :many
-- For each asked-for Book: where its upcoming text starts in reading order. The
-- latest progress_sync report whose anchor is placed in the Book's current
-- analysis decides: a sentence-precision anchor starts at the anchored sentence,
-- a unit-precision one at the unit's start, and a Book with no placed anchor at
-- all starts at its beginning. A newer report whose anchor is not placed yet is
-- skipped, so it cannot make the whole Book look unread. Only a Book with a
-- current completed analysis and ready Browse counts contributes. The unread
-- part starts at the same offset (there is no horizon on it).
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id, cai.source_material_id, cai.snapshot_id
    FROM current_analysis_identity cai
    JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
     AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text
    JOIN book_membership m ON m.owner_id = cai.owner_id AND m.book_id = cai.book_id AND m.state = 'active'
    JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
     AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
     AND r.language = sqlc.arg('language')::text AND r.builder_version = 5
   WHERE cai.owner_id = sqlc.arg('owner')::uuid
     AND cai.book_id = ANY(sqlc.arg('books')::uuid[])
),
latest AS MATERIALIZED (
  -- The Book's latest progress_sync report whose anchor is placed in the
  -- Book's current analysis. A statistics report is no Device reading position
  -- and never starts upcoming text.
  SELECT DISTINCT ON (r.book_id) r.id, r.book_id, a.precision, a.unit_id, a.unit_offset, a.sentence_ordinal, a.report_id
    FROM reading_position_reports r
    JOIN eligible e ON e.owner_id = r.owner_id AND e.book_id = r.book_id
    JOIN reading_position_anchors a ON a.report_id = r.id
     AND a.owner_id = e.owner_id AND a.analysis_run_id = e.analysis_run_id AND a.corpus_id = e.corpus_id
   WHERE r.owner_id = sqlc.arg('owner')::uuid AND r.source = 'progress_sync'
   ORDER BY r.book_id, r.recorded_at DESC, r.id DESC
)
SELECT e.book_id::text AS book_id,
       COALESCE(l.precision, '')::text AS precision,
       COALESCE(l.unit_id, '')::text AS unit_id,
       COALESCE(l.unit_offset, 0)::bigint AS unit_offset,
       COALESCE(l.sentence_ordinal, 0)::bigint AS sentence_ordinal,
       CASE
         WHEN l.report_id IS NULL THEN 0
         WHEN l.precision = 'unit' THEN COALESCE(su.start_offset, 0)
         ELSE COALESCE(su.start_offset + cs.start_offset, su.start_offset, 0)
       END::bigint AS start_book_offset
  FROM eligible e
  LEFT JOIN latest l ON l.book_id = e.book_id
  LEFT JOIN source_material_units su ON su.owner_id = e.owner_id
   AND su.source_material_id = e.source_material_id AND su.snapshot_id = e.snapshot_id
   AND su.unit_id = l.unit_id
  LEFT JOIN corpus_sentences cs ON cs.owner_id = e.owner_id
   AND cs.analysis_run_id = e.analysis_run_id AND cs.corpus_id = e.corpus_id
   AND cs.unit_id = l.unit_id AND cs.sentence_ordinal = l.sentence_ordinal
 ORDER BY e.book_id;

-- name: ListStudyUpcomingOccurrencesForBooks :many
-- The tokens of each Book's current analysis at or after its reading-order
-- start, in reading order, with the analyzer's facts and the learner's decision.
-- One read answers every Started Book, so the store does not run one query per
-- Book. The effective identity, corrections, exclusions, person entities and
-- speaker labels are applied in Go, as the word list applies them. The
-- correction applies to the first word of a shared span only (ADR 0150). The
-- offset is Book-absolute: the unit's start plus the token's offset in the unit.
SELECT ca.book_id::text AS book_id,
       t.sentence_ordinal,
       t.token_ordinal,
       cs.unit_id::text AS unit_id,
       t.start_offset::bigint AS token_start,
       t.end_offset::bigint AS token_end,
       t.language::text AS language,
       t.canonical_lemma::text AS canonical_lemma,
       t.upos::text AS upos,
       t.dependency::text AS dependency,
       t.lexical_discriminator::text AS lexical_discriminator,
       COALESCE(t.headword, '')::text AS headword,
       COALESCE(c.canonical_lemma, '')::text AS corrected_lemma,
       COALESCE(c.excluded, false)::boolean AS excluded,
       COALESCE(EXISTS (
         SELECT 1 FROM corpus_named_entities e
          WHERE e.owner_id = t.owner_id AND e.analysis_run_id = t.analysis_run_id
            AND e.corpus_id = t.corpus_id AND e.sentence_ordinal = t.sentence_ordinal
            AND e.type = 'person'
            AND t.token_ordinal BETWEEN e.first_word_ordinal AND e.last_word_ordinal), false)::boolean AS in_person_entity,
       (u.start_offset + t.start_offset)::bigint AS book_start_offset
  FROM current_analysis_identity ca
  JOIN corpus_sentences cs ON cs.owner_id = ca.owner_id AND cs.analysis_run_id = ca.analysis_run_id
   AND cs.corpus_id = ca.corpus_id
  JOIN corpus_tokens t ON t.owner_id = cs.owner_id AND t.analysis_run_id = cs.analysis_run_id
   AND t.corpus_id = cs.corpus_id AND t.sentence_ordinal = cs.sentence_ordinal
  JOIN source_material_units u ON u.owner_id = ca.owner_id
   AND u.source_material_id = ca.source_material_id AND u.snapshot_id = ca.snapshot_id
   AND u.unit_id = cs.unit_id
  LEFT JOIN occurrence_lemma_corrections c ON c.owner_id = ca.owner_id AND c.book_id = ca.book_id
   AND c.corpus_id = ca.corpus_id AND c.analysis_run_id = ca.analysis_run_id
   AND c.source_document_id = cs.unit_id AND c.start_offset = t.start_offset AND c.end_offset = t.end_offset
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = t.owner_id AND dw.analysis_run_id = t.analysis_run_id
       AND dw.corpus_id = t.corpus_id AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE ca.owner_id = sqlc.arg('owner')::uuid
   AND ca.book_id = ANY(sqlc.arg('books')::uuid[])
   AND t.language = sqlc.arg('language')::text
   AND (u.start_offset + t.start_offset) >= (sqlc.arg('from_offsets')::bigint[])[array_position(sqlc.arg('books')::uuid[], ca.book_id)]
 ORDER BY ca.book_id, book_start_offset, t.sentence_ordinal, t.token_ordinal;
