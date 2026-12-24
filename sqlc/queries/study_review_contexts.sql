-- Review contexts (ADR 0157, spec #3281, ticket #3284). A Mature review rotates
-- to another sentence where the word has its Learned meaning. Preparation
-- stores assessed occurrences; the review log records the context a graded
-- review used, and a context is used exactly when the log references it.

-- name: ListStudyReviewContexts :many
-- The owner's contexts in the study language (or of one word when progress is
-- not empty), oldest first. used is true once a graded review has shown the
-- context; such a context is never shown again. Retirement by an
-- Unsuitable-context report is read with the word's reports, in every run the
-- sentence is known in.
SELECT c.id::text AS id, c.progress_id::text AS progress_id, p.item_kind,
       c.agreement, c.reason,
       c.book_id::text AS book_id, c.analysis_run_id::text AS analysis_run_id, c.corpus_id::text AS corpus_id,
       c.sentence_ordinal, c.token_ordinal, c.sentence, c.target_word, c.gloss,
       c.sentence_translation, c.sentence_translation_targets,
       c.cited_sense_ids, c.cited_entry_ids, c.dictionary_pin,
       c.form_surface, c.form_features, c.form_split, c.matched_token_ordinals,
       c.ranking_step, c.created_at,
       EXISTS (SELECT 1 FROM study_review_log l
                WHERE l.owner_id = c.owner_id AND l.review_context_id = c.id)::boolean AS used
  FROM study_review_context c
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
 WHERE c.owner_id = sqlc.arg('owner')::uuid
   AND (sqlc.arg('language')::text = '' OR p.language = sqlc.arg('language')::text)
   AND (sqlc.arg('progress')::text = '' OR c.progress_id::text = sqlc.arg('progress')::text)
 ORDER BY c.created_at, c.id;

