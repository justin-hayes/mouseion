-- CoNLL-U export of a Book's published analysis.

-- name: GetPublishedAnalysisExportHeader :one
-- The published analysis only (ADR 0040): the run the Book's current analysis
-- points at while it still matches the source's content, never a newer run.
SELECT cai.corpus_id::text AS corpus_id, cai.analysis_run_id::text AS analysis_run_id,
       source.language,
       r.analyzer_name, r.analyzer_version, r.config_identity, r.syntax_state,
       COALESCE(a.normalization_profile, '')::text AS normalization_profile,
       COALESCE(a.normalization_version, '')::text AS normalization_version
FROM current_analysis_identity cai
JOIN source_materials source ON source.owner_id = cai.owner_id
  AND source.id = cai.source_material_id AND source.book_id = cai.book_id
JOIN analysis_runs r ON r.owner_id = cai.owner_id AND r.id = cai.analysis_run_id
JOIN corpora c ON c.owner_id = cai.owner_id AND c.id = cai.corpus_id
LEFT JOIN normalized_corpus_artifacts a ON a.content_hash = c.artifact_hash
WHERE cai.owner_id = sqlc.arg('owner') AND cai.book_id = sqlc.arg('book');

-- name: ListAnalysisExportMultiwordTokens :many
-- The published run's Multiword tokens by sentence, in word order. A run from
-- before they were stored has none, so its export carries no range line.
SELECT m.sentence_ordinal,
       m.first_word_ordinal,
       m.last_word_ordinal,
       m.written_form,
       m.start_offset,
       m.end_offset
  FROM corpus_multiword_tokens m
 WHERE m.owner_id = sqlc.arg('owner')
   AND m.corpus_id = sqlc.arg('corpus')
   AND m.analysis_run_id = sqlc.arg('analysis_run')
 ORDER BY m.sentence_ordinal, m.first_word_ordinal;
