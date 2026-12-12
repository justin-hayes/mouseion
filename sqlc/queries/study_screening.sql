-- Screening (ADR 0179): the words a Screening page may offer.

-- name: ListStudyScreeningIdentities :many
-- The effective vocabulary identities with at least one occurrence inside the
-- given Book-absolute Read text ranges, so Screening offers only words the
-- learner has met (ADR 0179 §3, ADR 0159). The ranges are the ones
-- domain.StudyReadTextOf returns, as parallel arrays: a Book id and the
-- half-open start and end of each range in its current analysis.
--
-- The eligibility is ListStudyCandidates': a Book in the study language whose
-- Browse counts are ready at the builder version this file reads. The same
-- vocabulary rules apply: a token on a speaker label, one inside a person
-- entity unless a learner correction names it a word, and an excluded
-- occurrence contribute nothing. A corrected token is read under its decision's lemma, as
-- the frequency forms read it; its part of speech stays the token's, and its
-- discriminator is cleared as selection.Effective clears it. A word the learner
-- answered Not yet on a Screening page is never met again (ADR 0179 §3, §9).
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id,
         cai.source_material_id, cai.snapshot_id
    FROM current_analysis_identity cai
    JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
     AND b.language_tag = sqlc.arg('language')::text
    JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
     AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
     AND r.language = sqlc.arg('language')::text AND r.builder_version = 5
   WHERE cai.owner_id = sqlc.arg('owner')
),
read_ranges AS MATERIALIZED (
  SELECT (sqlc.arg('books')::uuid[])[i]::uuid AS book_id,
         (sqlc.arg('starts')::bigint[])[i]::bigint AS start_offset,
         (sqlc.arg('ends')::bigint[])[i]::bigint AS end_offset
    FROM generate_subscripts(sqlc.arg('books')::uuid[], 1) AS i
)
SELECT DISTINCT COALESCE(d.canonical_lemma, t.canonical_lemma)::text AS canonical_lemma,
       t.upos::text AS upos,
       CASE WHEN d.canonical_lemma IS NOT NULL AND d.canonical_lemma <> t.canonical_lemma
            THEN ''::text ELSE t.lexical_discriminator::text END AS lexical_discriminator,
       t.dependency::text AS dependency
  FROM read_ranges r
  JOIN eligible e ON e.book_id = r.book_id
  JOIN corpus_sentences s ON s.owner_id = e.owner_id AND s.analysis_run_id = e.analysis_run_id
   AND s.corpus_id = e.corpus_id
  JOIN source_material_units su ON su.owner_id = e.owner_id AND su.source_material_id = e.source_material_id
   AND su.snapshot_id = e.snapshot_id AND su.unit_id = s.unit_id
  JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
   AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
   AND d.analysis_run_id = t.analysis_run_id AND d.corpus_id = t.corpus_id
   AND d.source_document_id = s.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = e.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
       AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE su.start_offset + s.end_offset > r.start_offset
   AND su.start_offset + s.start_offset < r.end_offset
   AND su.start_offset + t.start_offset >= r.start_offset
   AND su.start_offset + t.start_offset < r.end_offset
   AND NOT COALESCE(d.excluded, false)
   AND NOT ((d.canonical_lemma IS NULL OR d.canonical_lemma = t.canonical_lemma)
     AND EXISTS (SELECT 1 FROM corpus_named_entities pe
       WHERE pe.owner_id = e.owner_id AND pe.analysis_run_id = t.analysis_run_id
         AND pe.corpus_id = t.corpus_id AND pe.sentence_ordinal = t.sentence_ordinal
         AND pe.type = 'person'
         AND pe.first_word_ordinal <= t.token_ordinal AND pe.last_word_ordinal >= t.token_ordinal))
   AND NOT EXISTS (SELECT 1 FROM source_material_unit_role_spans rs
     WHERE rs.owner_id = e.owner_id AND rs.source_material_id = e.source_material_id
       AND rs.snapshot_id = e.snapshot_id AND rs.unit_id = s.unit_id AND rs.role = 'speaker'
       AND rs.start_offset < t.end_offset AND rs.end_offset > t.start_offset)
   AND NOT EXISTS (SELECT 1 FROM study_screening_not_yet n
     WHERE n.owner_id = e.owner_id AND n.item_kind = 'word'
       AND n.language = sqlc.arg('language')::text
       AND n.canonical_lemma = COALESCE(d.canonical_lemma, t.canonical_lemma)
       AND n.upos = t.upos
       AND n.lexical_discriminator = CASE WHEN d.canonical_lemma IS NOT NULL AND d.canonical_lemma <> t.canonical_lemma
                                          THEN ''::text ELSE t.lexical_discriminator::text END);

