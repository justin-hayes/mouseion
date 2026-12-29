-- Study progress and the review log (ADR 0134, spec #2691).

-- name: ListStudyProgress :many
-- reintroducing is true while the word's own Study material has been
-- superseded by a correction and its replacement is not yet in place.
-- awaiting_first_material is true while the word, answered Already known from
-- Known vocabulary (migration 000081) or on a Screening page (ADR 0179 §8),
-- still points at the placeholder its first Study material replaces: it is not
-- a correction.
-- held is true while the word has an open Wrong-word report (ADR 0135 §2),
-- is discarded (ADR 0146 §5) or is Marked known (ADR 0206 §11); it keeps
-- recognition and preparation holding the word.
-- recognition_only_hold is true only while the word is Marked known and no
-- open Wrong-word report holds it (ADR 0207 §1–2): an uncomplicated Marked
-- known hold keeps Production eligible. Both hold flags are read in this one
-- statement, so they cannot disagree.
-- context_reported_at is when its latest Unsuitable-context report that retires
-- a context (not ended as undone) was made (ADR 0135 §3), the epoch when there
-- is none.
-- With id empty the query lists one language's words; with id set it returns
-- that one progress row and language is ignored, so the individual read gets
-- the same hold projection in one round trip. NULLIF keeps the empty id from
-- ever being cast to uuid: a generic plan may evaluate that cast as an index
-- key before the guard beside it.
SELECT sqlc.embed(p), (m.superseded_at IS NOT NULL)::boolean AS reintroducing,
       (m.omission_reason IS NOT DISTINCT FROM 'known_vocabulary_backfill'
        OR m.omission_reason IS NOT DISTINCT FROM 'screening')::boolean AS awaiting_first_material,
       (EXISTS (SELECT 1 FROM study_report r
                 WHERE r.owner_id = p.owner_id AND r.item_kind = p.item_kind AND r.language = p.language AND r.canonical_lemma = p.canonical_lemma
                   AND r.upos = p.upos AND r.lexical_discriminator = p.lexical_discriminator
                   AND r.kind = 'wrong_word' AND r.ended_at IS NULL)
        OR EXISTS (SELECT 1 FROM study_discard d
                  WHERE d.owner_id = p.owner_id AND d.item_kind = p.item_kind AND d.language = p.language AND d.canonical_lemma = p.canonical_lemma
                    AND d.upos = p.upos AND d.lexical_discriminator = p.lexical_discriminator))::boolean AS held,
       (EXISTS (SELECT 1 FROM study_discard d
                 WHERE d.owner_id = p.owner_id AND d.item_kind = p.item_kind AND d.language = p.language AND d.canonical_lemma = p.canonical_lemma
                   AND d.upos = p.upos AND d.lexical_discriminator = p.lexical_discriminator
                   AND d.disposition = 'marked_known')
        AND NOT EXISTS (SELECT 1 FROM study_report r
                 WHERE r.owner_id = p.owner_id AND r.item_kind = p.item_kind AND r.language = p.language AND r.canonical_lemma = p.canonical_lemma
                   AND r.upos = p.upos AND r.lexical_discriminator = p.lexical_discriminator
                   AND r.kind = 'wrong_word' AND r.ended_at IS NULL))::boolean AS recognition_only_hold,
       COALESCE((SELECT max(r.created_at) FROM study_report r
                  WHERE r.owner_id = p.owner_id AND r.progress_id = p.id
                    AND r.kind = 'unsuitable_context' AND r.end_reason IS DISTINCT FROM 'undone'), 'epoch'::timestamptz)::timestamptz AS context_reported_at
  FROM study_progress p
  JOIN study_material m ON m.owner_id = p.owner_id AND m.id = p.material_id
 WHERE p.owner_id = sqlc.arg('owner')
   AND (p.id = NULLIF(sqlc.arg('id')::text, '')::uuid
        OR (sqlc.arg('id')::text = '' AND p.language = sqlc.arg('language')::text))
 ORDER BY p.introduced_at, p.canonical_lemma, p.upos, p.lexical_discriminator, p.item_kind;

-- name: StudyWordsInStudy :many
-- Which of the given words the learner has Study progress in, so a page can
-- mark a handful of words without reading every progress row in the language.
-- An Idiom is no word here.
WITH wanted AS MATERIALIZED (
  SELECT (sqlc.arg('lemmas')::text[])[i]::text AS canonical_lemma,
         (sqlc.arg('uposes')::text[])[i]::text AS upos,
         (sqlc.arg('discriminators')::text[])[i]::text AS lexical_discriminator
    FROM generate_subscripts(sqlc.arg('lemmas')::text[], 1) AS i
)
SELECT DISTINCT p.canonical_lemma, p.upos, p.lexical_discriminator
  FROM wanted w
  JOIN study_progress p ON p.canonical_lemma = w.canonical_lemma
   AND p.upos = w.upos AND p.lexical_discriminator = w.lexical_discriminator
 WHERE p.owner_id = sqlc.arg('owner')
   AND p.language = sqlc.arg('language')
   AND p.item_kind = 'word';

-- name: CountStudyReviewsDueByLanguage :many
-- The reviews still due on one Study day, per language, for the Study tab's due
-- chip and the Study overview. It is
-- domain.StudyCountsToday as one count per language: a review whose due time falls before
-- next_day_start and that was not answered since day_start, or a relearning
-- word; never a withdrawn word, a held one (open Wrong-word report or discarded), one whose
-- material was superseded, or one whose context was reported since day_start.
-- The caller passes domain.StudyDayStart and domain.NextStudyDayStart of now,
-- so SQL needs no time zone.
SELECT p.language, count(*)::bigint AS due
  FROM study_progress p
  JOIN study_material m ON m.owner_id = p.owner_id AND m.id = p.material_id
 WHERE p.owner_id = sqlc.arg('owner')
   AND p.withdrawn_at IS NULL
   AND m.superseded_at IS NULL
   AND NOT EXISTS (SELECT 1 FROM study_report r
                    WHERE r.owner_id = p.owner_id AND r.item_kind = p.item_kind AND r.language = p.language AND r.canonical_lemma = p.canonical_lemma
                      AND r.upos = p.upos AND r.lexical_discriminator = p.lexical_discriminator
                      AND r.kind = 'wrong_word' AND r.ended_at IS NULL)
   AND NOT EXISTS (SELECT 1 FROM study_discard d
                  WHERE d.owner_id = p.owner_id AND d.item_kind = p.item_kind AND d.language = p.language AND d.canonical_lemma = p.canonical_lemma
                    AND d.upos = p.upos AND d.lexical_discriminator = p.lexical_discriminator)
   AND NOT EXISTS (SELECT 1 FROM study_report r
                    WHERE r.owner_id = p.owner_id AND r.progress_id = p.id
                      AND r.kind = 'unsuitable_context' AND r.end_reason IS DISTINCT FROM 'undone'
                      AND r.created_at >= sqlc.arg('day_start')::timestamptz)
   AND ((p.state = 'review'
         AND p.due < sqlc.arg('next_day_start')::timestamptz
         AND (p.last_review IS NULL OR p.last_review < sqlc.arg('day_start')::timestamptz))
        OR p.state = 'relearning')
 GROUP BY p.language;

-- name: LockStudyProgress :one
SELECT * FROM study_progress
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id')
 FOR UPDATE;

-- name: IntroduceStudyWord :one
-- Introduces a word from its ready, current Study material: the word enters
-- study new and due now, with the material's Gloss, citations and dictionary
-- pin as its learned meaning. A word already in study, held by an open
-- Wrong-word report, discarded (ADR 0146), or whose material is not ready and current, returns no
-- row.
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, material_id, introduced_at, learned_meaning,
                            learned_sense_ids, learned_entry_ids, learned_dictionary_pin, state, due)
