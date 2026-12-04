-- Fluency contexts and responses (ADR 0134 §7, spec #2691). Fluency never
-- writes study_progress or study_review_log.

-- name: GetStudyProgress :one
SELECT * FROM study_progress
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: ListStudyFluencyContexts :many
-- Every context of the owner's words in the study language, with when the
-- learner last answered it; the Unix epoch means never.
SELECT c.id::text AS id, c.progress_id::text AS progress_id, c.item_kind, c.agreement, c.reason,
       c.book_id::text AS book_id, c.analysis_run_id::text AS analysis_run_id, c.corpus_id::text AS corpus_id,
       c.sentence_ordinal, c.token_ordinal, c.sentence, c.target_word, c.gloss,
       c.sentence_translation, c.sentence_translation_targets,
       c.form_surface, c.form_features, c.form_split,
       c.cited_sense_ids, c.cited_entry_ids, c.dictionary_pin, c.created_at,
       COALESCE((SELECT max(r.responded_at) FROM study_fluency_response r
                  WHERE r.owner_id = c.owner_id AND r.context_id = c.id), 'epoch'::timestamptz)::timestamptz AS last_response_at
  FROM study_fluency_context c
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
 WHERE c.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')
 ORDER BY c.created_at, c.id;

-- name: ListStudyFluencyContextResponses :many
-- Every answer to the owner's contexts in the study language, oldest first:
-- the evidence the weighted rotation reads.
SELECT r.context_id::text AS context_id, r.response, r.responded_at
  FROM study_fluency_response r
  JOIN study_fluency_context c ON c.owner_id = r.owner_id AND c.id = r.context_id
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
 WHERE r.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')
 ORDER BY r.responded_at, r.created_at, r.id;

-- name: InsertStudyFluencyContext :one
-- Stores one assessed occurrence of a word. An agreeing context beyond the
-- word's limit, and an occurrence already assessed, return no row.
INSERT INTO study_fluency_context (owner_id, progress_id, item_kind, agreement, reason, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
                                   sentence, target_word, gloss, sentence_translation, sentence_translation_targets,
                                   form_surface, form_features, form_split,
                                   cited_sense_ids, cited_entry_ids, dictionary_pin)
SELECT p.owner_id, p.id, p.item_kind, sqlc.arg('agreement'), sqlc.arg('reason'), sqlc.arg('book'), sqlc.arg('analysis_run'), sqlc.arg('corpus'),
       sqlc.arg('sentence_ordinal'), sqlc.arg('token_ordinal'), sqlc.arg('sentence'), sqlc.arg('target_word'),
       sqlc.arg('gloss'), sqlc.arg('sentence_translation'), sqlc.arg('sentence_translation_targets')::jsonb,
       sqlc.arg('form_surface'), sqlc.arg('form_features'), sqlc.arg('form_split'),
       sqlc.arg('cited_sense_ids')::text[], sqlc.arg('cited_entry_ids')::text[], sqlc.arg('dictionary_pin')
  FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('progress')
   AND (sqlc.arg('agreement')::text <> 'agrees'
        OR (SELECT count(*) FROM study_fluency_context x
             WHERE x.owner_id = p.owner_id AND x.progress_id = p.id AND x.agreement = 'agrees') < sqlc.arg('per_word')::int)
ON CONFLICT (owner_id, progress_id, item_kind, analysis_run_id, sentence_ordinal, token_ordinal) DO NOTHING
RETURNING id::text AS id;

-- name: AppendStudyFluencyResponse :one
-- Appends the learner's answer to a context of theirs that agrees with the
-- learned meaning. A missing, foreign or disagreeing context returns no row.
INSERT INTO study_fluency_response (owner_id, context_id, response, responded_at)
SELECT c.owner_id, c.id, sqlc.arg('response'), sqlc.arg('responded_at')
  FROM study_fluency_context c
 WHERE c.owner_id = sqlc.arg('owner') AND c.id = sqlc.arg('context') AND c.agreement = 'agrees'
RETURNING id::text AS id;

-- name: ListStudyFluencyResponses :many
SELECT id::text AS id, context_id::text AS context_id, response, responded_at
  FROM study_fluency_response
 WHERE owner_id = sqlc.arg('owner') AND context_id = sqlc.arg('context')
 ORDER BY responded_at, created_at, id;

-- name: ListStudyFluencyContextCurrentSentences :many
-- Every stored context of the owner's words in the study language (or of one
-- word when progress is not empty), with the token it was stored from, the same
-- token in the Book's current analysis found by its locator, the sentence
-- holding it there, and the word's meaning-refresh time. A context whose token
-- the current analysis does not hold has empty current fields. One read decides
-- every context (ADR 0154 §6).
SELECT c.id::text AS context_id,
       c.progress_id::text AS progress_id,
       c.agreement,
       c.sentence AS sentence,
       c.created_at,
       c.book_id::text AS book_id,
       c.analysis_run_id::text AS analysis_run_id,
       c.corpus_id::text AS corpus_id,
       c.sentence_ordinal,
       c.token_ordinal,
       COALESCE(p.meaning_refreshed_at, 'epoch'::timestamptz)::timestamptz AS meaning_refreshed_at,
       COALESCE(ss.unit_id, '') AS source_unit_id,
       COALESCE(st.start_offset, 0)::bigint AS source_start_offset,
       COALESCE(st.end_offset, 0)::bigint AS source_end_offset,
       COALESCE(cur.analysis_run_id::text, '')::text AS current_analysis_run_id,
       COALESCE(cur.corpus_id::text, '')::text AS current_corpus_id,
       COALESCE(cur.sentence_ordinal, -1)::bigint AS current_sentence_ordinal,
       COALESCE(cur.token_ordinal, -1)::bigint AS current_token_ordinal,
       COALESCE(cur.unit_id, '') AS current_unit_id,
       COALESCE(cur.start_offset, 0)::bigint AS current_start_offset,
       COALESCE(cur.end_offset, 0)::bigint AS current_end_offset,
       COALESCE(cur.sentence_text, '') AS current_sentence_text
  FROM study_fluency_context c
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
  LEFT JOIN corpus_tokens st ON st.owner_id = c.owner_id AND st.analysis_run_id = c.analysis_run_id
   AND st.corpus_id = c.corpus_id AND st.sentence_ordinal = c.sentence_ordinal AND st.token_ordinal = c.token_ordinal
  LEFT JOIN corpus_sentences ss ON ss.owner_id = st.owner_id AND ss.analysis_run_id = st.analysis_run_id
   AND ss.corpus_id = st.corpus_id AND ss.sentence_ordinal = st.sentence_ordinal
  LEFT JOIN LATERAL (
    SELECT ca.analysis_run_id, ca.corpus_id, ct.sentence_ordinal, ct.token_ordinal,
           cs.unit_id, ct.start_offset, ct.end_offset, cs.sentence_text
      FROM current_analysis_identity ca
      JOIN corpus_sentences cs ON cs.owner_id = ca.owner_id AND cs.analysis_run_id = ca.analysis_run_id
       AND cs.corpus_id = ca.corpus_id AND cs.unit_id = ss.unit_id
      JOIN corpus_tokens ct ON ct.owner_id = cs.owner_id AND ct.analysis_run_id = cs.analysis_run_id
       AND ct.corpus_id = cs.corpus_id AND ct.sentence_ordinal = cs.sentence_ordinal
       AND ct.start_offset = st.start_offset AND ct.end_offset = st.end_offset
     WHERE ca.owner_id = c.owner_id AND ca.book_id = c.book_id
     ORDER BY ct.sentence_ordinal, ct.token_ordinal
     LIMIT 1
  ) cur ON true
 WHERE c.owner_id = sqlc.arg('owner')::uuid
   AND (sqlc.arg('language')::text = '' OR p.language = sqlc.arg('language')::text)
   AND (sqlc.arg('progress')::text = '' OR c.progress_id::text = sqlc.arg('progress')::text);

