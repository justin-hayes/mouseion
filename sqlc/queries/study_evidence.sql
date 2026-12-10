-- Study evidence (#3272, spec #3261): the language-wide facts the evidence page
-- rebuilds on every read. Nothing here is stored; each query joins the append-
-- only history to the material or context that was displayed.

-- name: ListStudyEvidenceReviews :many
-- Every graded review of the learner's words in the study language, with the
-- word's identity, the grade, the scheduling state either side and the context
-- the card showed, and the target surface of the material that displayed it.
-- Superseded material is included: it is kept for exactly this history.
SELECT p.item_kind, p.language, p.canonical_lemma, p.upos, p.lexical_discriminator,
       l.reviewed_at, l.grade, l.state_before, l.state_after,
       COALESCE(l.context_kind, '')::text AS context_kind,
       COALESCE(l.review_context_id::text, '')::text AS review_context_id,
       COALESCE(m.target_word, '')::text AS target_word
  FROM study_review_log l
  JOIN study_progress p ON p.owner_id = l.owner_id AND p.id = l.progress_id
  LEFT JOIN study_material m ON m.owner_id = l.owner_id AND m.id = l.material_id
 WHERE l.owner_id = sqlc.arg('owner')::uuid AND p.language = sqlc.arg('language')::text
 ORDER BY l.reviewed_at, l.created_at, l.id;

-- name: ListStudyEvidenceAlreadyKnown :many
-- Every Already-known answer of the learner's words in the study language, with
-- the word's identity and the target surface of the material it answered.
SELECT e.item_kind, e.language, e.canonical_lemma, e.upos, e.lexical_discriminator,
       e.answered_at,
       COALESCE(m.target_word, '')::text AS target_word
  FROM study_already_known_event e
  LEFT JOIN study_material m ON m.owner_id = e.owner_id AND m.id = e.material_id
 WHERE e.owner_id = sqlc.arg('owner')::uuid AND e.language = sqlc.arg('language')::text
 ORDER BY e.answered_at, e.created_at, e.id;

-- name: ListStudyEvidencePrimedMoments :many
-- Every first answer of a Primer card in the study language, with the word's
-- identity and when it was answered. A word was primed before an event when one
-- of its cards was first answered before that moment (ADR 0178 decision 8).
-- Later Again answers are not stored as answers, so they add no moment.
SELECT language, canonical_lemma, upos, lexical_discriminator, first_answered_at
  FROM study_primer_card
 WHERE owner_id = sqlc.arg('owner')::uuid AND language = sqlc.arg('language')::text
   AND first_answered_at IS NOT NULL
 ORDER BY first_answered_at, id;

-- name: ListStudyEvidenceReviewContexts :many
-- Every form a used Review context showed the learner: a graded review whose
-- context kind is review-context contributes that context's written form,
-- falling back to its target word when the form was not recorded, at the review
-- time. A form belongs to the word whose context showed it.
SELECT COALESCE(NULLIF(c.form_surface, ''), c.target_word)::text AS surface,
       l.reviewed_at,
       p.item_kind::text AS item_kind,
       p.language::text AS language,
       p.canonical_lemma::text AS canonical_lemma,
       p.upos::text AS upos,
       COALESCE(p.lexical_discriminator, '')::text AS lexical_discriminator
  FROM study_review_log l
  JOIN study_review_context c ON c.owner_id = l.owner_id AND c.id = l.review_context_id
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND l.context_kind = 'review-context'
   AND p.language = sqlc.arg('language')::text
 ORDER BY l.reviewed_at, l.created_at, l.id;

-- name: ListStudyWordEvidenceForms :many
-- The forms Study has shown one word, from the same sources as the evidence
-- page: the target of material a graded review or Already-known answer
-- displayed (superseded material included), and the form a used Review context
-- showed. Today reads it per card, so it reads one word instead of the
-- language-wide set.
WITH word AS (
  SELECT id, owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator
    FROM study_progress
   WHERE owner_id = sqlc.arg('owner')::uuid AND id = sqlc.arg('progress')::uuid
)
SELECT COALESCE(m.target_word, '')::text AS surface
  FROM study_review_log l
  JOIN word w ON w.owner_id = l.owner_id AND w.id = l.progress_id
  JOIN study_material m ON m.owner_id = l.owner_id AND m.id = l.material_id
UNION
SELECT COALESCE(m.target_word, '')::text AS surface
  FROM word w
  JOIN study_already_known_event e
    ON e.owner_id = w.owner_id AND e.item_kind = w.item_kind AND e.language = w.language
   AND e.canonical_lemma = w.canonical_lemma AND e.upos = w.upos
   AND e.lexical_discriminator = w.lexical_discriminator
  JOIN study_material m ON m.owner_id = e.owner_id AND m.id = e.material_id
UNION
SELECT COALESCE(NULLIF(c.form_surface, ''), c.target_word)::text AS surface
  FROM word w
  JOIN study_review_context c ON c.owner_id = w.owner_id AND c.progress_id = w.id
  JOIN study_review_log l ON l.owner_id = c.owner_id AND l.review_context_id = c.id
 WHERE l.context_kind = 'review-context';

-- name: ListStudyEvidenceReadBooks :many
-- The Books that have a linked Read span in their current analysis, so the
-- evidence page only reads Books the learner has actually read. The token read
-- keeps the study language's tokens. The Encounter derivation still runs per
-- Book.
SELECT DISTINCT k.book_id::text AS book_id
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  JOIN current_analysis_identity cai ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
 WHERE s.owner_id = sqlc.arg('owner')::uuid;

-- name: ListStudyEvidenceAnalyses :many
-- The current analysis of each Book the evidence page reads. The page filters
-- its big token read by these runs instead of joining the current-analysis
-- view per token, which measured hundreds of milliseconds on months of
-- reading.
SELECT book_id::text AS book_id, analysis_run_id::text AS analysis_run_id
  FROM current_analysis_identity
 WHERE owner_id = sqlc.arg('owner')::uuid AND book_id = ANY(sqlc.arg('books')::uuid[]);

-- name: ListStudyEvidenceOccurrences :many
-- The occurrences in the units whose placed Read spans the evidence page
-- derives Encounters from, with the analyzer's facts. The page reads each such
-- unit once and filters the exact placed pieces in Go: joining every token to
-- the placement range multiplies the text by the number of spans read over it,
-- which the scale fixture showed to be minutes. Lemma corrections and person
-- entities are read as small sets (ListStudyEvidenceCorrections and
-- ListStudyEvidencePersonEntities) and applied in Go: a correlated EXISTS per
-- token also measured hundreds of milliseconds on months of reading.
SELECT t.analysis_run_id::text AS analysis_run_id,
       cs.unit_id::text AS unit_id,
       t.sentence_ordinal::bigint AS sentence_ordinal,
       t.token_ordinal::bigint AS token_ordinal,
       t.start_offset::bigint AS token_start,
       t.end_offset::bigint AS token_end,
       t.surface::text AS surface,
       t.canonical_lemma::text AS canonical_lemma,
       t.upos::text AS upos,
       t.dependency::text AS dependency,
       t.lexical_discriminator::text AS lexical_discriminator
  FROM corpus_tokens t
  JOIN corpus_sentences cs ON cs.owner_id = t.owner_id AND cs.analysis_run_id = t.analysis_run_id
   AND cs.corpus_id = t.corpus_id AND cs.sentence_ordinal = t.sentence_ordinal
 WHERE t.owner_id = sqlc.arg('owner')::uuid
   AND t.language = ANY(sqlc.arg('languages')::text[])
   AND t.analysis_run_id = ANY(sqlc.arg('runs')::uuid[])
   AND cs.unit_id = ANY(sqlc.arg('units')::text[]);

-- name: ListStudyEvidenceCorrections :many
-- The learner's Lemma corrections and Occurrence exclusions in the current
-- analyses of the Books the evidence page reads. The page applies them in Go,
-- including the rule that a decision on a shared span applies to its first
-- word only (ADR 0150).
SELECT c.analysis_run_id::text AS analysis_run_id,
       c.source_document_id::text AS unit_id,
       c.start_offset::bigint AS start_offset,
       c.end_offset::bigint AS end_offset,
       COALESCE(c.canonical_lemma, '')::text AS canonical_lemma,
       COALESCE(c.excluded, false)::boolean AS excluded
  FROM occurrence_lemma_corrections c
 WHERE c.owner_id = sqlc.arg('owner')::uuid AND c.analysis_run_id = ANY(sqlc.arg('runs')::uuid[]);

-- name: ListStudyEvidencePersonEntities :many
-- The person entities of the Books' current analyses, which are not vocabulary
-- evidence unless the learner corrects them (ADR 0148). The page marks their
-- tokens in Go.
SELECT e.analysis_run_id::text AS analysis_run_id,
       e.sentence_ordinal::bigint AS sentence_ordinal,
       e.first_word_ordinal::bigint AS first_word_ordinal,
       e.last_word_ordinal::bigint AS last_word_ordinal
  FROM corpus_named_entities e
 WHERE e.owner_id = sqlc.arg('owner')::uuid AND e.type = 'person'
   AND e.analysis_run_id = ANY(sqlc.arg('runs')::uuid[]);