SELECT m.owner_id, m.item_kind, m.language, m.canonical_lemma, m.upos, m.lexical_discriminator, m.id, sqlc.arg('now')::timestamptz, m.gloss,
       m.cited_sense_ids, m.cited_entry_ids, m.dictionary_pin, 'new', sqlc.arg('now')::timestamptz
  FROM study_material m
 WHERE m.owner_id = sqlc.arg('owner') AND m.id = sqlc.arg('material') AND m.language = sqlc.arg('language')
   AND m.state = 'ready' AND m.superseded_at IS NULL
   AND NOT EXISTS (SELECT 1 FROM study_report r
                    WHERE r.owner_id = m.owner_id AND r.item_kind = m.item_kind AND r.language = m.language AND r.canonical_lemma = m.canonical_lemma
                      AND r.upos = m.upos AND r.lexical_discriminator = m.lexical_discriminator
                      AND r.kind = 'wrong_word' AND r.ended_at IS NULL)
   AND NOT EXISTS (SELECT 1 FROM study_discard d
                    WHERE d.owner_id = m.owner_id AND d.item_kind = m.item_kind AND d.language = m.language AND d.canonical_lemma = m.canonical_lemma
                      AND d.upos = m.upos AND d.lexical_discriminator = m.lexical_discriminator)
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) DO NOTHING
RETURNING *;

