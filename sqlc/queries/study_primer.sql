-- Primer batches and their cards (ADR 0178 decision 7, spec #3646, ticket
-- #3649). Priming creates no Study progress, review log, forecast or coverage
-- change.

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

-- name: LockStudyPrimerSession :one
-- One named Primer session locked for a Checklist page confirmation, so its
-- cards are confirmed against one state (ADR 0191 §3, §8).
SELECT * FROM study_primer_batch
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND language = sqlc.arg('language')
   AND outcome = 'taken' AND span IS NOT NULL
 FOR UPDATE;

-- name: InsertStudyPrimerCard :one
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, material_id, "position")
VALUES (sqlc.arg('owner'), sqlc.arg('batch'), sqlc.arg('language'), sqlc.arg('canonical_lemma'), sqlc.arg('upos'),
        sqlc.arg('lexical_discriminator'), sqlc.arg('material'), sqlc.arg('position'))
RETURNING *;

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

-- name: LockStudyPrimerCard :one
-- One named Primer card locked for taking its material, so two requests
-- serving the same waiting card cannot each take a different material (ADR 0191
-- §6, §8).
SELECT * FROM study_primer_card
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND language = sqlc.arg('language')
 FOR UPDATE;

-- name: TakeStudyPrimerCardMaterial :one
-- Records the card's word's current ready Study material on a card with none
-- yet (ADR 0191 §6, §8). A card already holding material, or a word with no
-- current ready material, changes no row.
UPDATE study_primer_card AS card
   SET material_id = m.id,
       updated_at = sqlc.arg('now')::timestamptz
  FROM study_material AS m
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id')
   AND card.language = sqlc.arg('language')
   AND card.material_id IS NULL
   AND m.owner_id = card.owner_id AND m.language = card.language
   AND m.item_kind = 'word'
   AND m.canonical_lemma = card.canonical_lemma
   AND m.upos = card.upos
   AND m.lexical_discriminator = card.lexical_discriminator
   AND m.state = 'ready' AND m.superseded_at IS NULL AND m.refresh_of_id IS NULL
RETURNING card.*;

-- name: RevealStudyPrimerCard :execrows
-- Records that a Primer card's front was turned, so its Gloss stays shown and
-- Already known is refused afterwards (ADR 0190 §5, §10). A card answered Again
-- starts its repeat on the front and may be turned again; a card answered
-- Already known or Got it is not turned. A repeat keeps the turn's first time.
UPDATE study_primer_card AS card
   SET revealed_at = COALESCE(card.revealed_at, sqlc.arg('revealed_at')::timestamptz),
       updated_at = sqlc.arg('revealed_at')::timestamptz
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id') AND card.language = sqlc.arg('language')
   AND card.got_it_at IS NULL AND card.first_answer IS DISTINCT FROM 'already-known';

-- name: RecordStudyPrimerChecklistCard :execrows
-- Confirms one card on a Coming-up Checklist page (ADR 0191 §3, §8): marks it
-- checked and, when the learner left it Already known, writes the pre-screen
-- first answer and its time. A card already checked changes no row. already_known
-- is false for Not yet and Discard; Discard wins over Not yet at the caller.
UPDATE study_primer_card AS card
   SET checked_at = sqlc.arg('checked_at')::timestamptz,
       first_answer = CASE WHEN sqlc.arg('already_known')::boolean THEN 'already-known' ELSE card.first_answer END,
       first_answered_at = CASE WHEN sqlc.arg('already_known')::boolean
                                THEN COALESCE(card.first_answered_at, sqlc.arg('checked_at')::timestamptz)
                                ELSE card.first_answered_at END,
       updated_at = sqlc.arg('checked_at')::timestamptz
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id') AND card.batch_id = sqlc.arg('batch')
   AND card.language = sqlc.arg('language') AND card.checked_at IS NULL;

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

-- name: ListStudyPrimerAlreadyKnownWords :many
-- Every word of the language whose Primer card first answer is Already known:
-- the language-wide seed of the Pre-screened-word definition (ADR 0190 §5,
-- §10). The caller applies the rest of the definition, no Study progress and no
-- cancelling Lookup, through domain.StudyPreScreened, and reads each word's
-- Read-text occurrences. A word appears once however many cards answered it;
-- cards belong to taken batches, since a card is written only when its batch is
-- taken.
SELECT DISTINCT language, canonical_lemma, upos, lexical_discriminator
  FROM study_primer_card
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')
   AND first_answer = 'already-known'
 ORDER BY canonical_lemma, upos, lexical_discriminator;

