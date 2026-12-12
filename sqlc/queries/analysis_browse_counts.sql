-- Browse count rebuilds (ADR 0087). Analysis owns the rebuild job's
-- transaction and River enqueue; these are the reads that decide which current
-- analysis to build from, whether it is still current, and which Books are
-- missing a ready projection.

-- name: LoadBrowseCountAnalysis :one
-- The identity a queued Browse count rebuild builds from: its Source material,
-- run, Corpus and language. A run that is no longer current has no row, so the
-- worker treats the queued projection as obsolete.
SELECT cai.source_material_id, cai.analysis_run_id, cai.corpus_id, source.language
FROM current_analysis_identity cai
JOIN source_materials source ON source.owner_id = cai.owner_id AND source.id = cai.source_material_id
WHERE cai.owner_id = sqlc.arg(owner_id)::uuid
  AND cai.book_id = sqlc.arg(book_id)::uuid
  AND cai.analysis_run_id = sqlc.arg(analysis_run_id)::uuid;

-- name: BrowseCountIdentityIsCurrent :one
-- Whether the analysis a rebuild scanned is still current. The rebuild builds
-- and publishes in one transaction and rolls back when this is false, so a new
-- analysis is never overwritten by a rebuild that raced it.
SELECT EXISTS (
  SELECT 1
  FROM current_analysis_identity
  WHERE owner_id = sqlc.arg(owner_id)::uuid
    AND book_id = sqlc.arg(book_id)::uuid
    AND analysis_run_id = sqlc.arg(analysis_run_id)::uuid
    AND corpus_id = sqlc.arg(corpus_id)::uuid
);

-- name: ListBrowseCountRebuildTargets :many
-- The Books whose Browse counts are not ready for their current analysis at the
-- builder version, so reconciliation queues one rebuild for each. A Book whose
-- readiness names another analysis, language or version is not ready.
SELECT cai.owner_id, cai.book_id, cai.analysis_run_id
FROM current_analysis_identity cai
JOIN source_materials source ON source.owner_id = cai.owner_id AND source.id = cai.source_material_id
LEFT JOIN vocabulary_browse_count_readiness ready ON ready.owner_id = cai.owner_id AND ready.book_id = cai.book_id
  AND ready.analysis_run_id = cai.analysis_run_id AND ready.corpus_id = cai.corpus_id
  AND ready.language = source.language AND ready.builder_version = sqlc.arg(builder_version)::int
WHERE ready.owner_id IS NULL
ORDER BY cai.owner_id, cai.book_id;

-- name: BrowseCountCurrentRun :one
-- The current analysis run for a Book. A Book without a current analysis has no
-- row, so there is nothing to rebuild.
SELECT cai.analysis_run_id
FROM current_analysis_identity cai
WHERE cai.owner_id = sqlc.arg(owner_id)::uuid
  AND cai.book_id = sqlc.arg(book_id)::uuid;

-- name: BrowseCountsAreReady :one
-- Whether a Book's current analysis has a ready Browse count projection at the
-- builder version. A Book whose readiness names another analysis, language or
-- version needs a rebuild before a reader may see its counts.
SELECT EXISTS (
  SELECT 1
  FROM current_analysis_identity cai
  JOIN source_materials source ON source.owner_id = cai.owner_id AND source.id = cai.source_material_id
  JOIN vocabulary_browse_count_readiness ready ON ready.owner_id = cai.owner_id AND ready.book_id = cai.book_id
    AND ready.analysis_run_id = cai.analysis_run_id AND ready.corpus_id = cai.corpus_id
    AND ready.language = source.language AND ready.builder_version = sqlc.arg(builder_version)::int
  WHERE cai.owner_id = sqlc.arg(owner_id)::uuid AND cai.book_id = sqlc.arg(book_id)::uuid
);

-- name: BrowseCountIdiomCountsAreReady :one
-- Whether a Book's Idiom candidate counts are ready for its current analysis at
-- the Idiom count builder version. A decision can follow when the Browse counts
-- themselves need no rebuild, so its Idiom rebuild is queued whenever this is
-- false.
SELECT EXISTS (
  SELECT 1
  FROM idiom_candidate_count_readiness readiness
  JOIN current_analysis_identity cai ON cai.owner_id = readiness.owner_id AND cai.book_id = readiness.book_id
    AND cai.analysis_run_id = readiness.analysis_run_id AND cai.corpus_id = readiness.corpus_id
  WHERE readiness.owner_id = sqlc.arg(owner_id)::uuid
    AND readiness.book_id = sqlc.arg(book_id)::uuid
    AND readiness.builder_version = sqlc.arg(builder_version)::int
);