-- name: RebindUntouchedStudyProgress :one
-- Rebinds an untouched new-word progress row (state new, no reps) to its
-- current ready, usable material when its plan entry is first presented. A
-- legacy row taken in a retired batch is rebound without a second progress row
-- (ADR 0193 §10).
UPDATE study_progress p
   SET material_id = m.id,
       introduced_at = sqlc.arg('now')::timestamptz,
       learned_meaning = m.gloss,
       learned_sense_ids = m.cited_sense_ids,
       learned_entry_ids = m.cited_entry_ids,
       learned_dictionary_pin = m.dictionary_pin,
       state = 'new',
       due = sqlc.arg('now')::timestamptz,
       stability = 0,
       difficulty = 0,
       scheduled_days = 0,
       reps = 0,
       remaining_steps = 0,
       last_review = NULL,
       updated_at = sqlc.arg('now')::timestamptz
  FROM study_material m
 WHERE p.owner_id = sqlc.arg('owner') AND p.id = sqlc.arg('id')::uuid
   AND p.state = 'new' AND p.reps = 0 AND p.withdrawn_at IS NULL
   AND m.owner_id = p.owner_id AND m.id = sqlc.arg('material')::uuid
   AND m.item_kind = p.item_kind AND m.language = p.language AND m.canonical_lemma = p.canonical_lemma
   AND m.upos = p.upos AND m.lexical_discriminator = p.lexical_discriminator
   AND m.state = 'ready' AND m.superseded_at IS NULL
RETURNING p.*;

-- name: UpdateStudyProgressMemory :exec
UPDATE study_progress
   SET state = sqlc.arg('state'), due = sqlc.arg('due'), stability = sqlc.arg('stability'),
       difficulty = sqlc.arg('difficulty'), scheduled_days = sqlc.arg('scheduled_days'),
       reps = sqlc.arg('reps'), lapses = sqlc.arg('lapses'), remaining_steps = sqlc.arg('remaining_steps'),
       last_review = sqlc.arg('last_review'), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: AppendStudyReviewLog :execrows
-- The review log records the material the card showed (which may be an
-- earlier material after a refresh), the kind of card shown and, for a
-- Review-context card, the context itself. A context is written only when it
-- belongs to the word, agrees with its Learned meaning and is unused: marking
-- it used is the same append. No row means the context was already used or was
-- not the word's.
-- created_at is stamped at write time under the Study action lock, not at
-- transaction start (now()), so a concurrent grade that acquires the lock after
-- a mark is ordered after it for the Undo later-action check (ADR 0206 §8).
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind, review_context_id, created_at)
SELECT sqlc.arg('owner'), sqlc.arg('progress'), sqlc.arg('material'), sqlc.arg('grade'), sqlc.arg('reviewed_at'),
       sqlc.arg('study_day')::date, sqlc.arg('state_before')::jsonb, sqlc.arg('state_after')::jsonb,
       sqlc.arg('context_kind'), sqlc.narg('review_context')::uuid, clock_timestamp()
 WHERE sqlc.narg('review_context')::uuid IS NULL
    OR EXISTS (SELECT 1 FROM study_review_context c
                WHERE c.owner_id = sqlc.arg('owner') AND c.id = sqlc.narg('review_context')::uuid
                  AND c.progress_id = sqlc.arg('progress') AND c.agreement = 'agrees'
                  AND NOT EXISTS (SELECT 1 FROM study_review_log l
                                   WHERE l.owner_id = c.owner_id AND l.review_context_id = c.id));

