-- CoNLL-U export of a Book's published analysis.

-- name: GetPublishedAnalysisExportHeader :one
-- The published analysis only (ADR 0040): the run the Book's current analysis
-- points at while it still matches the source's content, never a newer run.
SELECT cai.corpus_id::text AS corpus_id, cai.analysis_run_id::text AS analysis_run_id,
       source.language,
       r.analyzer_name, r.analyzer_version, r.config_identity, r.syntax_state,
       COALESCE(r.native_tag_scheme, '')::text AS native_tag_scheme,
       COALESCE(a.normalization_profile, '')::text AS normalization_profile,
       COALESCE(a.normalization_version, '')::text AS normalization_version
FROM current_analysis_identity cai
JOIN source_materials source ON source.owner_id = cai.owner_id
  AND source.id = cai.source_material_id AND source.book_id = cai.book_id
JOIN analysis_runs r ON r.owner_id = cai.owner_id AND r.id = cai.analysis_run_id
JOIN corpora c ON c.owner_id = cai.owner_id AND c.id = cai.corpus_id
LEFT JOIN normalized_corpus_artifacts a ON a.content_hash = c.artifact_hash
WHERE cai.owner_id = sqlc.arg('owner') AND cai.book_id = sqlc.arg('book');

-- name: ListAnalysisExportNamedEntities :many
-- Every Named entity of a run, in sentence and word order.
SELECT sentence_ordinal,
       first_word_ordinal,
       last_word_ordinal,
       type
  FROM corpus_named_entities
 WHERE owner_id = sqlc.arg('owner') AND analysis_run_id = sqlc.arg('analysis_run')
 ORDER BY sentence_ordinal, first_word_ordinal;