-- name: RelocateStudyFluencyContext :execrows
-- Names the occurrence a Fluency context's unchanged sentence now comes from in
-- the Book's current analysis. The sentence, Gloss and translation are kept. A
-- target occurrence the word already has a context for keeps the earlier row.
UPDATE study_fluency_context c
   SET analysis_run_id = sqlc.arg('analysis_run')::uuid, corpus_id = sqlc.arg('corpus')::uuid,
       sentence_ordinal = sqlc.arg('sentence_ordinal'), token_ordinal = sqlc.arg('token_ordinal')
 WHERE c.owner_id = sqlc.arg('owner') AND c.id = sqlc.arg('id')::uuid
   AND NOT EXISTS (SELECT 1 FROM study_fluency_context other
                    WHERE other.owner_id = c.owner_id AND other.progress_id = c.progress_id
                      AND other.analysis_run_id = sqlc.arg('analysis_run')::uuid AND other.corpus_id = sqlc.arg('corpus')::uuid
                      AND other.sentence_ordinal = sqlc.arg('sentence_ordinal') AND other.token_ordinal = sqlc.arg('token_ordinal')
                      AND other.id <> c.id);

-- name: UpsertStudyFluencyScan :exec
-- Records that a scan of the word found no unassessed candidate. A later scan
-- replaces the time; a word that is not the owner's records nothing.
INSERT INTO study_fluency_scan (owner_id, progress_id, exhausted_at)
SELECT p.owner_id, p.id, sqlc.arg('exhausted_at')::timestamptz
  FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('progress')