-- name: ListStudyReviewLog :many
SELECT * FROM study_review_log
 WHERE owner_id = sqlc.arg('owner') AND progress_id = sqlc.arg('progress')
 ORDER BY reviewed_at, created_at, id;

-- name: SupersedeStudyMaterial :execrows
-- A correction left the word's introducing occurrence resolving elsewhere:
-- its current material is replaced, so the word has none and new material is
-- prepared. The superseded record is kept for the review log.
UPDATE study_material
   SET superseded_at = now(), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND superseded_at IS NULL;

-- name: SupersedeUnintroducedStudyMaterial :one
-- Planning replaces material whose current occurrence is no longer an Eligible
-- occurrence, but only while the word is still unintroduced: no Study progress
-- row names its identity. A learner who started or graded it after planning
-- read progress keeps its material for the correction check (spec #4401,
-- ADR 0134 §6). The superseded record is kept for the review log. A missing,
-- foreign or already superseded material returns no row.
WITH target AS (
  SELECT m.id, m.owner_id, m.item_kind, m.language, m.canonical_lemma, m.upos, m.lexical_discriminator
    FROM study_material m
   WHERE m.owner_id = sqlc.arg('owner') AND m.id = sqlc.arg('id')
     AND m.superseded_at IS NULL
   FOR UPDATE
),
introduced AS (
  SELECT EXISTS (SELECT 1
                   FROM study_progress p
                   JOIN target t ON p.owner_id = t.owner_id AND p.item_kind = t.item_kind
                    AND p.language = t.language AND p.canonical_lemma = t.canonical_lemma
                    AND p.upos = t.upos AND p.lexical_discriminator = t.lexical_discriminator) AS present
),
updated AS (
  UPDATE study_material m
     SET superseded_at = now(), updated_at = now()
    FROM target t, introduced i
   WHERE m.owner_id = t.owner_id AND m.id = t.id AND NOT i.present
  RETURNING m.id
)
SELECT (SELECT count(*) FROM updated) = 1 AS superseded
  FROM target;

-- name: SetStudyProgressWithdrawn :execrows
UPDATE study_progress
   SET withdrawn_at = sqlc.narg('withdrawn_at')::timestamptz, withdrawn_reason = NULL, updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id')
   AND (withdrawn_at IS NULL) <> (sqlc.narg('withdrawn_at')::timestamptz IS NULL);

-- name: CompleteStudyReintroductions :execrows
-- Moves each word whose replacement material is ready onto it: the new
-- Gloss becomes the learned meaning and the word is marked corrected, unless
-- the replaced material is the first-material placeholder of a word answered
-- Already known from Known vocabulary or on a Screening page: that is its
-- first material, not a correction. The FSRS state is not touched.
UPDATE study_progress p
   SET material_id = m.id, learned_meaning = m.gloss, learned_sense_ids = m.cited_sense_ids,
       learned_entry_ids = m.cited_entry_ids, learned_dictionary_pin = m.dictionary_pin,
       corrected_at = CASE WHEN old.omission_reason IS DISTINCT FROM 'known_vocabulary_backfill'
                            AND old.omission_reason IS DISTINCT FROM 'screening'
                           THEN sqlc.arg('now')::timestamptz ELSE p.corrected_at END,
       updated_at = now()
  FROM study_material m, study_material old
 WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language') AND p.withdrawn_at IS NULL
   AND old.owner_id = p.owner_id AND old.id = p.material_id
   AND m.owner_id = p.owner_id AND m.item_kind = p.item_kind AND m.language = p.language AND m.canonical_lemma = p.canonical_lemma
   AND m.upos = p.upos AND m.lexical_discriminator = p.lexical_discriminator
   AND m.refresh_of_id IS NULL
   AND m.superseded_at IS NULL AND m.state = 'ready' AND m.id <> p.material_id;

