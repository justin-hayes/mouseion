-- Review contexts (ADR 0157, spec #3281, ticket #3284). A Mature review rotates
-- to another sentence where the word has its Learned meaning. Preparation
-- stores assessed occurrences; the review log records the context a graded
-- review used, and a context is used exactly when the log references it.

-- name: ListStudyReviewContexts :many
-- The owner's contexts in the study language (or of one word when progress is
-- not empty), oldest first. used is true once a graded review has shown the
-- context; such a context is never shown again.
SELECT c.id::text AS id, c.progress_id::text AS progress_id, p.item_kind,
       c.agreement, c.reason,
       c.book_id::text AS book_id, c.analysis_run_id::text AS analysis_run_id, c.corpus_id::text AS corpus_id,
       c.sentence_ordinal, c.token_ordinal, c.sentence, c.target_word, c.gloss,
       c.sentence_translation, c.sentence_translation_targets,
       c.cited_sense_ids, c.cited_entry_ids, c.dictionary_pin,
       c.form_surface, c.form_features, c.form_split,
       c.ranking_step, COALESCE(c.seeded_from_fluency_context_id::text, '')::text AS seeded_from_fluency_context_id, c.created_at,
       EXISTS (SELECT 1 FROM study_review_log l
                WHERE l.owner_id = c.owner_id AND l.review_context_id = c.id)::boolean AS used
  FROM study_review_context c
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
 WHERE c.owner_id = sqlc.arg('owner')::uuid
   AND (sqlc.arg('language')::text = '' OR p.language = sqlc.arg('language')::text)
   AND (sqlc.arg('progress')::text = '' OR c.progress_id::text = sqlc.arg('progress')::text)
 ORDER BY c.created_at, c.id;

-- name: UpsertStudyReviewContextScan :exec
-- Records that a scan of the word found no unassessed Review-context
-- candidate. A later scan replaces the time; a word that is not the owner's
-- records nothing.
INSERT INTO study_review_context_scan (owner_id, progress_id, exhausted_at)
SELECT p.owner_id, p.id, sqlc.arg('exhausted_at')::timestamptz
  FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('progress')
ON CONFLICT (owner_id, progress_id) DO UPDATE SET exhausted_at = EXCLUDED.exhausted_at;

-- name: ListStudyReviewContextScans :many
-- The Review-context scans of the owner's words in the study language, each
-- with the word's last lapse: its newest "again" review; the Unix epoch means
-- it never lapsed.
SELECT s.progress_id::text AS progress_id, s.exhausted_at,
       COALESCE((SELECT max(l.reviewed_at) FROM study_review_log l
                  WHERE l.owner_id = s.owner_id AND l.progress_id = s.progress_id AND l.grade = 'again'), 'epoch'::timestamptz)::timestamptz AS last_lapse_at
  FROM study_review_context_scan s
  JOIN study_progress p ON p.owner_id = s.owner_id AND p.id = s.progress_id
 WHERE s.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language');

-- name: InsertStudyReviewContext :one
-- Stores one assessed occurrence of a word. An occurrence already assessed for
-- the word returns no row.
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason,
                                  book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
                                  sentence, target_word, gloss, sentence_translation, sentence_translation_targets,
                                  cited_sense_ids, cited_entry_ids, dictionary_pin,
                                  form_surface, form_features, form_split, ranking_step,
                                  seeded_from_fluency_context_id)
SELECT p.owner_id, p.id, sqlc.arg('agreement'), sqlc.arg('reason'),
       sqlc.arg('book'), sqlc.arg('analysis_run'), sqlc.arg('corpus'), sqlc.arg('sentence_ordinal'), sqlc.arg('token_ordinal'),
       sqlc.arg('sentence'), sqlc.arg('target_word'), sqlc.arg('gloss'), sqlc.arg('sentence_translation'),
       sqlc.arg('sentence_translation_targets')::jsonb,
       sqlc.arg('cited_sense_ids')::text[], sqlc.arg('cited_entry_ids')::text[], sqlc.arg('dictionary_pin'),
       sqlc.arg('form_surface'), sqlc.arg('form_features'), sqlc.arg('form_split'), sqlc.arg('ranking_step')::smallint,
       sqlc.narg('seeded_from_fluency_context_id')::uuid
  FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('progress')
ON CONFLICT (owner_id, progress_id, analysis_run_id, sentence_ordinal, token_ordinal) DO NOTHING
RETURNING id::text AS id;