ON CONFLICT (owner_id, progress_id) DO UPDATE SET exhausted_at = EXCLUDED.exhausted_at;

-- name: ListStudyFluencyScans :many
-- The scans of the owner's words in the study language, each with the word's
-- last lapse: its newest "again" review; the Unix epoch means it never lapsed.
SELECT s.progress_id::text AS progress_id, s.exhausted_at,
       COALESCE((SELECT max(l.reviewed_at) FROM study_review_log l
                  WHERE l.owner_id = s.owner_id AND l.progress_id = s.progress_id AND l.grade = 'again'), 'epoch'::timestamptz)::timestamptz AS last_lapse_at
  FROM study_fluency_scan s
  JOIN study_progress p ON p.owner_id = s.owner_id AND p.id = s.progress_id
 WHERE s.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language');

-- name: GetStudyCorpusChangedAt :one
-- The newest change to the Corpus of the study language: a Book of the
-- language added to or removed from My Books, or an analysis run of one of its
-- Books completing, or a confirmed Lemma correction or Occurrence exclusion that
-- changes which occurrences belong to a word: a correction row written, a word
-- re-introduced after its correction, a report ended by an undo, correction or
-- exclusion, or a Book's candidate counts rebuilt, which follows every decision
-- change (a deleted decision leaves no row of its own) and every completed
-- analysis; the Unix epoch means none.
SELECT GREATEST(
  COALESCE((SELECT max(d.updated_at)
              FROM occurrence_lemma_corrections d
              JOIN books b ON b.owner_id = d.owner_id AND b.id = d.book_id
             WHERE d.owner_id = sqlc.arg('owner') AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text), 'epoch'::timestamptz),
  COALESCE((SELECT max(c.ready_at)
              FROM idiom_candidate_count_readiness c
             WHERE c.owner_id = sqlc.arg('owner') AND c.language = sqlc.arg('language')::text), 'epoch'::timestamptz),
  COALESCE((SELECT max(p.corrected_at) FROM study_progress p
             WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')), 'epoch'::timestamptz),
  COALESCE((SELECT max(r.ended_at) FROM study_report r
             WHERE r.owner_id = sqlc.arg('owner') AND r.language = sqlc.arg('language')
               AND r.end_reason IN ('undone', 'corrected', 'excluded')), 'epoch'::timestamptz),
  COALESCE((SELECT max(GREATEST(m.activated_at, m.removed_at))
              FROM book_membership m
              JOIN books b ON b.owner_id = m.owner_id AND b.id = m.book_id
             WHERE m.owner_id = sqlc.arg('owner') AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text), 'epoch'::timestamptz),
  COALESCE((SELECT max(r.completed_at)
              FROM analysis_runs r
              JOIN source_materials sm ON sm.owner_id = r.owner_id AND sm.id = r.source_material_id
              JOIN books b ON b.owner_id = sm.owner_id AND b.id = sm.book_id
             WHERE r.owner_id = sqlc.arg('owner') AND r.state = 'completed'
               AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text), 'epoch'::timestamptz)
)::timestamptz AS changed_at;