-- name: CompleteStudyRefreshes :execrows
-- Moves each word onto its ready refresh after an Analysis update changed its
-- sentence: the new Gloss becomes the learned meaning, with its cited senses,
-- entries and dictionary pin (ADR 0154). The FSRS state, due time, introduction
-- and correction time are untouched: a refresh is not a correction. When the
-- new Gloss differs from the earlier Learned meaning, meaning_refreshed_at
-- records when, so the card can note the change until the next answer.
UPDATE study_progress p
   SET material_id = r.id, learned_meaning = r.gloss,
       meaning_refreshed_at = CASE WHEN p.learned_meaning IS DISTINCT FROM r.gloss
                                   THEN sqlc.arg('now')::timestamptz ELSE p.meaning_refreshed_at END,
       learned_sense_ids = r.cited_sense_ids, learned_entry_ids = r.cited_entry_ids,
       learned_dictionary_pin = r.dictionary_pin, updated_at = now()
  FROM study_material r, study_material old
 WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language') AND p.withdrawn_at IS NULL
   AND old.owner_id = p.owner_id AND old.id = p.material_id AND old.superseded_at IS NULL
   AND r.owner_id = p.owner_id AND r.item_kind = p.item_kind AND r.language = p.language
   AND r.canonical_lemma = p.canonical_lemma AND r.upos = p.upos
   AND r.lexical_discriminator = p.lexical_discriminator
   AND r.refresh_of_id = old.id AND r.state = 'ready' AND r.superseded_at IS NULL
   AND NOT EXISTS (SELECT 1 FROM study_report w
                    WHERE w.owner_id = p.owner_id AND w.item_kind = p.item_kind AND w.language = p.language
                      AND w.canonical_lemma = p.canonical_lemma AND w.upos = p.upos
                      AND w.lexical_discriminator = p.lexical_discriminator
                      AND w.kind = 'wrong_word' AND w.ended_at IS NULL)
   AND NOT EXISTS (SELECT 1 FROM study_discard d
                    WHERE d.owner_id = p.owner_id AND d.item_kind = p.item_kind AND d.language = p.language
                      AND d.canonical_lemma = p.canonical_lemma AND d.upos = p.upos
                      AND d.lexical_discriminator = p.lexical_discriminator);

-- name: SupersedeRefreshedStudyMaterial :execrows
-- The earlier material of a completed refresh is replaced, kept for the review
-- log. It is superseded before the refresh's reference is cleared, so the one
-- current-material index never sees both.
UPDATE study_material old
   SET superseded_at = now(), updated_at = now()
  FROM study_material r
 WHERE old.owner_id = sqlc.arg('owner') AND old.language = sqlc.arg('language')
   AND r.owner_id = old.owner_id AND r.language = old.language AND r.refresh_of_id = old.id
   AND r.state = 'ready' AND r.superseded_at IS NULL AND old.superseded_at IS NULL
   AND EXISTS (SELECT 1 FROM study_progress p WHERE p.owner_id = r.owner_id AND p.material_id = r.id);

-- name: SettleStudyRefreshes :execrows
-- A completed refresh becomes the word's ordinary current material: it no
-- longer points at what it replaced, so a later Analysis update can refresh it
-- again.
UPDATE study_material r
   SET refresh_of_id = NULL, updated_at = now()
 WHERE r.owner_id = sqlc.arg('owner') AND r.language = sqlc.arg('language')
   AND r.refresh_of_id IS NOT NULL AND r.state = 'ready' AND r.superseded_at IS NULL
   AND EXISTS (SELECT 1 FROM study_progress p WHERE p.owner_id = r.owner_id AND p.material_id = r.id);

-- name: WithdrawUnpreparableStudyReintroductions :many
-- A word whose replacement material cannot be prepared has no usable
-- occurrence left: it is withdrawn, with its progress kept. A word whose
-- contexts the learner reported as unsuitable is withdrawn with the reason
-- 'no_suitable_context' (ADR 0135 §3): its other contexts are retired or fail
-- the sentence-quality gate. The withdrawn identities are returned so the
-- caller can remove their daily plan entries.
UPDATE study_progress p
   SET withdrawn_at = sqlc.arg('now')::timestamptz, updated_at = now(),
       withdrawn_reason = CASE WHEN EXISTS (SELECT 1 FROM study_report r
                                             WHERE r.owner_id = p.owner_id AND r.progress_id = p.id
                                               AND r.kind = 'unsuitable_context' AND r.end_reason IS DISTINCT FROM 'undone')
                               THEN 'no_suitable_context' END
  FROM study_material m
 WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language') AND p.withdrawn_at IS NULL
   AND m.owner_id = p.owner_id AND m.item_kind = p.item_kind AND m.language = p.language AND m.canonical_lemma = p.canonical_lemma
   AND m.upos = p.upos AND m.lexical_discriminator = p.lexical_discriminator
   AND m.refresh_of_id IS NULL
   AND m.superseded_at IS NULL AND m.state = 'unpreparable' AND m.id <> p.material_id