-- name: ListStudyScreeningIdentitiesAmong :many
-- ListStudyScreeningIdentities for the given identities only, so confirming a
-- Screening page re-checks the words it submitted without reading every word
-- or sentence met in Read text (#3828). A token is in Read text when its
-- sentence lies inside one of the given pieces: each Book's counting Read
-- spans merged per unit (domain.StudyReadPieces), the per-sentence test of the
-- rule ListStudyScreeningIdentities' ranges come from. The Books and
-- vocabulary rules are ListStudyScreeningIdentities', but the tokens are found
-- through the run-and-lemma index from the given identities and the learner
-- corrections naming their lemmas, so the cost follows those words'
-- occurrences. The caller keeps the identities it asked for, since a token
-- found under its stored lemma may be read under its correction's.
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id,
         cai.source_material_id, cai.snapshot_id
    FROM current_analysis_identity cai
    JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
     AND b.language_tag = sqlc.arg('language')::text
    JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
     AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
     AND r.language = sqlc.arg('language')::text AND r.builder_version = 5
   WHERE cai.owner_id = sqlc.arg('owner')
),
read_pieces AS MATERIALIZED (
  SELECT (sqlc.arg('piece_books')::uuid[])[i]::uuid AS book_id,
         (sqlc.arg('piece_units')::text[])[i]::text AS unit_id,
         (sqlc.arg('piece_starts')::bigint[])[i]::bigint AS start_offset,
         (sqlc.arg('piece_ends')::bigint[])[i]::bigint AS end_offset
    FROM generate_subscripts(sqlc.arg('piece_books')::uuid[], 1) AS i
),
wanted AS MATERIALIZED (
  SELECT (sqlc.arg('lemmas')::text[])[i]::text AS canonical_lemma,
         (sqlc.arg('uposes')::text[])[i]::text AS upos,
         (sqlc.arg('discriminators')::text[])[i]::text AS lexical_discriminator
    FROM generate_subscripts(sqlc.arg('lemmas')::text[], 1) AS i
),
found AS MATERIALIZED (
  -- The given identities' tokens under their stored lemma.
  SELECT e.book_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal
    FROM wanted w
    CROSS JOIN eligible e
    JOIN corpus_tokens t ON t.owner_id = e.owner_id AND t.analysis_run_id = e.analysis_run_id
     AND t.canonical_lemma = w.canonical_lemma AND t.upos = w.upos
     AND t.lexical_discriminator = w.lexical_discriminator AND t.corpus_id = e.corpus_id
  UNION
  -- The tokens a learner correction reads under one of the given lemmas.
  SELECT e.book_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal
    FROM eligible e
    JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
     AND d.analysis_run_id = e.analysis_run_id AND d.corpus_id = e.corpus_id
     AND d.canonical_lemma = ANY(sqlc.arg('lemmas')::text[]) AND NOT d.excluded
    JOIN corpus_sentences s ON s.owner_id = d.owner_id AND s.analysis_run_id = d.analysis_run_id
     AND s.corpus_id = d.corpus_id AND s.unit_id = d.source_document_id
    JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
     AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
     AND t.start_offset = d.start_offset AND t.end_offset = d.end_offset
)
SELECT DISTINCT COALESCE(d.canonical_lemma, t.canonical_lemma)::text AS canonical_lemma,
       t.upos::text AS upos,
       CASE WHEN d.canonical_lemma IS NOT NULL AND d.canonical_lemma <> t.canonical_lemma
            THEN ''::text ELSE t.lexical_discriminator::text END AS lexical_discriminator,
       t.dependency::text AS dependency
  FROM found f
  JOIN eligible e ON e.book_id = f.book_id
  JOIN corpus_tokens t ON t.owner_id = e.owner_id AND t.corpus_id = f.corpus_id
   AND t.analysis_run_id = f.analysis_run_id AND t.sentence_ordinal = f.sentence_ordinal
   AND t.token_ordinal = f.token_ordinal
  JOIN corpus_sentences s ON s.owner_id = e.owner_id AND s.analysis_run_id = t.analysis_run_id
   AND s.corpus_id = t.corpus_id AND s.sentence_ordinal = t.sentence_ordinal
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
   AND d.analysis_run_id = t.analysis_run_id AND d.corpus_id = t.corpus_id
   AND d.source_document_id = s.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = e.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
       AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE EXISTS (SELECT 1 FROM read_pieces p
     WHERE p.book_id = e.book_id AND p.unit_id = s.unit_id
       AND s.start_offset >= p.start_offset AND s.end_offset <= p.end_offset)
   AND NOT COALESCE(d.excluded, false)
   AND NOT ((d.canonical_lemma IS NULL OR d.canonical_lemma = t.canonical_lemma)
     AND EXISTS (SELECT 1 FROM corpus_named_entities pe
       WHERE pe.owner_id = e.owner_id AND pe.analysis_run_id = t.analysis_run_id
         AND pe.corpus_id = t.corpus_id AND pe.sentence_ordinal = t.sentence_ordinal
         AND pe.type = 'person'
         AND pe.first_word_ordinal <= t.token_ordinal AND pe.last_word_ordinal >= t.token_ordinal))
   AND NOT EXISTS (SELECT 1 FROM source_material_unit_role_spans rs
     WHERE rs.owner_id = e.owner_id AND rs.source_material_id = e.source_material_id
       AND rs.snapshot_id = e.snapshot_id AND rs.unit_id = s.unit_id AND rs.role = 'speaker'
       AND rs.start_offset < t.end_offset AND rs.end_offset > t.start_offset)
   AND NOT EXISTS (SELECT 1 FROM study_screening_not_yet n
     WHERE n.owner_id = e.owner_id AND n.item_kind = 'word'
       AND n.language = sqlc.arg('language')::text
       AND n.canonical_lemma = COALESCE(d.canonical_lemma, t.canonical_lemma)
       AND n.upos = t.upos
       AND n.lexical_discriminator = CASE WHEN d.canonical_lemma IS NOT NULL AND d.canonical_lemma <> t.canonical_lemma
                                         THEN ''::text ELSE t.lexical_discriminator::text END);

