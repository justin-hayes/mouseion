-- Primer reads kept for the preparation lane (#4142). Priming creates no Study
-- progress, review log, forecast or coverage change.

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