-- name: ListStudyReviewContextCurrentSentences :many
-- Every stored context of the owner's words in the study language (or of one
-- word when progress is not empty), with the token it was stored from, the same
-- token in the Book's current analysis found by its locator, the sentence
-- holding it there, and the word's two meaning-change times: when a material
-- refresh changed the Gloss and when a correction re-introduced the word. A
-- context whose token the current analysis does not hold has empty current
-- fields. It also returns the word's Study-item identity and language and the
-- current token's effective lemma, part of speech, dependency and exclusion,
-- read as Study material reads them, so the caller can tell whether the token
-- still belongs to the word and whether it is an Eligible occurrence (ADR 0180).
-- Dependency and language are persisted facts; eligibility is judged in Go.
-- One read decides every context (ADR 0154 §6, ADR 0157 §10).
-- The current analyses of the contexts' Books are resolved once, up front
-- (#3606): joined per context, the planner built the identity across every
-- Book and probed the sentences of each.
WITH current_books AS MATERIALIZED (
  SELECT ca.book_id, ca.analysis_run_id, ca.corpus_id, ca.source_material_id, ca.snapshot_id
    FROM current_analysis_identity ca
   WHERE ca.owner_id = sqlc.arg('owner')::uuid
     AND ca.book_id IN (SELECT DISTINCT rc.book_id FROM study_review_context rc WHERE rc.owner_id = sqlc.arg('owner')::uuid)
)
SELECT c.id::text AS context_id,
       c.progress_id::text AS progress_id,
       c.agreement,
       c.sentence AS sentence,
       c.created_at,
       COALESCE(p.meaning_refreshed_at, 'epoch'::timestamptz)::timestamptz AS meaning_refreshed_at,
       COALESCE(p.corrected_at, 'epoch'::timestamptz)::timestamptz AS corrected_at,
       c.book_id::text AS book_id,
       c.analysis_run_id::text AS analysis_run_id,
       c.corpus_id::text AS corpus_id,
       c.sentence_ordinal,
       c.token_ordinal,
       COALESCE(ss.unit_id, '') AS source_unit_id,
       COALESCE(st.start_offset, 0)::bigint AS source_start_offset,
       COALESCE(st.end_offset, 0)::bigint AS source_end_offset,
       COALESCE(cur.analysis_run_id::text, '')::text AS current_analysis_run_id,
       COALESCE(cur.book_start_offset, 0)::bigint AS current_book_start_offset,
       COALESCE(cur.corpus_id::text, '')::text AS current_corpus_id,
       COALESCE(cur.sentence_ordinal, -1)::bigint AS current_sentence_ordinal,
       COALESCE(idt.token_ordinal, -1)::bigint AS current_token_ordinal,
       COALESCE(cur.unit_id, '') AS current_unit_id,
       COALESCE(cur.start_offset, 0)::bigint AS current_start_offset,
       COALESCE(cur.end_offset, 0)::bigint AS current_end_offset,
       COALESCE(cur.sentence_text, '') AS current_sentence_text,
       p.item_kind,
       p.language AS item_language,
       p.canonical_lemma AS item_lemma,
       p.upos AS item_upos,
       COALESCE(d.canonical_lemma, idt.canonical_lemma, '')::text AS effective_lemma,
       COALESCE(idt.upos, '')::text AS current_upos,
       COALESCE(idt.dependency, '')::text AS current_dependency,
       COALESCE(d.excluded, false)::boolean AS excluded
  FROM study_review_context c
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
  LEFT JOIN corpus_tokens st ON st.owner_id = c.owner_id AND st.analysis_run_id = c.analysis_run_id
   AND st.corpus_id = c.corpus_id AND st.sentence_ordinal = c.sentence_ordinal AND st.token_ordinal = c.token_ordinal
  LEFT JOIN corpus_sentences ss ON ss.owner_id = st.owner_id AND ss.analysis_run_id = st.analysis_run_id
   AND ss.corpus_id = st.corpus_id AND ss.sentence_ordinal = st.sentence_ordinal
  LEFT JOIN LATERAL (
    SELECT ca.analysis_run_id, ca.corpus_id, ct.sentence_ordinal, ct.token_ordinal,
           cs.unit_id, ct.start_offset, ct.end_offset, cs.sentence_text,
           (csu.start_offset + ct.start_offset)::bigint AS book_start_offset
      FROM current_books ca
      -- The run is the owner's and fixes the corpus, so neither is stated here:
      -- with them the planner combined two indexes, reading every sentence of
      -- the run, for what the unit-offset index answers alone.
      JOIN corpus_sentences cs ON cs.analysis_run_id = ca.analysis_run_id
       AND cs.unit_id = ss.unit_id
       -- Only the sentences that can hold the token (#3606): a token lies within
       -- its sentence's offsets, as Study material reads rely on (#3451).
       AND cs.start_offset <= st.start_offset AND cs.end_offset >= st.end_offset
      JOIN source_material_units csu ON csu.owner_id = c.owner_id AND csu.source_material_id = ca.source_material_id
       AND csu.snapshot_id = ca.snapshot_id AND csu.unit_id = cs.unit_id
      JOIN corpus_tokens ct ON ct.owner_id = cs.owner_id AND ct.analysis_run_id = cs.analysis_run_id
       AND ct.corpus_id = cs.corpus_id AND ct.sentence_ordinal = cs.sentence_ordinal
       AND ct.start_offset = st.start_offset AND ct.end_offset = st.end_offset
     WHERE ca.book_id = c.book_id
     ORDER BY ct.sentence_ordinal, ct.token_ordinal
     LIMIT 1
  ) cur ON true
  -- The word of a shared span (a Multiword token's words, ADR 0150) the context
  -- was stored on: the word at the same rank in the span now, or the last one
  -- when the span lost words. cur above is always the span's first word; the
  -- context's current token is this one, so relocating it keeps its word.
  LEFT JOIN LATERAL (
    SELECT w.canonical_lemma, w.upos, w.dependency, w.token_ordinal
      FROM (SELECT it.canonical_lemma, it.upos, it.dependency, it.token_ordinal,
                   (row_number() OVER (ORDER BY it.token_ordinal) - 1) AS rank,
                   count(*) OVER () AS size
              FROM corpus_tokens it
             WHERE it.owner_id = c.owner_id AND it.analysis_run_id = cur.analysis_run_id AND it.corpus_id = cur.corpus_id
               AND it.sentence_ordinal = cur.sentence_ordinal
               AND it.start_offset = cur.start_offset AND it.end_offset = cur.end_offset) w
     WHERE w.rank = LEAST((SELECT count(*) FROM corpus_tokens sw
                            WHERE sw.owner_id = st.owner_id AND sw.analysis_run_id = st.analysis_run_id
                              AND sw.corpus_id = st.corpus_id AND sw.sentence_ordinal = st.sentence_ordinal
                              AND sw.start_offset = st.start_offset AND sw.end_offset = st.end_offset
                              AND sw.token_ordinal < st.token_ordinal), w.size - 1)
  ) idt ON true
  -- A decision on a shared span applies to its first word only (ADR 0150).
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = c.owner_id
   AND d.book_id = c.book_id AND d.analysis_run_id = cur.analysis_run_id AND d.corpus_id = cur.corpus_id
   AND d.source_document_id = cur.unit_id AND d.start_offset = cur.start_offset AND d.end_offset = cur.end_offset
   AND idt.token_ordinal = cur.token_ordinal
 WHERE c.owner_id = sqlc.arg('owner')::uuid
   AND (sqlc.arg('language')::text = '' OR p.language = sqlc.arg('language')::text)
   AND (sqlc.arg('progress')::text = '' OR c.progress_id::text = sqlc.arg('progress')::text);

-- name: RelocateStudyReviewContext :execrows
-- Names the occurrence a Review context's unchanged sentence now comes from in
-- the Book's current analysis. The sentence, Gloss and translation are kept. A
-- target occurrence the word already has a context for keeps the earlier row.
UPDATE study_review_context c
   SET analysis_run_id = sqlc.arg('analysis_run')::uuid, corpus_id = sqlc.arg('corpus')::uuid,
       sentence_ordinal = sqlc.arg('sentence_ordinal'), token_ordinal = sqlc.arg('token_ordinal')
 WHERE c.owner_id = sqlc.arg('owner') AND c.id = sqlc.arg('id')::uuid
   AND NOT EXISTS (SELECT 1 FROM study_review_context other
                    WHERE other.owner_id = c.owner_id AND other.progress_id = c.progress_id
                      AND other.analysis_run_id = sqlc.arg('analysis_run')::uuid AND other.corpus_id = sqlc.arg('corpus')::uuid
                      AND other.sentence_ordinal = sqlc.arg('sentence_ordinal') AND other.token_ordinal = sqlc.arg('token_ordinal')
                      AND other.id <> c.id);

-- name: GetDatabaseNow :one
-- The database clock, so a scan is dated by the same clock as the times it is
-- compared with (#2820).
SELECT clock_timestamp()::timestamptz AS now;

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

-- name: DeleteStudyReviewContext :execrows
-- Removes one unused Review context whose sentence no longer holds its token or
-- whose Learned meaning changed, so the occurrence can be assessed again
-- (ADR 0157 §10). A used context is history and is never removed.
DELETE FROM study_review_context c
 WHERE c.owner_id = sqlc.arg('owner') AND c.id = sqlc.arg('id')::uuid
   AND NOT EXISTS (SELECT 1 FROM study_review_log l
                    WHERE l.owner_id = c.owner_id AND l.review_context_id = c.id);

-- name: InsertStudyReviewContext :one
-- Stores one assessed occurrence of a word. An occurrence already assessed for
-- the word returns no row: the conflict names no index, so one-ahead
-- preparation stores nothing twice.
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason,
                                  book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
                                  sentence, target_word, gloss, sentence_translation, sentence_translation_targets,
                                  cited_sense_ids, cited_entry_ids, dictionary_pin,
                                  form_surface, form_features, form_split, matched_token_ordinals, ranking_step)
SELECT p.owner_id, p.id, sqlc.arg('agreement'), sqlc.arg('reason'),
       sqlc.arg('book'), sqlc.arg('analysis_run'), sqlc.arg('corpus'), sqlc.arg('sentence_ordinal'), sqlc.arg('token_ordinal'),
       sqlc.arg('sentence'), sqlc.arg('target_word'), sqlc.arg('gloss'), sqlc.arg('sentence_translation'),
       sqlc.arg('sentence_translation_targets')::jsonb,
       sqlc.arg('cited_sense_ids')::text[], sqlc.arg('cited_entry_ids')::text[], sqlc.arg('dictionary_pin'),
       sqlc.arg('form_surface'), sqlc.arg('form_features'), sqlc.arg('form_split'), sqlc.arg('matched_token_ordinals')::int[], sqlc.arg('ranking_step')::smallint
  FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('progress')
ON CONFLICT DO NOTHING
RETURNING id::text AS id;
