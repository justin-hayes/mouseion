-- Analysis update: the offers compared against the published EPUB analysis or
-- the classical prepared-definition record, the confirmation revalidated under
-- lock, and the advisory lock that serializes updates (ADR 0107, ADR 0116).

-- name: LockOwnerAnalysis :exec
-- Serialize Analysis submissions and updates for one learner on the caller's
-- transaction, so a confirmation revalidates against the analysis a concurrent
-- update left behind.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(owner_id)::text, 191));

-- name: ListPublishedAnalysisUpdates :many
-- The published EPUB analyses of the sources an offer lookup asked about. The
-- normalization identity comes from the artifact, so runs created before ADR
-- 0107 are judged without a backfill.
SELECT cai.source_material_id,s.language,cai.analysis_run_id,
	r.analyzer_name,r.analyzer_version,r.config_identity,r.snapshot_id,r.content_revision_id,
	a.normalization_profile,a.normalization_version,
	(SELECT count(*) FROM occurrence_lemma_corrections o WHERE o.owner_id=cai.owner_id AND o.book_id=cai.book_id AND o.analysis_run_id=cai.analysis_run_id AND NOT o.excluded),
	(SELECT count(*) FROM occurrence_lemma_corrections o WHERE o.owner_id=cai.owner_id AND o.book_id=cai.book_id AND o.analysis_run_id=cai.analysis_run_id AND o.excluded)
FROM current_analysis_identity cai
JOIN source_materials s ON s.owner_id=cai.owner_id AND s.id=cai.source_material_id
JOIN analysis_runs r ON r.owner_id=cai.owner_id AND r.id=cai.analysis_run_id
JOIN corpora c ON c.owner_id=cai.owner_id AND c.id=cai.corpus_id
JOIN normalized_corpus_artifacts a ON a.content_hash=c.artifact_hash
WHERE cai.owner_id=sqlc.arg(owner_id)::uuid AND s.media_type='application/epub+zip'
	AND cai.source_material_id=ANY(sqlc.arg(source_ids)::uuid[]);

-- name: GetPublishedAnalysisUpdate :one
-- One Book's published EPUB analysis, revalidated under the analysis lock
-- before an update is queued. No row means the published analysis is no longer
-- current, so the offer changed.
SELECT cai.source_material_id,s.language,cai.analysis_run_id,
	r.analyzer_name,r.analyzer_version,r.config_identity,r.snapshot_id,r.content_revision_id,
	a.normalization_profile,a.normalization_version,
	(SELECT count(*) FROM occurrence_lemma_corrections o WHERE o.owner_id=cai.owner_id AND o.book_id=cai.book_id AND o.analysis_run_id=cai.analysis_run_id AND NOT o.excluded),
	(SELECT count(*) FROM occurrence_lemma_corrections o WHERE o.owner_id=cai.owner_id AND o.book_id=cai.book_id AND o.analysis_run_id=cai.analysis_run_id AND o.excluded)
FROM current_analysis_identity cai
JOIN source_materials s ON s.owner_id=cai.owner_id AND s.id=cai.source_material_id
JOIN analysis_runs r ON r.owner_id=cai.owner_id AND r.id=cai.analysis_run_id
JOIN corpora c ON c.owner_id=cai.owner_id AND c.id=cai.corpus_id
JOIN normalized_corpus_artifacts a ON a.content_hash=c.artifact_hash
WHERE cai.owner_id=sqlc.arg(owner_id)::uuid AND s.media_type='application/epub+zip'
	AND cai.book_id=sqlc.arg(book_id)::uuid AND cai.source_material_id=sqlc.arg(source_material_id)::uuid;

-- name: ListClassicalAnalysisUpdates :many
-- The imported classical Books whose prepared definition differs from the
-- current Reading unit. A left-joined prepared record of another revision still
-- carries its source pin and interpretation version; the caller decides whether
-- those match (ADR 0116). A missing record is an update.
SELECT cai.source_material_id, cai.analysis_run_id,
	ru.interpretation_version, ru.source_file_sha256, ru.revision,
	p.definition_revision, p.source_file_sha256, p.interpretation_version,
	(SELECT count(*) FROM occurrence_lemma_corrections o
	 WHERE o.owner_id=cai.owner_id AND o.book_id=cai.book_id
	   AND o.analysis_run_id=cai.analysis_run_id AND NOT o.excluded),
	(SELECT count(*) FROM occurrence_lemma_corrections o
	 WHERE o.owner_id=cai.owner_id AND o.book_id=cai.book_id
	   AND o.analysis_run_id=cai.analysis_run_id AND o.excluded)
FROM current_analysis_identity cai
JOIN source_materials s ON s.owner_id=cai.owner_id AND s.id=cai.source_material_id
JOIN book_reading_units bru ON bru.owner_id=cai.owner_id AND bru.book_id=cai.book_id
JOIN reading_units ru ON ru.id=bru.reading_unit_id
LEFT JOIN classical_prepared_definitions p
  ON p.owner_id=cai.owner_id AND p.book_id=cai.book_id
WHERE cai.owner_id=sqlc.arg(owner_id)::uuid AND cai.source_material_id=ANY(sqlc.arg(source_ids)::uuid[])
  AND s.media_type=sqlc.arg(media_type)::text AND ru.withdrawn=false;

-- name: CompletedAnalysisRunMatches :one
-- Whether a completed run's artifact records the target normalization identity.
-- The Go-side parts are already in the run key.
SELECT EXISTS(
	SELECT 1 FROM analysis_runs r
	JOIN corpora c ON c.owner_id=r.owner_id AND c.id=r.corpus_id AND c.analysis_run_id=r.id
	JOIN normalized_corpus_artifacts a ON a.content_hash=c.artifact_hash
	WHERE r.owner_id=sqlc.arg(owner_id)::uuid AND r.id=sqlc.arg(run_id)::uuid
	  AND a.normalization_profile=sqlc.arg(normalization_profile)::text
	  AND a.normalization_version=sqlc.arg(normalization_version)::text
);