-- name: ListStudyScreeningReviewLoad :many
-- The screened first reviews already scheduled on each Study day, and how many
-- of them have had that review, so a confirmed page keeps every day under
-- ScreeningFirstReviewsPerDay (ADR 0179 §7). A word is screened when its
-- Already-known event has source 'screening'; it has had its first review when
-- its review log has a row. The day is the Berlin date of the due time, which
-- Screening always sets to a Study-day start.
SELECT (p.due AT TIME ZONE 'Europe/Berlin')::date::text AS study_day,
       count(*)::bigint AS scheduled,
       count(*) FILTER (WHERE EXISTS (
           SELECT 1 FROM study_review_log l
            WHERE l.owner_id = p.owner_id AND l.progress_id = p.id
       ))::bigint AS reviewed
  FROM study_progress p
  JOIN study_already_known_event e ON e.owner_id = p.owner_id AND e.progress_id = p.id
 WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')
   AND e.source = 'screening'
 GROUP BY 1
 ORDER BY 1;

-- name: CountStudyScreenedWords :one
-- How many words the learner has answered Already known on a Screening page,
-- which the Study page's Screening link shows (ADR 0179 §1).
SELECT count(*)::bigint AS screened
  FROM study_already_known_event
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')
   AND source = 'screening';

-- name: InsertStudyScreeningMaterial :one
-- The superseded unpreparable placeholder a Screening Already-known answer
-- points the word's progress at (ADR 0179 §6). It is superseded at insert, so
-- it never takes the word's one current-material place, even when the word
-- already has prepared material (ADR 0136 cutover, migration 000081).
INSERT INTO study_material (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, state, omission_reason, superseded_at, created_at, updated_at)
VALUES (sqlc.arg('owner'), 'word', sqlc.arg('language'), sqlc.arg('canonical_lemma'), sqlc.arg('upos'), sqlc.arg('lexical_discriminator'),
        'unpreparable', 'screening', sqlc.arg('answered_at')::timestamptz, sqlc.arg('answered_at')::timestamptz, sqlc.arg('answered_at')::timestamptz)
