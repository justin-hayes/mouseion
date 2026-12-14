-- Screening (ADR 0179): the words a Screening page may offer.

-- name: ListStudyScreeningIdentities :many
-- The effective vocabulary identities with at least one occurrence in Read
-- text, so Screening offers only words the learner has met (ADR 0179 §3,
-- ADR 0159). A sentence is Read text when it lies inside one of the given
-- pieces: each Book's counting Read spans merged per unit
-- (domain.StudyReadPieces, the per-sentence test of domain.StudyReadTextOf),
-- as parallel arrays of a Book id, a unit and the half-open offsets in it.
--
-- With only_identities false it reads every token of those sentences: the
-- whole candidate list behind a page. With only_identities true it reads only
-- the given identities' tokens, found through the run-and-lemma index and the
-- learner corrections naming their lemmas, so confirming a page costs that
-- page's words and not the learner's Read text (#3828); the caller keeps the
-- identities it asked for, since a token found under its stored lemma may be
-- read under its correction's.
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
     AND r.language = sqlc.arg('language')::text AND r.builder_version = 7
   WHERE cai.owner_id = sqlc.arg('owner')
),
read_units AS MATERIALIZED (
  -- Each unit's pieces as one multirange, so a sentence is tested by a binary
  -- search rather than against every piece of its unit (#3829). The pieces are
  -- merged, so a sentence lies inside the multirange exactly when it lies
  -- inside one piece; an empty sentence at s lies inside a piece [a, b] when
  -- a <= s <= b, which the multirange tests at s or s - 1.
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
read_tokens AS (
  -- Every token of the Read text sentences: only the read units' sentences
  -- are visited, and only the Read text ones have their tokens read, rather
  -- than every token of the library (#3829).
  SELECT e.owner_id, e.book_id, e.source_material_id, e.snapshot_id,
         s.unit_id, s.start_offset AS sentence_start, s.end_offset AS sentence_end,
         t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal, t.start_offset, t.end_offset,
         t.canonical_lemma, t.upos, t.lexical_discriminator, t.dependency
    FROM eligible e
    JOIN read_units u ON u.book_id = e.book_id
    JOIN corpus_sentences s ON s.owner_id = e.owner_id AND s.analysis_run_id = e.analysis_run_id
     AND s.corpus_id = e.corpus_id AND s.unit_id = u.unit_id
     AND CASE WHEN s.start_offset < s.end_offset THEN u.read @> int8range(s.start_offset, s.end_offset)
                 ELSE u.read @> s.start_offset OR u.read @> s.start_offset - 1 END
    JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
     AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
   WHERE NOT sqlc.arg('only_identities')::boolean
  UNION ALL
  -- The given identities' tokens under their stored lemma.
  SELECT e.owner_id, e.book_id, e.source_material_id, e.snapshot_id,
         s.unit_id, s.start_offset AS sentence_start, s.end_offset AS sentence_end,
         t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal, t.start_offset, t.end_offset,
         t.canonical_lemma, t.upos, t.lexical_discriminator, t.dependency
    FROM wanted w
    CROSS JOIN eligible e
    JOIN corpus_tokens t ON t.owner_id = e.owner_id AND t.analysis_run_id = e.analysis_run_id
     AND t.canonical_lemma = w.canonical_lemma AND t.upos = w.upos
     AND t.lexical_discriminator = w.lexical_discriminator AND t.corpus_id = e.corpus_id
    JOIN corpus_sentences s ON s.analysis_run_id = t.analysis_run_id AND s.sentence_ordinal = t.sentence_ordinal
   WHERE sqlc.arg('only_identities')::boolean
  UNION ALL
  -- The tokens a learner correction reads under one of their lemmas.
  SELECT e.owner_id, e.book_id, e.source_material_id, e.snapshot_id,
         s.unit_id, s.start_offset AS sentence_start, s.end_offset AS sentence_end,
         t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal, t.start_offset, t.end_offset,
         t.canonical_lemma, t.upos, t.lexical_discriminator, t.dependency
    FROM eligible e
    JOIN occurrence_lemma_corrections c ON c.owner_id = e.owner_id AND c.book_id = e.book_id
     AND c.analysis_run_id = e.analysis_run_id AND c.corpus_id = e.corpus_id
     AND c.canonical_lemma = ANY(sqlc.arg('lemmas')::text[])
    JOIN corpus_sentences s ON s.owner_id = c.owner_id AND s.analysis_run_id = c.analysis_run_id
     AND s.corpus_id = c.corpus_id AND s.unit_id = c.source_document_id
    JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
     AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
     AND t.start_offset = c.start_offset AND t.end_offset = c.end_offset
   WHERE sqlc.arg('only_identities')::boolean
),
met AS MATERIALIZED (
  SELECT DISTINCT COALESCE(d.canonical_lemma, t.canonical_lemma)::text AS canonical_lemma,
         t.upos::text AS upos,
         CASE WHEN d.canonical_lemma IS NOT NULL AND d.canonical_lemma <> t.canonical_lemma
              THEN ''::text ELSE t.lexical_discriminator::text END AS lexical_discriminator,
         t.dependency::text AS dependency
    FROM read_tokens t
    JOIN read_units u ON u.book_id = t.book_id AND u.unit_id = t.unit_id
     AND CASE WHEN t.sentence_start < t.sentence_end THEN u.read @> int8range(t.sentence_start, t.sentence_end)
                 ELSE u.read @> t.sentence_start OR u.read @> t.sentence_start - 1 END
    LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = t.owner_id AND d.book_id = t.book_id
     AND d.analysis_run_id = t.analysis_run_id AND d.corpus_id = t.corpus_id
     AND d.source_document_id = t.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
     AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
       WHERE dw.owner_id = t.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
         AND dw.sentence_ordinal = t.sentence_ordinal
         AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
         AND dw.token_ordinal < t.token_ordinal)
   WHERE NOT COALESCE(d.excluded, false)
     AND NOT ((d.canonical_lemma IS NULL OR d.canonical_lemma = t.canonical_lemma)
       AND EXISTS (SELECT 1 FROM corpus_named_entities pe
         WHERE pe.owner_id = t.owner_id AND pe.analysis_run_id = t.analysis_run_id
           AND pe.corpus_id = t.corpus_id AND pe.sentence_ordinal = t.sentence_ordinal
           AND pe.type = 'person'
           AND pe.first_word_ordinal <= t.token_ordinal AND pe.last_word_ordinal >= t.token_ordinal))
     AND NOT EXISTS (SELECT 1 FROM source_material_unit_role_spans rs
       WHERE rs.owner_id = t.owner_id AND rs.source_material_id = t.source_material_id
         AND rs.snapshot_id = t.snapshot_id AND rs.unit_id = t.unit_id AND rs.role = 'speaker'
         AND rs.start_offset < t.end_offset AND rs.end_offset > t.start_offset)
)
-- A Not yet answer is checked once per distinct identity, by its key.
SELECT m.canonical_lemma, m.upos, m.lexical_discriminator, m.dependency
  FROM met m
 WHERE NOT EXISTS (SELECT 1 FROM study_screening_not_yet n
   WHERE n.owner_id = sqlc.arg('owner') AND n.item_kind = 'word'
     AND n.language = sqlc.arg('language')::text
     AND n.canonical_lemma = m.canonical_lemma AND n.upos = m.upos
     AND n.lexical_discriminator = m.lexical_discriminator);

-- name: ListStudyScreeningReviewLoad :many
-- The screened first reviews already scheduled on each Study day, and how many
-- of them have had that review, so a confirmed page and a pre-screened entry
-- keep every day under ScreeningFirstReviewsPerDay together (ADR 0179 §7,
-- ADR 0190 §6). A word is screened when its Already-known event has source
-- 'screening' or 'priming'; it has had its first review when its review log has
-- a row. The day is the Berlin date of the due time, which both writers always
-- set to a Study-day start.
SELECT (p.due AT TIME ZONE 'Europe/Berlin')::date::text AS study_day,
       count(*)::bigint AS scheduled,
       count(*) FILTER (WHERE EXISTS (
           SELECT 1 FROM study_review_log l
            WHERE l.owner_id = p.owner_id AND l.progress_id = p.id
       ))::bigint AS reviewed
  FROM study_progress p
  JOIN study_already_known_event e ON e.owner_id = p.owner_id AND e.progress_id = p.id
 WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')
   AND e.source IN ('screening', 'priming')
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
--
-- With lookup false it counts in one scan of the library, which stays fast for
-- a whole candidate list's thousands of lemmas. With lookup true it finds the
-- tokens through the run-and-lemma index from the lemmas and the learner
-- corrections naming them, so one page's few lemmas cost their occurrences and
-- not the library's (#3828).
--
-- The counted tokens keep their lemmas through a joined set, not "= ANY" of
-- the array: once a prepared statement runs on a generic plan, ANY of a
-- parameter compares each token with every lemma in turn, which took 3.7 s
-- instead of 0.1 s for 3,456 lemmas over a 293,000-token library (#3829).
WITH eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id
    FROM current_analysis_identity cai
   WHERE cai.owner_id = sqlc.arg('owner')
     AND EXISTS (SELECT 1 FROM books b
                  WHERE b.owner_id = cai.owner_id AND b.id = cai.book_id AND b.language_tag = sqlc.arg('language')::text)
     AND EXISTS (SELECT 1 FROM vocabulary_browse_count_readiness r
                  WHERE r.owner_id = cai.owner_id AND r.book_id = cai.book_id
                    AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
                    AND r.language = sqlc.arg('language')::text AND r.builder_version = 7)
),
counted AS (
  -- Every token of the library.
  SELECT e.owner_id, e.book_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.start_offset, t.end_offset
    FROM eligible e
    JOIN corpus_tokens t ON t.owner_id = e.owner_id AND t.analysis_run_id = e.analysis_run_id
     AND t.corpus_id = e.corpus_id
   WHERE NOT sqlc.arg('lookup')::boolean
  UNION ALL
  -- The tokens stored under one of the lemmas.
  SELECT e.owner_id, e.book_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.start_offset, t.end_offset
    FROM eligible e
    JOIN corpus_tokens t ON t.owner_id = e.owner_id AND t.analysis_run_id = e.analysis_run_id
     AND t.canonical_lemma = ANY(sqlc.arg('lemmas')::text[]) AND t.corpus_id = e.corpus_id
   WHERE sqlc.arg('lookup')::boolean
  UNION ALL
  -- The other tokens a learner correction reads under one of the lemmas.
  SELECT e.owner_id, e.book_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.start_offset, t.end_offset
    FROM eligible e
    JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
     AND d.analysis_run_id = e.analysis_run_id AND d.corpus_id = e.corpus_id
     AND d.canonical_lemma = ANY(sqlc.arg('lemmas')::text[])
    JOIN corpus_sentences s ON s.owner_id = d.owner_id AND s.analysis_run_id = d.analysis_run_id
     AND s.corpus_id = d.corpus_id AND s.unit_id = d.source_document_id
    JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
     AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
     AND t.start_offset = d.start_offset AND t.end_offset = d.end_offset
   WHERE sqlc.arg('lookup')::boolean
     AND t.canonical_lemma <> ALL(sqlc.arg('lemmas')::text[])
),
wanted AS MATERIALIZED (
  SELECT DISTINCT lemma FROM unnest(sqlc.arg('lemmas')::text[]) AS lemmas(lemma)
)
SELECT COALESCE(d.canonical_lemma, t.canonical_lemma)::text AS canonical_lemma,
       count(*)::bigint AS occurrences
  FROM counted t
  JOIN corpus_sentences s ON s.analysis_run_id = t.analysis_run_id AND s.sentence_ordinal = t.sentence_ordinal
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = t.owner_id AND d.book_id = t.book_id
   AND d.analysis_run_id = t.analysis_run_id AND d.corpus_id = t.corpus_id
   AND d.source_document_id = s.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
   AND t.token_ordinal = (SELECT min(dw.token_ordinal) FROM corpus_tokens dw
     WHERE dw.owner_id = t.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
       AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset)
  JOIN wanted w ON w.lemma = COALESCE(d.canonical_lemma, t.canonical_lemma)
 WHERE NOT COALESCE(d.excluded, false)
 GROUP BY 1;
