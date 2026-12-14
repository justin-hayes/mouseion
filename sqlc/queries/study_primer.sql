-- Primer batches and their cards (ADR 0178 decision 7, spec #3646, ticket
-- #3649). Priming creates no Study progress, review log, forecast or coverage
-- change.

-- name: GetStudyPrimerBatchLedger :one
-- The day's Today Primer batches by outcome. Every row was offered once, so
-- offered counts them all; the day's cap counts only what was taken or
-- declined. A Primer session has a span and is counted by neither: the ledger
-- is Today's alone (ADR 0190 §1, §10).
SELECT count(*)::int AS offered,
       count(*) FILTER (WHERE outcome = 'taken')::int AS taken,
       count(*) FILTER (WHERE outcome = 'declined')::int AS declined
  FROM study_primer_batch
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language') AND study_day = sqlc.arg('study_day')::date
   AND span IS NULL;

-- name: LockOpenStudyPrimerBatch :one
-- The day's offered and unanswered Today batch, locked so one offer is recorded
-- once. A session is never on offer (ADR 0190 §10).
SELECT * FROM study_primer_batch
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')
   AND study_day = sqlc.arg('study_day')::date AND outcome = 'offered'
   AND span IS NULL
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

-- name: InsertStudyPrimerSession :one
-- Records a Primer session when the learner starts it: taken with the span
-- chosen, in word tokens. The start is the decision to take the session, so
-- offered_at and answered_at are the same moment and the answered check holds
-- (ADR 0190 §3, §10).
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, span, offered_at, answered_at, updated_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language'), sqlc.arg('study_day')::date, 'taken', sqlc.arg('span')::int,
        sqlc.arg('now')::timestamptz, sqlc.arg('now')::timestamptz, sqlc.arg('now')::timestamptz)
RETURNING *;

-- name: GetStudyPrimerSession :one
-- One named Primer session: taken with a span. A session is always addressed by
-- the ID starting it returned, never as "the latest" (ADR 0190 §3).
SELECT * FROM study_primer_batch
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND language = sqlc.arg('language')
   AND outcome = 'taken' AND span IS NOT NULL;

-- name: DecideStudyPrimerBatch :one
-- Marks the day's offered Today batch taken or declined, under the day's cap on
-- batches taken or declined. One query serves both decisions. No row means the
-- offer is gone or the cap is reached. A session has a span and takes no part
-- (ADR 0190 §10).
UPDATE study_primer_batch AS batch
   SET outcome = sqlc.arg('outcome')::text, answered_at = sqlc.arg('now')::timestamptz, updated_at = sqlc.arg('now')::timestamptz
 WHERE batch.owner_id = sqlc.arg('owner') AND batch.id = sqlc.arg('id') AND batch.language = sqlc.arg('language')
   AND batch.outcome = 'offered' AND batch.span IS NULL
   AND (SELECT count(*) FROM study_primer_batch decided
         WHERE decided.owner_id = batch.owner_id
           AND decided.language = batch.language
           AND decided.study_day = batch.study_day
           AND decided.span IS NULL
           AND decided.outcome IN ('taken', 'declined')) < sqlc.arg('batch_limit')::int
RETURNING batch.*;

-- name: InsertStudyPrimerCard :one
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, material_id, "position")
VALUES (sqlc.arg('owner'), sqlc.arg('batch'), sqlc.arg('language'), sqlc.arg('canonical_lemma'), sqlc.arg('upos'),
        sqlc.arg('lexical_discriminator'), sqlc.arg('material'), sqlc.arg('position'))
RETURNING *;

-- name: ListStudyPrimerCards :many
-- The cards of the language's taken Today Primer batches on the Study day,
-- oldest batch first and in position order: what Today still serves and the
-- words a batch today may not offer again. A session has a span and is not
-- served as a Today batch (ADR 0190 §3, §10).
SELECT c.*
  FROM study_primer_card c
  JOIN study_primer_batch b ON b.owner_id = c.owner_id AND b.id = c.batch_id
 WHERE c.owner_id = sqlc.arg('owner') AND b.language = sqlc.arg('language')
   AND b.study_day = sqlc.arg('study_day')::date AND b.outcome = 'taken' AND b.span IS NULL
 ORDER BY b.offered_at, b.id, c."position";

