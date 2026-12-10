-- Primer batches and their cards (ADR 0178 decision 7, spec #3646, ticket
-- #3649). Priming creates no Study progress, review log, forecast or coverage
-- change.

-- name: GetStudyPrimerBatchLedger :one
-- The day's Primer batches by outcome. Every row was offered once, so offered
-- counts them all; the day's cap counts only what was taken or declined.
SELECT count(*)::int AS offered,
       count(*) FILTER (WHERE outcome = 'taken')::int AS taken,
       count(*) FILTER (WHERE outcome = 'declined')::int AS declined
  FROM study_primer_batch
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language') AND study_day = sqlc.arg('study_day')::date;

-- name: LockOpenStudyPrimerBatch :one
-- The day's offered and unanswered batch, locked so one offer is recorded once.
SELECT * FROM study_primer_batch
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')
   AND study_day = sqlc.arg('study_day')::date AND outcome = 'offered'
 ORDER BY offered_at, id
 LIMIT 1
 FOR UPDATE;

-- name: GetStudyPrimerBatch :one
SELECT * FROM study_primer_batch
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND language = sqlc.arg('language');

-- name: InsertStudyPrimerBatch :one
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language'), sqlc.arg('study_day')::date, 'offered', sqlc.arg('now')::timestamptz, sqlc.arg('now')::timestamptz)
RETURNING *;

-- name: TakeStudyPrimerBatch :one
-- Marks the day's offered batch taken, under the day's cap on batches taken or
-- declined. No row means the offer is gone or the cap is reached.
UPDATE study_primer_batch AS batch
   SET outcome = 'taken', answered_at = sqlc.arg('now')::timestamptz, updated_at = sqlc.arg('now')::timestamptz
 WHERE batch.owner_id = sqlc.arg('owner') AND batch.id = sqlc.arg('id') AND batch.language = sqlc.arg('language')
   AND batch.outcome = 'offered'
   AND (SELECT count(*) FROM study_primer_batch decided
         WHERE decided.owner_id = batch.owner_id
           AND decided.language = batch.language
           AND decided.study_day = batch.study_day
           AND decided.outcome IN ('taken', 'declined')) < sqlc.arg('batch_limit')::int
RETURNING batch.*;

-- name: DeclineStudyPrimerBatch :one
-- Marks the day's offered batch declined, under the day's cap. No row means the
-- offer is gone or the cap is reached.
UPDATE study_primer_batch AS batch
   SET outcome = 'declined', answered_at = sqlc.arg('now')::timestamptz, updated_at = sqlc.arg('now')::timestamptz
 WHERE batch.owner_id = sqlc.arg('owner') AND batch.id = sqlc.arg('id') AND batch.language = sqlc.arg('language')
   AND batch.outcome = 'offered'
   AND (SELECT count(*) FROM study_primer_batch decided
         WHERE decided.owner_id = batch.owner_id
           AND decided.language = batch.language
           AND decided.study_day = batch.study_day
           AND decided.outcome IN ('taken', 'declined')) < sqlc.arg('batch_limit')::int
RETURNING batch.*;

-- name: InsertStudyPrimerCard :one
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, material_id, "position")
VALUES (sqlc.arg('owner'), sqlc.arg('batch'), sqlc.arg('language'), sqlc.arg('canonical_lemma'), sqlc.arg('upos'),
        sqlc.arg('lexical_discriminator'), sqlc.arg('material'), sqlc.arg('position'))
RETURNING *;

-- name: ListStudyPrimerCards :many
-- The cards of the language's taken Primer batches on the Study day, oldest
-- batch first and in position order: what Today still serves and the words a
-- batch today may not offer again.
SELECT c.*
  FROM study_primer_card c
  JOIN study_primer_batch b ON b.owner_id = c.owner_id AND b.id = c.batch_id
 WHERE c.owner_id = sqlc.arg('owner') AND b.language = sqlc.arg('language')
   AND b.study_day = sqlc.arg('study_day')::date AND b.outcome = 'taken'
 ORDER BY b.offered_at, b.id, c."position";

-- name: ListStudyPrimerCardRecords :many
-- Every Primer card of the language with its batch's Study day and first
-- answer: the inputs Primer selection reads from the card rows across Study
-- days (ADR 0178 §5). Cards belong to taken batches, so a declined batch
-- contributes none.
SELECT c.language, c.canonical_lemma, c.upos, c.lexical_discriminator,
       b.study_day, c.first_answer
  FROM study_primer_card c
  JOIN study_primer_batch b ON b.owner_id = c.owner_id AND b.id = c.batch_id
 WHERE c.owner_id = sqlc.arg('owner') AND b.language = sqlc.arg('language')
   AND b.outcome = 'taken'
 ORDER BY b.study_day, b.offered_at, b.id, c."position";

-- name: GetStudyPrimerCard :one
SELECT * FROM study_primer_card
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: AnswerStudyPrimerCard :execrows
-- Records a Primer card's first answer, or a later Got it. Later Again answers
-- are not stored as answers: they only reorder the batch, moving the card to
-- its end so the other repeats come first. A card already completed, or one
-- whose state the caller did not see, changes no row.
UPDATE study_primer_card AS card
   SET first_answer = CASE WHEN card.first_answer IS NULL THEN sqlc.arg('answer') ELSE card.first_answer END,
       first_answered_at = COALESCE(card.first_answered_at, sqlc.arg('answered_at')::timestamptz),
       got_it_at = CASE WHEN sqlc.arg('answer')::text = 'got-it' THEN sqlc.arg('answered_at')::timestamptz ELSE card.got_it_at END,
       "position" = CASE WHEN NOT sqlc.arg('first')::boolean AND sqlc.arg('answer')::text = 'again'
                         THEN (SELECT COALESCE(max(existing."position"), 0) + 1
                                 FROM study_primer_card existing
                                WHERE existing.owner_id = card.owner_id
                                  AND existing.batch_id = card.batch_id)
                         ELSE card."position" END,
       updated_at = sqlc.arg('answered_at')::timestamptz
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id') AND card.language = sqlc.arg('language')
   AND card.got_it_at IS NULL
   AND ((sqlc.arg('first')::boolean AND card.first_answer IS NULL)
        OR (NOT sqlc.arg('first')::boolean AND card.first_answer IS NOT NULL));
