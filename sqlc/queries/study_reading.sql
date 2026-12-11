-- Reading-driven new words (spec #3261): where a Started Book's Reading
-- position is in reading order, and the word tokens after it.

-- name: ListStudyReadingStarts :many
-- For each asked-for Book: where its upcoming text starts in reading order. The
-- latest progress_sync report whose anchor is placed in the Book's current
-- analysis decides: a sentence-precision anchor starts at the anchored sentence,
-- a unit-precision one at the unit's start, and a Book with no placed anchor at
-- all starts at its beginning. A newer report whose anchor is not placed yet is
-- skipped, so it cannot make the whole Book look unread. Only a Book with a
-- current completed analysis and ready Browse counts contributes. This start
-- orders upcoming text only; Read text comes from Read spans, with no horizon.
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id, cai.source_material_id, cai.snapshot_id
    FROM current_analysis_identity cai
    JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
     AND b.language_tag = sqlc.arg('language')::text
    JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
     AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
     AND r.language = sqlc.arg('language')::text AND r.builder_version = 5
   WHERE cai.owner_id = sqlc.arg('owner')::uuid
     AND cai.book_id = ANY(sqlc.arg('books')::uuid[])
),
latest AS MATERIALIZED (
  -- The Book's latest progress_sync report whose anchor is placed in the
  -- Book's current analysis. A statistics report is no Device reading position
  -- and never starts upcoming text.
  SELECT DISTINCT ON (r.book_id) r.id, r.book_id, a.precision, a.unit_id, a.unit_offset, a.sentence_ordinal, a.report_id
    FROM reading_position_reports r
    JOIN eligible e ON e.owner_id = r.owner_id AND e.book_id = r.book_id
    JOIN reading_position_anchors a ON a.report_id = r.id
     AND a.owner_id = e.owner_id AND a.analysis_run_id = e.analysis_run_id AND a.corpus_id = e.corpus_id
   WHERE r.owner_id = sqlc.arg('owner')::uuid AND r.source = 'progress_sync'
   ORDER BY r.book_id, r.recorded_at DESC, r.id DESC
)
SELECT e.book_id::text AS book_id,
       COALESCE(l.precision, '')::text AS precision,
       COALESCE(l.unit_id, '')::text AS unit_id,
       COALESCE(l.unit_offset, 0)::bigint AS unit_offset,
       COALESCE(l.sentence_ordinal, 0)::bigint AS sentence_ordinal,
       CASE
         WHEN l.report_id IS NULL THEN 0
         WHEN l.precision = 'unit' THEN COALESCE(su.start_offset, 0)
         ELSE COALESCE(su.start_offset + cs.start_offset, su.start_offset, 0)
       END::bigint AS start_book_offset,
       -- The same start as a sentence ordinal, so the token read can skip
       -- everything before it without reading the unread text. A unit anchor
       -- starts at the unit's first sentence.
       CASE
         WHEN l.report_id IS NULL THEN 0
         WHEN l.precision = 'unit' THEN COALESCE((
           SELECT min(fs.sentence_ordinal) FROM corpus_sentences fs
            WHERE fs.owner_id = e.owner_id AND fs.analysis_run_id = e.analysis_run_id
              AND fs.corpus_id = e.corpus_id AND fs.unit_id = l.unit_id), 0)
         ELSE l.sentence_ordinal
       END::bigint AS start_sentence_ordinal
  FROM eligible e
  LEFT JOIN latest l ON l.book_id = e.book_id
  LEFT JOIN source_material_units su ON su.owner_id = e.owner_id
   AND su.source_material_id = e.source_material_id AND su.snapshot_id = e.snapshot_id
   AND su.unit_id = l.unit_id
  LEFT JOIN corpus_sentences cs ON cs.owner_id = e.owner_id
   AND cs.analysis_run_id = e.analysis_run_id AND cs.corpus_id = e.corpus_id
   AND cs.unit_id = l.unit_id AND cs.sentence_ordinal = l.sentence_ordinal
 ORDER BY e.book_id;