RETURNING p.item_kind, p.language, p.canonical_lemma, p.upos, p.lexical_discriminator;

-- name: ListStudyPlanningTargets :many
-- Every learner and Study language with a Book or Study progress, so the
-- Study-day rollover makes a plan and plans each one: a Book-only language gets
-- its plan (ADR 0196 §4). A language is included whatever its Study status; the
-- service filters it by the served languages.
SELECT DISTINCT owner_id::text AS owner_id, language::text AS language
  FROM (
    SELECT owner_id, language_tag AS language FROM books
     WHERE language_tag IS NOT NULL AND language_tag <> ''
    UNION
    SELECT owner_id, language FROM study_progress WHERE language <> ''
  ) targets
 ORDER BY owner_id, language;

-- name: ListStudyLanguageLastStudied :many
-- The latest recognition or Production review in each study language, in one
-- read across languages (ADR 0195 §4). Both logs count; a language with no
-- review is absent.
SELECT reviews.language, max(reviews.reviewed_at)::timestamptz AS last_studied
  FROM (
    SELECT p.language, l.reviewed_at
      FROM study_review_log l
      JOIN study_progress p ON p.owner_id = l.owner_id AND p.id = l.progress_id
     WHERE l.owner_id = sqlc.arg('owner')
    UNION ALL
    SELECT p.language, l.reviewed_at
      FROM study_production_review_log l
      JOIN study_production_progress pp ON pp.owner_id = l.owner_id AND pp.id = l.production_id
      JOIN study_progress p ON p.owner_id = pp.owner_id AND p.id = pp.progress_id
     WHERE l.owner_id = sqlc.arg('owner')
  ) reviews
 GROUP BY reviews.language;

-- name: GetStudyProgress :one
SELECT * FROM study_progress
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');


-- name: GetStudyCorpusChangedAt :one
-- The newest change to the Corpus of the study language: a Book of the
-- language created, or an analysis run of one of its Books completing, or a
-- confirmed Lemma correction or Occurrence exclusion that changes which
-- occurrences belong to a word: a correction row written, a word
-- re-introduced after its correction, a report ended by an undo, correction or
-- exclusion, or a Book's candidate counts rebuilt, which follows every decision
-- change (a deleted decision leaves no row of its own) and every completed
-- analysis; the Unix epoch means none.
SELECT GREATEST(
  COALESCE((SELECT max(d.updated_at)
              FROM occurrence_lemma_corrections d
              JOIN books b ON b.owner_id = d.owner_id AND b.id = d.book_id
             WHERE d.owner_id = sqlc.arg('owner') AND b.language_tag = sqlc.arg('language')::text), 'epoch'::timestamptz),
  COALESCE((SELECT max(c.ready_at)
              FROM idiom_candidate_count_readiness c
             WHERE c.owner_id = sqlc.arg('owner') AND c.language = sqlc.arg('language')::text), 'epoch'::timestamptz),
  COALESCE((SELECT max(p.corrected_at) FROM study_progress p
             WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')), 'epoch'::timestamptz),
  COALESCE((SELECT max(r.ended_at) FROM study_report r
             WHERE r.owner_id = sqlc.arg('owner') AND r.language = sqlc.arg('language')
               AND r.end_reason IN ('undone', 'corrected', 'excluded')), 'epoch'::timestamptz),
  COALESCE((SELECT max(b.created_at)
              FROM books b
             WHERE b.owner_id = sqlc.arg('owner') AND b.language_tag = sqlc.arg('language')::text), 'epoch'::timestamptz),
  COALESCE((SELECT max(r.completed_at)
              FROM analysis_runs r
              JOIN source_materials sm ON sm.owner_id = r.owner_id AND sm.id = r.source_material_id
              JOIN books b ON b.owner_id = sm.owner_id AND b.id = sm.book_id
             WHERE r.owner_id = sqlc.arg('owner') AND r.state = 'completed'
               AND b.language_tag = sqlc.arg('language')::text), 'epoch'::timestamptz)
)::timestamptz AS changed_at;
