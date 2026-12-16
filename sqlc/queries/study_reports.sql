-- Study reports (ADR 0135, spec #2714): a learner's report that a word's Study
-- material is wrong. See migration 000073.

-- name: CreateStudyReport :one
-- Records a report of the card the learner was shown, copying the occurrence,
-- sentence, Gloss and translation from its sentence: the word's introducing
-- Study material, or the Review context a Mature review rotated to. An
-- Unsuitable-context report of the material also records what Undo restores; a
-- Review-context report restores nothing because it replaces nothing. The
-- report's material_id is always the word's current material. No row means the
-- shown sentence is not ready and current.
INSERT INTO study_report (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, progress_id, material_id, kind, note,
                          book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation,
                          previous_material_id, previous_corrected_at, previous_meaning_refreshed_at, previous_learned_meaning,
                          previous_learned_sense_ids, previous_learned_entry_ids, previous_learned_dictionary_pin, created_at)
SELECT p.owner_id, p.item_kind, p.language, p.canonical_lemma, p.upos, p.lexical_discriminator, p.id, m.id, sqlc.arg('kind')::text, sqlc.arg('note')::text,
       COALESCE(c.book_id, m.book_id), COALESCE(c.analysis_run_id, m.analysis_run_id), COALESCE(c.corpus_id, m.corpus_id),
       COALESCE(c.sentence_ordinal, m.sentence_ordinal), COALESCE(c.token_ordinal, m.token_ordinal),
       COALESCE(c.sentence, m.sentence), COALESCE(c.target_word, m.target_word),
       COALESCE(c.gloss, m.gloss), COALESCE(c.sentence_translation, m.sentence_translation),
       CASE WHEN sqlc.arg('kind')::text = 'unsuitable_context' AND sqlc.narg('review_context')::uuid IS NULL THEN p.material_id END,
       CASE WHEN sqlc.arg('kind')::text = 'unsuitable_context' AND sqlc.narg('review_context')::uuid IS NULL THEN p.corrected_at END,
       CASE WHEN sqlc.arg('kind')::text = 'unsuitable_context' AND sqlc.narg('review_context')::uuid IS NULL THEN p.meaning_refreshed_at END,
       CASE WHEN sqlc.arg('kind')::text = 'unsuitable_context' AND sqlc.narg('review_context')::uuid IS NULL THEN p.learned_meaning END,
       CASE WHEN sqlc.arg('kind')::text = 'unsuitable_context' AND sqlc.narg('review_context')::uuid IS NULL THEN p.learned_sense_ids END,
       CASE WHEN sqlc.arg('kind')::text = 'unsuitable_context' AND sqlc.narg('review_context')::uuid IS NULL THEN p.learned_entry_ids END,
       CASE WHEN sqlc.arg('kind')::text = 'unsuitable_context' AND sqlc.narg('review_context')::uuid IS NULL THEN p.learned_dictionary_pin END,
       sqlc.arg('created_at')::timestamptz
  FROM study_progress p
  JOIN study_material m ON m.owner_id = p.owner_id AND m.id = p.material_id
  LEFT JOIN study_review_context c ON c.owner_id = p.owner_id AND c.id = sqlc.narg('review_context')::uuid AND c.progress_id = p.id
       AND c.agreement = 'agrees'
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('progress')
   AND m.state = 'ready' AND m.superseded_at IS NULL
   AND (sqlc.narg('review_context')::uuid IS NULL OR c.id IS NOT NULL)
RETURNING *;

-- name: LockStudyReportMaterial :one
-- Locks one Study material record for a material-only report (a Primer card's
-- report, whose word has no Study progress row), with the facts the report
-- copies and whether the material is a refresh row. A card keeps the material
-- it took (ADR 0191 §6), so a material superseded since may still be reported.
SELECT m.id::text AS id, m.item_kind, m.language, m.canonical_lemma, m.upos, m.lexical_discriminator,
       m.state, (m.refresh_of_id IS NOT NULL)::boolean AS refresh,
       COALESCE(m.book_id::text, '')::text AS book_id, COALESCE(m.analysis_run_id::text, '')::text AS analysis_run_id,
       COALESCE(m.corpus_id::text, '')::text AS corpus_id,
       COALESCE(m.sentence_ordinal, 0)::bigint AS sentence_ordinal, COALESCE(m.token_ordinal, 0)::bigint AS token_ordinal,
       m.sentence, m.target_word, m.gloss, m.sentence_translation
  FROM study_material m
 WHERE m.owner_id = sqlc.arg('owner') AND m.id = sqlc.arg('id')::uuid
 FOR UPDATE;

-- name: CreateStudyReportFromMaterial :one
-- Records a material-only report (a Primer card's report) copying the
-- occurrence, sentence, Gloss and translation from the card's ready word
-- material, which may have been superseded since the card took it, with no
-- Study progress row and no previous-state fields. No row means the material is
-- not ready, is a refresh row, or is not the learner's.
INSERT INTO study_report (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, progress_id, material_id, kind, note,
                          book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation,
                          previous_material_id, previous_corrected_at, previous_meaning_refreshed_at, previous_learned_meaning,
                          previous_learned_sense_ids, previous_learned_entry_ids, previous_learned_dictionary_pin, created_at)
SELECT m.owner_id, m.item_kind, m.language, m.canonical_lemma, m.upos, m.lexical_discriminator,
       NULL::uuid, m.id, sqlc.arg('kind')::text, sqlc.arg('note')::text,
       m.book_id, m.analysis_run_id, m.corpus_id, m.sentence_ordinal, m.token_ordinal,
       m.sentence, m.target_word, m.gloss, m.sentence_translation,
       NULL::uuid, NULL::timestamptz, NULL::timestamptz, NULL::text,
       NULL::text[], NULL::text[], NULL::text, sqlc.arg('created_at')::timestamptz
  FROM study_material m
 WHERE m.owner_id = sqlc.arg('owner') AND m.id = sqlc.arg('material')::uuid
   AND m.item_kind = 'word' AND m.state = 'ready' AND m.refresh_of_id IS NULL
RETURNING *;

-- name: GetOpenWrongWordStudyReportOfIdentity :one
-- The open Wrong-word report of the word's vocabulary identity, matching the
-- unique open Wrong-word index: a word is held once whether or not its progress
-- row remains.
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')
   AND item_kind = sqlc.arg('item_kind') AND canonical_lemma = sqlc.arg('canonical_lemma')
   AND upos = sqlc.arg('upos') AND lexical_discriminator = sqlc.arg('lexical_discriminator')
   AND kind = 'wrong_word' AND ended_at IS NULL
 ORDER BY created_at, id
 LIMIT 1;

-- name: ListRetiredStudyMaterialIDs :many
-- The given Study materials whose sentence a non-undone Unsuitable-context
-- report retired for the word's identity, whether the report named the material
-- itself or its sentence as a Review context. A Primer card step leaves a card
-- whose stored material is retired out of its cohort and count.
SELECT m.id::text AS id
  FROM study_material m
 WHERE m.owner_id = sqlc.arg('owner')::uuid
   AND m.id = ANY (sqlc.arg('materials')::uuid[])
   AND EXISTS (
     SELECT 1 FROM study_report r
      WHERE r.owner_id = m.owner_id AND r.kind = 'unsuitable_context'
        AND r.end_reason IS DISTINCT FROM 'undone'
        AND r.item_kind = m.item_kind AND r.language = m.language
        AND r.canonical_lemma = m.canonical_lemma AND r.upos = m.upos
        AND r.lexical_discriminator = m.lexical_discriminator
        AND (r.material_id = m.id
          OR (r.book_id = m.book_id AND r.analysis_run_id = m.analysis_run_id
              AND r.corpus_id = m.corpus_id AND r.sentence_ordinal = m.sentence_ordinal))
   );

-- name: DeleteUnreviewedStudyProgress :execrows
-- A Wrong-word report of a word with no graded review leaves it unintroduced
-- (ADR 0135 §2): its Study progress goes, and the report keeps naming the word
-- (study_report.progress_id is set to null). A word with a graded review is
-- left alone.
DELETE FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('id') AND p.reps = 0
   AND NOT EXISTS (SELECT 1 FROM study_review_log l WHERE l.owner_id = p.owner_id AND l.progress_id = p.id);

-- name: GetStudyReport :one
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: LockStudyReport :one
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id')
 FOR UPDATE;

-- name: GetOpenStudyReport :one
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language') AND progress_id = sqlc.arg('progress')
   AND kind = sqlc.arg('kind') AND ended_at IS NULL
 ORDER BY created_at, id
 LIMIT 1;

-- name: GetOpenStudyReportOfMaterial :one
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND material_id = sqlc.arg('material') AND kind = sqlc.arg('kind') AND ended_at IS NULL;

-- name: ListOpenStudyReports :many
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language') AND kind = sqlc.arg('kind') AND ended_at IS NULL
 ORDER BY created_at, id;

-- name: ListOpenStudyReportsForBook :many
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book') AND kind = sqlc.arg('kind') AND ended_at IS NULL
 ORDER BY created_at, id;

-- name: ListRetiredStudyReportsOfWord :many
-- The Unsuitable-context reports that retire one word's occurrences: those not
-- ended as undone (ADR 0135 §3). Ending a report because the learner moved on
-- keeps its sentence retired.
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND progress_id = sqlc.arg('progress') AND kind = 'unsuitable_context'
   AND end_reason IS DISTINCT FROM 'undone'
 ORDER BY created_at, id;

-- name: ListRetiredStudyReportsOfWords :many
-- The same for several words, keyed by their Study progress.
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND progress_id = ANY (sqlc.arg('progress')::uuid[]) AND kind = 'unsuitable_context'
   AND end_reason IS DISTINCT FROM 'undone'
 ORDER BY created_at, id;

-- name: ListRetiredStudyReportsOfIdentity :many
-- The same by the word's vocabulary identity, which the word's material
-- preparation knows.
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND item_kind = sqlc.arg('item_kind') AND language = sqlc.arg('language') AND canonical_lemma = sqlc.arg('canonical_lemma')
   AND upos = sqlc.arg('upos') AND lexical_discriminator = sqlc.arg('lexical_discriminator')
   AND kind = 'unsuitable_context' AND end_reason IS DISTINCT FROM 'undone'
 ORDER BY created_at, id;

-- name: EndStudyReport :execrows
-- Ends an open report. A report already ended is left as it is.
UPDATE study_report
   SET ended_at = sqlc.arg('now')::timestamptz, end_reason = sqlc.arg('reason')::text
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND ended_at IS NULL;

-- name: UpdateStudyProgressDue :exec
UPDATE study_progress
   SET due = sqlc.arg('due')::timestamptz, updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: UnsupersedeStudyMaterial :execrows
-- Returns a replaced Study material record to be the word's current one.
UPDATE study_material
   SET superseded_at = NULL, updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND superseded_at IS NOT NULL;

-- name: RestoreStudyProgressMaterial :exec
-- Undo of an Unsuitable-context report: the word goes back to the material,
-- learned meaning and correction time it had, and a withdrawal for want of a
-- suitable context ends. The FSRS state was never touched.
UPDATE study_progress
   SET material_id = sqlc.arg('material'), learned_meaning = sqlc.arg('learned_meaning'),
       learned_sense_ids = sqlc.arg('learned_sense_ids')::text[], learned_entry_ids = sqlc.arg('learned_entry_ids')::text[],
       learned_dictionary_pin = sqlc.arg('learned_dictionary_pin'),
       corrected_at = sqlc.narg('corrected_at')::timestamptz,
       meaning_refreshed_at = sqlc.narg('meaning_refreshed_at')::timestamptz,
       withdrawn_at = CASE WHEN withdrawn_reason = 'no_suitable_context' THEN NULL ELSE withdrawn_at END,
       withdrawn_reason = NULL, updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: StudyActionSince :one
-- Whether the learner took any Study action in the language after the instant:
-- a graded review, a Production grade, an Already-known answer, another report
-- or discard, or a Primer card action (reveal, answer or Checklist confirmation)
-- when the undone target is a Primer report (the named report has no Study
-- progress row). A Primer card action does not close a Discard or
-- Production-choice Undo, which name no report, nor a Today report's Undo, so
-- their existing offers behave as before. Times are the database's own clock; a
-- Primer card's updated_at advances only when the learner acts on it, not when
-- serving records a taken material. The report or discard being undone is named
-- so it does not count as its own follower.
SELECT (
    EXISTS (SELECT 1 FROM study_review_log l
              JOIN study_progress p ON p.owner_id = l.owner_id AND p.id = l.progress_id
             WHERE l.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language') AND l.created_at > sqlc.arg('since')::timestamptz)
    OR EXISTS (SELECT 1 FROM study_production_review_log l
                 JOIN study_production_progress pp ON pp.owner_id = l.owner_id AND pp.id = l.production_id
                 JOIN study_progress p ON p.owner_id = pp.owner_id AND p.id = pp.progress_id
                WHERE l.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language') AND l.created_at > sqlc.arg('since')::timestamptz)
    OR EXISTS (SELECT 1 FROM study_already_known_event k
                WHERE k.owner_id = sqlc.arg('owner') AND k.language = sqlc.arg('language') AND k.created_at > sqlc.arg('since')::timestamptz)
    OR EXISTS (SELECT 1 FROM study_report r
                WHERE r.owner_id = sqlc.arg('owner') AND r.language = sqlc.arg('language') AND r.id IS DISTINCT FROM sqlc.narg('report')::uuid
                  AND r.recorded_at > sqlc.arg('since')::timestamptz)
    OR EXISTS (SELECT 1 FROM study_discard d
                WHERE d.owner_id = sqlc.arg('owner') AND d.language = sqlc.arg('language') AND d.id IS DISTINCT FROM sqlc.narg('discard')::uuid
                  AND d.recorded_at > sqlc.arg('since')::timestamptz)
    OR (
      EXISTS (SELECT 1 FROM study_report r
               WHERE r.owner_id = sqlc.arg('owner') AND r.id = sqlc.narg('report')::uuid
                 AND r.progress_id IS NULL)
      AND EXISTS (SELECT 1 FROM study_primer_card pc
                   WHERE pc.owner_id = sqlc.arg('owner') AND pc.language = sqlc.arg('language')
                     AND pc.updated_at > pc.created_at
                     AND pc.updated_at > sqlc.arg('since')::timestamptz)
    )
)::boolean AS acted;

-- name: SupersedeOtherCurrentStudyMaterialOfWord :execrows
-- Undo of an Unsuitable-context report: the word's current material, other than
-- the one being restored, is replaced so the restored record can be current.
UPDATE study_material
   SET superseded_at = now(), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND item_kind = sqlc.arg('item_kind') AND language = sqlc.arg('language') AND canonical_lemma = sqlc.arg('canonical_lemma')
   AND upos = sqlc.arg('upos') AND lexical_discriminator = sqlc.arg('lexical_discriminator')
   AND superseded_at IS NULL AND id <> sqlc.arg('keep');

-- name: IsStudyItemHeld :one
-- Whether the Word or Idiom is held by an open Wrong-word report or discarded (ADR 0146
-- §5), for the grade that must not land on a held word.
SELECT (EXISTS (SELECT 1 FROM study_report r
                 WHERE r.owner_id = sqlc.arg('owner') AND r.item_kind = sqlc.arg('item_kind') AND r.language = sqlc.arg('language') AND r.canonical_lemma = sqlc.arg('canonical_lemma')
                   AND r.upos = sqlc.arg('upos') AND r.lexical_discriminator = sqlc.arg('lexical_discriminator')
                   AND r.kind = 'wrong_word' AND r.ended_at IS NULL)
        OR EXISTS (SELECT 1 FROM study_discard d
                    WHERE d.owner_id = sqlc.arg('owner') AND d.item_kind = sqlc.arg('item_kind') AND d.language = sqlc.arg('language') AND d.canonical_lemma = sqlc.arg('canonical_lemma')
                      AND d.upos = sqlc.arg('upos') AND d.lexical_discriminator = sqlc.arg('lexical_discriminator')))::boolean AS held;

-- name: GetStudyOccurrenceToken :one
-- The token a retired occurrence names, with the locator and the surface and
-- source lemma an Analysis update carries a decision across runs by (ADR 0126).
SELECT s.unit_id::text AS unit_id, t.start_offset::bigint AS start_offset, t.end_offset::bigint AS end_offset,
       t.surface, t.raw_lemma
  FROM corpus_tokens t
  JOIN corpus_sentences s ON s.owner_id = t.owner_id AND s.analysis_run_id = t.analysis_run_id
   AND s.corpus_id = t.corpus_id AND s.sentence_ordinal = t.sentence_ordinal
 WHERE t.owner_id = sqlc.arg('owner') AND t.analysis_run_id = sqlc.arg('analysis_run') AND t.corpus_id = sqlc.arg('corpus')
   AND t.sentence_ordinal = sqlc.arg('sentence_ordinal') AND t.token_ordinal = sqlc.arg('token_ordinal');

-- name: StudyMaterialIsSuperseded :one
-- Whether the material the word is reviewed in has been replaced, so a grade of
-- its card is stale.
SELECT (m.superseded_at IS NOT NULL)::boolean AS superseded
  FROM study_progress p
  JOIN study_material m ON m.owner_id = p.owner_id AND m.id = p.material_id
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('id');

-- name: ListRetiredStudyReportsOfLanguage :many
-- The Unsuitable-context reports that retire occurrences for the owner's words
-- in one study language, matched by the word's vocabulary identity rather than
-- its progress row (ADR 0135 §3; a Primer report has no progress row). Ending a
-- report because the learner moved on keeps its sentence retired.
SELECT * FROM study_report
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language') AND kind = 'unsuitable_context'
   AND end_reason IS DISTINCT FROM 'undone'
 ORDER BY created_at, id;

-- name: ListStudyProgressIdentities :many
-- The vocabulary identities of the learner's Study progress rows named by ID.
SELECT p.id::text AS progress_id, p.item_kind, p.language, p.canonical_lemma, p.upos, p.lexical_discriminator
  FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = ANY (sqlc.arg('progress')::uuid[]);

-- name: GetStudyReportReviewContext :one
-- One Review context of a word with the facts a Production report's cue needs:
-- whether it agrees with the Learned meaning, whether a graded review has used
-- it, whether an Unsuitable-context report retired its sentence, and its
-- occurrence.
SELECT (c.agreement = 'agrees')::boolean AS agrees,
       EXISTS (SELECT 1 FROM study_review_log l
                WHERE l.owner_id = c.owner_id AND l.progress_id = c.progress_id AND l.review_context_id = c.id)::boolean AS used,
       EXISTS (SELECT 1 FROM study_report r
                WHERE r.owner_id = c.owner_id AND r.item_kind = p.item_kind AND r.language = p.language
                  AND r.canonical_lemma = p.canonical_lemma AND r.upos = p.upos AND r.lexical_discriminator = p.lexical_discriminator
                  AND r.kind = 'unsuitable_context' AND r.end_reason IS DISTINCT FROM 'undone'
                  AND r.book_id = c.book_id AND r.analysis_run_id = c.analysis_run_id
                  AND r.corpus_id = c.corpus_id AND r.sentence_ordinal = c.sentence_ordinal)::boolean AS retired,
       c.book_id::text AS book_id, c.analysis_run_id::text AS analysis_run_id, c.corpus_id::text AS corpus_id,
       c.sentence_ordinal, c.token_ordinal
  FROM study_review_context c
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
 WHERE c.owner_id = sqlc.arg('owner')::uuid AND c.id = sqlc.arg('context')::uuid AND c.progress_id = sqlc.arg('progress')::uuid;

-- name: HasRetiringStudyReportForOccurrence :one
-- Whether an Unsuitable-context report not ended as undone retires the sentence
-- of this occurrence for the word's vocabulary identity.
SELECT EXISTS (
    SELECT 1 FROM study_report r
     WHERE r.owner_id = sqlc.arg('owner')::uuid
       AND r.item_kind = sqlc.arg('item_kind') AND r.language = sqlc.arg('language')
       AND r.canonical_lemma = sqlc.arg('canonical_lemma') AND r.upos = sqlc.arg('upos')
       AND r.lexical_discriminator = sqlc.arg('lexical_discriminator')
       AND r.kind = 'unsuitable_context' AND r.end_reason IS DISTINCT FROM 'undone'
       AND r.book_id = sqlc.arg('book')::uuid AND r.analysis_run_id = sqlc.arg('analysis_run')::uuid
       AND r.corpus_id = sqlc.arg('corpus')::uuid AND r.sentence_ordinal = sqlc.arg('sentence_ordinal')
)::boolean AS retired;