RETURNING id;

-- name: InsertStudyScreeningProgress :one
-- The word's Study progress after a Screening Already-known answer: Mature at
-- once, with the lemma as its placeholder Learned meaning and the due time the
-- first-review spread chose (ADR 0179 §6-7). The caller passes the memory
-- domain.StudyAlreadyKnownMemory gives, with its due date replaced.
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, material_id,
                            introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, lapses,
                            remaining_steps, last_review, created_at, updated_at)
VALUES (sqlc.arg('owner'), 'word', sqlc.arg('language'), sqlc.arg('canonical_lemma'), sqlc.arg('upos'), sqlc.arg('lexical_discriminator'),
        sqlc.arg('material'), sqlc.arg('answered_at')::timestamptz, sqlc.arg('learned_meaning'),
        sqlc.arg('state'), sqlc.arg('due')::timestamptz, sqlc.arg('stability'), sqlc.arg('difficulty'), sqlc.arg('scheduled_days'),
        sqlc.arg('reps'), sqlc.arg('lapses'), sqlc.arg('remaining_steps'), sqlc.arg('last_review')::timestamptz,
        sqlc.arg('answered_at')::timestamptz, sqlc.arg('answered_at')::timestamptz)
RETURNING id;

-- name: InsertStudyScreeningNotYet :exec
-- Records the learner's Not yet answer for one word of a confirmed page
-- (ADR 0179 §9). It claims nothing: the row only keeps the word out of
-- Screening, and the word is introduced when a New-word batch reaches it. A
-- repeated answer keeps the first.
INSERT INTO study_screening_not_yet (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, answered_at)
VALUES (sqlc.arg('owner'), 'word', sqlc.arg('language'), sqlc.arg('canonical_lemma'), sqlc.arg('upos'), sqlc.arg('lexical_discriminator'), sqlc.arg('answered_at')::timestamptz)
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) DO NOTHING;

-- name: ListStudyScreeningLemmaOccurrences :many
-- Each given lemma's Personal analyzed-Book occurrences under every part of
-- speech, the denominator of the part-of-speech share (ADR 0181 §1). The Books
-- are ListStudyScreeningIdentities': in the study language, current analysis,
-- Browse counts ready. Every token counts, including parts of speech Screening
-- never offers and occurrences that are not Eligible occurrences; only an
-- excluded occurrence decision removes one, and a corrected token is read under
-- its decision's lemma, as the Screening identities read it.
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id
    FROM current_analysis_identity cai
   WHERE cai.owner_id = sqlc.arg('owner')
     AND EXISTS (SELECT 1 FROM books b
                  WHERE b.owner_id = cai.owner_id AND b.id = cai.book_id AND b.language_tag = sqlc.arg('language')::text)
     AND EXISTS (SELECT 1 FROM vocabulary_browse_count_readiness r
                  WHERE r.owner_id = cai.owner_id AND r.book_id = cai.book_id
                    AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
                    AND r.language = sqlc.arg('language')::text AND r.builder_version = 5)
)
SELECT COALESCE(d.canonical_lemma, t.canonical_lemma)::text AS canonical_lemma,
       count(*)::bigint AS occurrences
  FROM eligible e
  JOIN corpus_sentences s ON s.owner_id = e.owner_id AND s.analysis_run_id = e.analysis_run_id
   AND s.corpus_id = e.corpus_id
  JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
   AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
   AND d.analysis_run_id = t.analysis_run_id AND d.corpus_id = t.corpus_id
   AND d.source_document_id = s.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
   AND t.token_ordinal = (SELECT min(dw.token_ordinal) FROM corpus_tokens dw
     WHERE dw.owner_id = e.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
       AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset)
 WHERE NOT COALESCE(d.excluded, false)
   AND COALESCE(d.canonical_lemma, t.canonical_lemma) = ANY(sqlc.arg('lemmas')::text[])
 GROUP BY 1;