-- name: ListStudyPrimerReadTextOccurrences :many
-- The asked-for words' occurrences in the language's Read text: each effective
-- identity with an occurrence whose sentence its Book's merged counting Read
-- span pieces cover entirely, and the occurrence's Book, analysis run, corpus,
-- sentence and token needed to match Study material (ADR 0159, ADR 0190 §5).
-- The pieces are domain.StudyReadPieces, the same per-sentence test
-- domain.StudyReadTextOf applies, so a Pre-screened entry and Study material
-- cannot disagree about what the learner has read.
--
-- The eligible Books are every Book of the study language with a current
-- analysis, whatever its Browse counts say: any Book of the language carries
-- the claim. Unlike a Screening page, no Not yet answer excludes a word, so the
-- caller applies only the effective identity, an Occurrence exclusion, a person
-- entity and a speaker label, as the Encounter rule does.
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id, cai.source_material_id, cai.snapshot_id
    FROM current_analysis_identity cai
    JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
     AND b.language_tag = sqlc.arg('language')::text
   WHERE cai.owner_id = sqlc.arg('owner')
),
read_units AS MATERIALIZED (
  -- Each unit's pieces as one multirange, so a sentence is tested by a binary
  -- search rather than against every piece of its unit (#3829).
  SELECT p.book_id, p.unit_id, range_agg(int8range(p.start_offset, p.end_offset)) AS read
    FROM ROWS FROM (unnest(sqlc.arg('piece_books')::uuid[]), unnest(sqlc.arg('piece_units')::text[]),
                    unnest(sqlc.arg('piece_starts')::bigint[]), unnest(sqlc.arg('piece_ends')::bigint[]))
         AS p(book_id, unit_id, start_offset, end_offset)
   WHERE p.start_offset < p.end_offset
   GROUP BY p.book_id, p.unit_id
),
wanted AS MATERIALIZED (
  SELECT (sqlc.arg('lemmas')::text[])[i]::text AS canonical_lemma,
         (sqlc.arg('uposes')::text[])[i]::text AS upos,
         (sqlc.arg('discriminators')::text[])[i]::text AS lexical_discriminator
    FROM generate_subscripts(sqlc.arg('lemmas')::text[], 1) AS i
),
tokens AS (
  -- A token stored under one of the asked identities.
  SELECT e.owner_id, e.book_id, e.analysis_run_id, e.corpus_id, e.source_material_id, e.snapshot_id,
         s.unit_id, s.start_offset AS sentence_start, s.end_offset AS sentence_end,
         t.sentence_ordinal, t.token_ordinal, t.start_offset, t.end_offset,
         t.canonical_lemma, t.upos, t.lexical_discriminator, t.dependency
    FROM wanted w
    JOIN corpus_tokens t ON t.owner_id = sqlc.arg('owner')::uuid AND t.canonical_lemma = w.canonical_lemma
     AND t.upos = w.upos AND t.lexical_discriminator = w.lexical_discriminator
    JOIN eligible e ON e.owner_id = t.owner_id AND e.analysis_run_id = t.analysis_run_id AND e.corpus_id = t.corpus_id
    JOIN corpus_sentences s ON s.owner_id = t.owner_id AND s.analysis_run_id = t.analysis_run_id
     AND s.corpus_id = t.corpus_id AND s.sentence_ordinal = t.sentence_ordinal
  UNION ALL
  -- The tokens a learner correction reads under one of the asked lemmas.
  SELECT e.owner_id, e.book_id, e.analysis_run_id, e.corpus_id, e.source_material_id, e.snapshot_id,
         s.unit_id, s.start_offset AS sentence_start, s.end_offset AS sentence_end,
         t.sentence_ordinal, t.token_ordinal, t.start_offset, t.end_offset,
         t.canonical_lemma, t.upos, t.lexical_discriminator, t.dependency
    FROM wanted w
    JOIN occurrence_lemma_corrections c ON c.owner_id = sqlc.arg('owner')::uuid AND c.canonical_lemma = w.canonical_lemma
     AND NOT c.excluded
    JOIN eligible e ON e.owner_id = c.owner_id AND e.book_id = c.book_id
     AND e.analysis_run_id = c.analysis_run_id AND e.corpus_id = c.corpus_id
    JOIN corpus_sentences s ON s.owner_id = c.owner_id AND s.analysis_run_id = c.analysis_run_id
     AND s.corpus_id = c.corpus_id AND s.unit_id = c.source_document_id
    JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
     AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
     AND t.start_offset = c.start_offset AND t.end_offset = c.end_offset
     AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
       WHERE dw.owner_id = t.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
         AND dw.sentence_ordinal = t.sentence_ordinal
         AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
         AND dw.token_ordinal < t.token_ordinal)
)
SELECT tk.book_id::text AS book_id,
       tk.analysis_run_id::text AS analysis_run_id,
       tk.corpus_id::text AS corpus_id,
       tk.sentence_ordinal,
       tk.token_ordinal,
       COALESCE(d.canonical_lemma, tk.canonical_lemma)::text AS canonical_lemma,
       tk.upos::text AS upos,
       CASE WHEN d.canonical_lemma IS NOT NULL AND d.canonical_lemma <> tk.canonical_lemma
            THEN ''::text ELSE tk.lexical_discriminator::text END AS lexical_discriminator,
       tk.dependency::text AS dependency
  FROM tokens tk
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = tk.owner_id AND d.book_id = tk.book_id
   AND d.analysis_run_id = tk.analysis_run_id AND d.corpus_id = tk.corpus_id
   AND d.source_document_id = tk.unit_id AND d.start_offset = tk.start_offset AND d.end_offset = tk.end_offset
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = tk.owner_id AND dw.analysis_run_id = tk.analysis_run_id AND dw.corpus_id = tk.corpus_id
       AND dw.sentence_ordinal = tk.sentence_ordinal
       AND dw.start_offset = tk.start_offset AND dw.end_offset = tk.end_offset
       AND dw.token_ordinal < tk.token_ordinal)
  JOIN read_units u ON u.book_id = tk.book_id AND u.unit_id = tk.unit_id
   AND CASE WHEN tk.sentence_start < tk.sentence_end THEN u.read @> int8range(tk.sentence_start, tk.sentence_end)
            ELSE u.read @> tk.sentence_start OR u.read @> tk.sentence_start - 1 END
 WHERE NOT COALESCE(d.excluded, false)
   AND NOT ((d.canonical_lemma IS NULL OR d.canonical_lemma = tk.canonical_lemma)
     AND EXISTS (SELECT 1 FROM corpus_named_entities pe
       WHERE pe.owner_id = tk.owner_id AND pe.analysis_run_id = tk.analysis_run_id
         AND pe.corpus_id = tk.corpus_id AND pe.sentence_ordinal = tk.sentence_ordinal
         AND pe.type = 'person'
         AND pe.first_word_ordinal <= tk.token_ordinal AND pe.last_word_ordinal >= tk.token_ordinal))
   AND NOT EXISTS (SELECT 1 FROM source_material_unit_role_spans rs
     WHERE rs.owner_id = tk.owner_id AND rs.source_material_id = tk.source_material_id
       AND rs.snapshot_id = tk.snapshot_id AND rs.unit_id = tk.unit_id AND rs.role = 'speaker'
       AND rs.start_offset < tk.end_offset AND rs.end_offset > tk.start_offset)
 GROUP BY tk.book_id, tk.analysis_run_id, tk.corpus_id, tk.sentence_ordinal, tk.token_ordinal,
          tk.canonical_lemma, tk.upos, tk.lexical_discriminator, tk.dependency, d.canonical_lemma;