-- name: ListStudyPrimerSessionCards :many
-- The cards of one named Primer session, in rank order. The session must be
-- taken with a span and belong to the learner and language; an empty result is
-- a session whose words were none ready (ADR 0190 §3).
SELECT c.*
  FROM study_primer_card c
  JOIN study_primer_batch b ON b.owner_id = c.owner_id AND b.id = c.batch_id
 WHERE c.owner_id = sqlc.arg('owner') AND b.id = sqlc.arg('batch') AND b.language = sqlc.arg('language')
   AND b.outcome = 'taken' AND b.span IS NOT NULL
 ORDER BY c."position", c.id;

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

-- name: ListStudyPrimerAlreadyKnownIdentities :many
-- The given words whose Primer card first answer is Already known: the raw
-- answer that makes a word a Pre-screened-word candidate (ADR 0190 §5, §10).
-- The caller applies the rest of the definition, no Study progress and no
-- cancelling Lookup, through domain.StudyPreScreened. A word appears once
-- however many cards answered it; cards belong to taken batches, since a card
-- is written only when its batch is taken.
WITH wanted AS MATERIALIZED (
  SELECT (sqlc.arg('lemmas')::text[])[i]::text AS canonical_lemma,
         (sqlc.arg('uposes')::text[])[i]::text AS upos,
         (sqlc.arg('discriminators')::text[])[i]::text AS lexical_discriminator
    FROM generate_subscripts(sqlc.arg('lemmas')::text[], 1) AS i
)
SELECT DISTINCT c.canonical_lemma, c.upos, c.lexical_discriminator
  FROM wanted w
  JOIN study_primer_card c ON c.canonical_lemma = w.canonical_lemma
   AND c.upos = w.upos AND c.lexical_discriminator = w.lexical_discriminator
 WHERE c.owner_id = sqlc.arg('owner') AND c.language = sqlc.arg('language')
   AND c.first_answer = 'already-known';

-- name: AnswerStudyPrimerCard :execrows
-- Records a Primer card's answer: the first when it has none, otherwise a later
-- one. A later Again is not stored as an answer: it only reorders the batch,
-- moving the card to its end so the other repeats come first. A card already
-- completed changes no row, and a card pre-screened Already known is never
-- graded: its answer is cleared by its undo first (ADR 0190 §5).
UPDATE study_primer_card AS card
   SET first_answer = COALESCE(card.first_answer, sqlc.arg('answer')::text),
       first_answered_at = COALESCE(card.first_answered_at, sqlc.arg('answered_at')::timestamptz),
       got_it_at = CASE WHEN sqlc.arg('answer')::text = 'got-it' THEN sqlc.arg('answered_at')::timestamptz ELSE card.got_it_at END,
       "position" = CASE WHEN card.first_answer IS NOT NULL AND sqlc.arg('answer')::text = 'again'
                         THEN (SELECT COALESCE(max(existing."position"), 0) + 1
                                 FROM study_primer_card existing
                                WHERE existing.owner_id = card.owner_id
                                  AND existing.batch_id = card.batch_id)
                         ELSE card."position" END,
       updated_at = sqlc.arg('answered_at')::timestamptz
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id') AND card.language = sqlc.arg('language')
   AND card.got_it_at IS NULL
   AND card.first_answer IS DISTINCT FROM 'already-known';

-- name: PreScreenStudyPrimerCard :execrows
-- Records a Primer card's first answer Already known, which pre-screens the
-- word (ADR 0190 §5, §10). Only an untouched card takes it: no first answer, no
-- first-answered time and no Got it, so a card already turned and answered, or
-- answered at all, changes no row. got_it_at stays null: Already known completes
-- the card without it.
UPDATE study_primer_card AS card
   SET first_answer = 'already-known',
       first_answered_at = sqlc.arg('answered_at')::timestamptz,
       updated_at = sqlc.arg('answered_at')::timestamptz
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id') AND card.language = sqlc.arg('language')
   AND card.first_answer IS NULL AND card.first_answered_at IS NULL AND card.got_it_at IS NULL;

-- name: ClearStudyPrimerCardFirstAnswer :execrows
-- Undo of an Already-known first answer: clears the answer and its time
-- together, so the card is offered again (ADR 0190 §5, §10). Only a card still
-- answered Already known and not completed changes a row.
UPDATE study_primer_card AS card
   SET first_answer = NULL, first_answered_at = NULL, updated_at = sqlc.arg('now')::timestamptz
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id') AND card.language = sqlc.arg('language')
   AND card.first_answer = 'already-known' AND card.got_it_at IS NULL;