-- name: ListStudyCurrentAnalyses :many
-- The current analysis of each Book in the language that can supply a Study
-- sentence, so a waiting item is tried again when the analysed Books change
-- (spec #3261, issue #3314). Every Book of the language contributes, whatever
-- its reading-state bucket, and its Browse counts must be ready at the builder
-- version Study reads: a newly published analysis becomes evidence exactly when
-- its counts are built, which is when planning is queued for it.
SELECT cai.book_id::text AS book_id,
       cai.analysis_run_id::text AS analysis_run_id,
       cai.corpus_id::text AS corpus_id
  FROM current_analysis_identity cai
  JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
   AND b.language_tag = sqlc.arg('language')::text
  JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
   AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
   AND r.language = sqlc.arg('language')::text AND r.builder_version = 5
 WHERE cai.owner_id = sqlc.arg('owner')::uuid
 ORDER BY cai.book_id;

-- name: ListStudyUpcomingOccurrencePage :many
-- One keyset page of a Book's current-analysis tokens at or after its
-- reading-order start, in reading order, with the analyzer's facts and the
-- learner's decision. The store reads pages per Book and stops once the
-- horizon's word tokens are counted, so it never reads the unread rest of a
-- Book (spec #3261, Further Notes). The keyset is the sentence and token
-- ordinal; sentence ordinals are assigned in reading order, so this matches the
-- Book-absolute offset order. Only tokens whose UPOS is in the vocabulary set
-- supplied by Go, or whose dependency marks a separable verb prefix, enter the
-- page; non-vocabulary tokens such as punctuation and determiners are skipped
-- inside the index scan so a Book's horizon is read in one page instead of
-- several (#3677). The set matches exactly because corpus_tokens.upos holds the
-- analyzer's uppercase tag, the same assumption the frequency-floor read makes.
-- The effective identity, corrections, exclusions, person entities and speaker
-- labels are applied in Go, as the word list applies them. The correction
-- applies to the first word of a shared span only (ADR 0150), checked against
-- the full corpus_tokens table so an earlier non-vocabulary token on the same
-- span still suppresses it. The offset is Book-absolute: the unit's start plus
-- the token's offset in the unit. The offset bound filters the page, as it
-- always has, and drops nothing on the first page because a Reading start's
-- offset is its sentence's or its unit's start, so no token of the start
-- sentence begins before it.
--
-- Materializing the token page lets the query bound corpus_sentences and
-- corpus_named_entities to the page's [min_sentence, max_sentence] range, so
-- each is scanned once by primary key instead of probing per token or hashing
-- the whole Book. Aggregating person entities per sentence into an
-- int8multirange and corrections per unit into a start-offset int8multirange
-- keeps the joins 1:1 with the page on both custom and generic plans, without
-- risking a Cartesian join against source_material_units or per-token probes
-- against corpus_named_entities and occurrence_lemma_corrections. The one
-- lateral correction read serves both its lemma and its exclusion, so the
-- shared-span rule lives in one place (#3677).
WITH eligible AS MATERIALIZED (
  SELECT ca.owner_id, ca.book_id, ca.analysis_run_id, ca.corpus_id, ca.source_material_id, ca.snapshot_id
    FROM current_analysis_identity ca
   WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid
),
units AS MATERIALIZED (
  SELECT u.unit_id, u.start_offset
    FROM eligible ca
    JOIN source_material_units u
      ON u.owner_id = ca.owner_id
     AND u.source_material_id = ca.source_material_id
     AND u.snapshot_id = ca.snapshot_id
),
corrections AS MATERIALIZED (
  SELECT c.owner_id, c.corpus_id, c.analysis_run_id,
         c.source_document_id, c.start_offset, c.end_offset, c.canonical_lemma, c.excluded
    FROM eligible ca
    JOIN occurrence_lemma_corrections c
      ON c.owner_id = ca.owner_id
     AND c.corpus_id = ca.corpus_id
     AND c.analysis_run_id = ca.analysis_run_id
     AND c.book_id = ca.book_id
),
correction_units AS MATERIALIZED (
  SELECT c.source_document_id AS unit_id,
         range_agg(int8range(c.start_offset, c.start_offset, '[]')) AS starts
    FROM corrections c
   GROUP BY c.source_document_id
),
page AS MATERIALIZED (
  SELECT t0.sentence_ordinal, t0.token_ordinal,
         t0.start_offset, t0.end_offset,
         t0.surface, t0.morphology, t0.head,
         t0.canonical_lemma, t0.upos, t0.dependency,
         t0.lexical_discriminator
    FROM eligible ca
    CROSS JOIN LATERAL (
      SELECT t0.sentence_ordinal, t0.token_ordinal,
             t0.start_offset, t0.end_offset,
             t0.surface, t0.morphology, t0.head,
             t0.canonical_lemma, t0.upos, t0.dependency,
             t0.lexical_discriminator
        FROM corpus_tokens t0
       WHERE t0.analysis_run_id = ca.analysis_run_id
         AND t0.language = sqlc.arg('language')::text
         AND (t0.sentence_ordinal, t0.token_ordinal) > (sqlc.arg('after_sentence')::bigint, sqlc.arg('after_token')::bigint)
         AND t0.sentence_ordinal >= sqlc.arg('from_sentence')::bigint
         AND (t0.upos = ANY(sqlc.arg('uposes')::text[]) OR t0.dependency = sqlc.arg('prefix_dependency')::text)
       ORDER BY t0.sentence_ordinal, t0.token_ordinal
       LIMIT sqlc.arg('page_size')::int
    ) t0
),
bounds AS MATERIALIZED (
  SELECT min(sentence_ordinal) AS min_sentence, max(sentence_ordinal) AS max_sentence
    FROM page
),
raw_sentences AS MATERIALIZED (
  SELECT cs.sentence_ordinal, cs.unit_id
    FROM eligible ca
    JOIN bounds b ON b.min_sentence IS NOT NULL
    JOIN corpus_sentences cs
      ON cs.analysis_run_id = ca.analysis_run_id
     AND cs.sentence_ordinal >= b.min_sentence
     AND cs.sentence_ordinal <= b.max_sentence
   WHERE cs.owner_id = ca.owner_id
     AND cs.corpus_id = ca.corpus_id
),
person_entities AS MATERIALIZED (
  SELECT pe.sentence_ordinal,
         range_agg(int8range(pe.first_word_ordinal, pe.last_word_ordinal, '[]')) AS spans
    FROM eligible ca
    JOIN bounds b ON b.min_sentence IS NOT NULL
    JOIN corpus_named_entities pe
      ON pe.analysis_run_id = ca.analysis_run_id
     AND pe.sentence_ordinal >= b.min_sentence
     AND pe.sentence_ordinal <= b.max_sentence
   WHERE pe.owner_id = ca.owner_id
     AND pe.corpus_id = ca.corpus_id
     AND pe.type = 'person'
   GROUP BY pe.sentence_ordinal
   ORDER BY pe.sentence_ordinal
),
sentence_meta AS MATERIALIZED (
  SELECT cs.sentence_ordinal, cs.unit_id,
         u.start_offset AS unit_start_offset,
         pe.spans AS person_spans,
         cu.starts AS correction_starts
    FROM raw_sentences cs
    JOIN units u ON u.unit_id = cs.unit_id
    LEFT JOIN person_entities pe ON pe.sentence_ordinal = cs.sentence_ordinal
    LEFT JOIN correction_units cu ON cu.unit_id = cs.unit_id
)
SELECT t.sentence_ordinal,
       t.token_ordinal,
       s.unit_id::text AS unit_id,
       t.start_offset::bigint AS token_start,
       t.end_offset::bigint AS token_end,
       t.surface::text AS surface,
       COALESCE(t.morphology, '{}'::jsonb)::text AS morphology,
       t.head::bigint AS head,
       t.canonical_lemma::text AS canonical_lemma,
       t.upos::text AS upos,
       t.dependency::text AS dependency,
       t.lexical_discriminator::text AS lexical_discriminator,
       COALESCE(d.canonical_lemma, '')::text AS corrected_lemma,
       COALESCE(d.excluded, false)::boolean AS excluded,
       COALESCE(t.token_ordinal <@ s.person_spans, false)::boolean AS in_person_entity
  FROM page t
  JOIN sentence_meta s ON s.sentence_ordinal = t.sentence_ordinal
  LEFT JOIN LATERAL (
    SELECT c.canonical_lemma, c.excluded
      FROM corrections c
     WHERE s.correction_starts IS NOT NULL
       AND t.start_offset <@ s.correction_starts
       AND c.source_document_id = s.unit_id
       AND c.start_offset = t.start_offset
       AND c.end_offset = t.end_offset
       AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
         WHERE dw.owner_id = c.owner_id AND dw.analysis_run_id = c.analysis_run_id
           AND dw.corpus_id = c.corpus_id AND dw.sentence_ordinal = t.sentence_ordinal
           AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
           AND dw.token_ordinal < t.token_ordinal)
     LIMIT 1
  ) d ON true
 WHERE (s.unit_start_offset + t.start_offset) >= sqlc.arg('from_offset')::bigint
 ORDER BY t.sentence_ordinal, t.token_ordinal;