-- name: AnswerStudyPrimerCard :execrows
-- Records a Primer card's answer: the first when it has none, otherwise a later
-- one. A later Again is not stored as an answer: it only reorders the batch,
-- moving the card to its end so the other repeats come first, and clears the
-- turn so the repeat starts on the front. A card already completed changes no
-- row, and a card pre-screened Already known is never graded: its answer is
-- cleared by its undo first (ADR 0190 §5, §10).
UPDATE study_primer_card AS card
   SET first_answer = COALESCE(card.first_answer, sqlc.arg('answer')::text),
       first_answered_at = COALESCE(card.first_answered_at, sqlc.arg('answered_at')::timestamptz),
       got_it_at = CASE WHEN sqlc.arg('answer')::text = 'got-it' THEN sqlc.arg('answered_at')::timestamptz ELSE card.got_it_at END,
       revealed_at = CASE WHEN sqlc.arg('answer')::text = 'again' THEN NULL ELSE card.revealed_at END,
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
-- first-answered time, no Got it and no recorded turn, so a card already turned
-- and answered, or answered at all, changes no row. got_it_at stays null:
-- Already known completes the card without it.
UPDATE study_primer_card AS card
   SET first_answer = 'already-known',
       first_answered_at = sqlc.arg('answered_at')::timestamptz,
       updated_at = sqlc.arg('answered_at')::timestamptz
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id') AND card.language = sqlc.arg('language')
   AND card.first_answer IS NULL AND card.first_answered_at IS NULL AND card.got_it_at IS NULL
   AND card.revealed_at IS NULL;

-- name: ClearStudyPrimerCardFirstAnswer :execrows
-- Undo of an Already-known first answer: clears the answer and its time
-- together, so the card is offered again (ADR 0190 §5, §10). Only a card still
-- answered Already known and not completed changes a row.
UPDATE study_primer_card AS card
   SET first_answer = NULL, first_answered_at = NULL, updated_at = sqlc.arg('now')::timestamptz
 WHERE card.owner_id = sqlc.arg('owner') AND card.id = sqlc.arg('id') AND card.language = sqlc.arg('language')
   AND card.first_answer = 'already-known' AND card.got_it_at IS NULL;
