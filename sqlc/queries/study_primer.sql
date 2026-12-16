-- Primer reads kept for the preparation lane and the retired pre-screen
-- compatibility (#4142). Priming creates no Study progress, review log,
-- forecast or coverage change.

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