-- name: ListStudyScreeningLemmaOccurrencesAmong :many
-- ListStudyScreeningLemmaOccurrences for the few lemmas of one confirmed
-- Screening page (#3828). The tokens are found through the run-and-lemma index
-- from the given lemmas and the learner corrections naming them, so the read
-- costs those lemmas' occurrences and not the library's. The whole candidate
-- list keeps ListStudyScreeningLemmaOccurrences: its one scan of the library
-- stays fast for thousands of lemmas, where a cached generic plan of this
-- lookup does not.
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id
    FROM current_analysis_identity cai
   WHERE cai.owner_id = sqlc.arg('owner')
     AND EXISTS (SELECT 1 FROM books b
                  WHERE b.owner_id = cai.owner_id AND b.id = cai.book_id AND b.language_tag = sqlc.arg('language')::text)
     AND EXISTS (SELECT 1 FROM vocabulary_browse_count_readiness r
                  WHERE r.owner_id = cai.owner_id AND r.book_id = cai.book_id
                    AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
                    AND r.language = sqlc.arg('language')::text AND r.builder_version = 5)
),
found AS MATERIALIZED (
  -- The tokens stored under one of the given lemmas.
  SELECT e.book_id, t.analysis_run_id, t.sentence_ordinal, t.token_ordinal
    FROM eligible e
    JOIN corpus_tokens t ON t.owner_id = e.owner_id AND t.analysis_run_id = e.analysis_run_id
     AND t.canonical_lemma = ANY(sqlc.arg('lemmas')::text[]) AND t.corpus_id = e.corpus_id
  UNION
  -- The tokens a learner correction reads under one of the given lemmas.
  SELECT e.book_id, t.analysis_run_id, t.sentence_ordinal, t.token_ordinal
    FROM eligible e
    JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
     AND d.analysis_run_id = e.analysis_run_id AND d.corpus_id = e.corpus_id
     AND d.canonical_lemma = ANY(sqlc.arg('lemmas')::text[])
    JOIN corpus_sentences s ON s.owner_id = d.owner_id AND s.analysis_run_id = d.analysis_run_id
     AND s.corpus_id = d.corpus_id AND s.unit_id = d.source_document_id
    JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
     AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
     AND t.start_offset = d.start_offset AND t.end_offset = d.end_offset
)
SELECT COALESCE(d.canonical_lemma, t.canonical_lemma)::text AS canonical_lemma,
       count(*)::bigint AS occurrences
  FROM found f
  JOIN eligible e ON e.book_id = f.book_id
  JOIN corpus_tokens t ON t.analysis_run_id = f.analysis_run_id AND t.sentence_ordinal = f.sentence_ordinal
   AND t.token_ordinal = f.token_ordinal
  JOIN corpus_sentences s ON s.analysis_run_id = t.analysis_run_id AND s.sentence_ordinal = t.sentence_ordinal
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
   AND d.analysis_run_id = t.analysis_run_id AND d.corpus_id = t.corpus_id
   AND d.source_document_id = s.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
   AND t.token_ordinal = (SELECT min(dw.token_ordinal) FROM corpus_tokens dw
     WHERE dw.owner_id = e.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
       AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset)
 WHERE NOT COALESCE(d.excluded, false)
   AND COALESCE(d.canonical_lemma, t.canonical_lemma) = ANY(sqlc.arg('lemmas')::text[])
 GROUP BY 1;
