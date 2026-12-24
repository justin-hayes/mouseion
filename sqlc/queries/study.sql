-- Study (ADR 0134, spec #2691): the stream of new-word candidates and the
-- Study material prepared for them.

-- name: ListStudyCandidates :many
-- Effective vocabulary identities of the owner's currently analyzed Books in
-- the study language, whatever their reading-state bucket (Read Books included,
-- ADR 0136 §2), with their occurrences across those Books. The counts are the
-- Browse count projection, which already applies confirmed Lemma corrections and
-- Occurrence exclusions.
-- A Book whose projection is not ready contributes nothing yet.
-- Known and Reserved vocabulary are deliberately not consulted (ADR 0134 §3).
-- The builder version is the one Browse reads. The rows come in identity order
-- as the count index yields them, which the stream's stable sort of a library's
-- candidates depends on to stay fast (#3829).
WITH eligible AS MATERIALIZED (
  -- The few Books that contribute: resolved once, so the count rows are not
  -- checked against each of them one by one.
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id
    FROM current_analysis_identity cai
    JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
     AND b.language_tag = sqlc.arg('language')::text
    JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
     AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
     AND r.language = sqlc.arg('language')::text AND r.builder_version = 8
   WHERE cai.owner_id = sqlc.arg('owner')
)
SELECT c.canonical_lemma::text AS canonical_lemma,
       c.upos::text AS upos,
       c.lexical_discriminator::text AS lexical_discriminator,
       sum(c.occurrence_count)::bigint AS occurrences
  FROM eligible e
  JOIN vocabulary_browse_counts c ON c.owner_id = e.owner_id AND c.book_id = e.book_id
   AND c.analysis_run_id = e.analysis_run_id AND c.corpus_id = e.corpus_id
 WHERE c.owner_id = sqlc.arg('owner') AND c.language = sqlc.arg('language')::text
 GROUP BY c.canonical_lemma, c.upos, c.lexical_discriminator;

-- name: ListStudyCandidatesAmong :many
-- ListStudyCandidates for the given lemmas only: their rows alone are read (the
-- identity index finds them), so a batch is ordered from the few words whose
-- material is ready without aggregating the library. The caller keeps the
-- identities it asked for, since a part of speech or discriminator it did not
-- ask for may come back with its lemma. It is its own query, not a switch on
-- ListStudyCandidates: as "NOT only_lemmas OR lemma = ANY(lemmas)" a generic
-- plan tested each count row of the library against every lemma in turn, 1 s
-- instead of 25 ms for Screening's 3,924 words (#3829).
-- The ready Books are a materialized CTE so the plan of the analysis view is
-- made apart from the count read's, which keeps planning a batch cheap.
WITH ready AS MATERIALIZED (
  SELECT cai.book_id, cai.analysis_run_id, cai.corpus_id
    FROM current_analysis_identity cai
   WHERE cai.owner_id = sqlc.arg('owner')
     AND (cai.book_id, cai.analysis_run_id, cai.corpus_id) IN (
       SELECT r.book_id, r.analysis_run_id, r.corpus_id
         FROM vocabulary_browse_count_readiness r
         JOIN books b ON b.owner_id = r.owner_id AND b.id = r.book_id AND b.language_tag = sqlc.arg('language')::text
        WHERE r.owner_id = sqlc.arg('owner') AND r.language = sqlc.arg('language')::text AND r.builder_version = 8)
)
SELECT c.canonical_lemma::text AS canonical_lemma, c.upos::text AS upos,
       c.lexical_discriminator::text AS lexical_discriminator, sum(c.occurrence_count)::bigint AS occurrences
  FROM ready
  JOIN vocabulary_browse_counts c ON c.owner_id = sqlc.arg('owner') AND c.book_id = ready.book_id
   AND c.analysis_run_id = ready.analysis_run_id AND c.corpus_id = ready.corpus_id
   AND c.language = sqlc.arg('language')::text AND c.canonical_lemma = ANY(sqlc.arg('lemmas')::text[])
 GROUP BY c.canonical_lemma, c.upos, c.lexical_discriminator;

-- name: ListStudyFrequencyForms :many
-- The distinct Corpus surface forms of the given effective vocabulary
-- identities, so the Study frequency floor can sum each form with the lemma
-- (ADR 0160). The eligibility is ListStudyCandidates': a Book in the study
-- language, its current analysis, and Browse counts ready at the builder
-- version this file reads. Only vocabulary evidence counts: a token on
-- a speaker label, one inside a person entity without a learner correction
-- naming it, and a separable verb particle contribute no surface, as the
-- candidate projection excludes them. A shared span's occurrence decision
-- applies to its first word only (ADR 0150), and an excluded occurrence
-- contributes nothing. A corrected token is read under its decision's lemma;
-- every other token under its stored lemma.
WITH RECURSIVE eligible AS MATERIALIZED (
  SELECT cai.owner_id, cai.book_id, cai.analysis_run_id, cai.corpus_id,
         cai.source_material_id, cai.snapshot_id
    FROM current_analysis_identity cai
    JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
     AND b.language_tag = sqlc.arg('language')::text
    JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
     AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
     AND r.language = sqlc.arg('language')::text AND r.builder_version = 8
   WHERE cai.owner_id = sqlc.arg('owner')
),
wanted AS MATERIALIZED (
  -- unnest walks each array once; subscripting a text array finds each
  -- element from the start, which cost 31 ms for 3,532 words (#3829).
  SELECT w.canonical_lemma::text AS canonical_lemma, w.upos::text AS upos,
         w.lexical_discriminator::text AS lexical_discriminator
    FROM ROWS FROM (unnest(sqlc.arg('lemmas')::text[]), unnest(sqlc.arg('uposes')::text[]), unnest(sqlc.arg('discriminators')::text[]))
         AS w(canonical_lemma, upos, lexical_discriminator)
),
walk AS (
  -- Each Book's distinct (surface, dependency) pairs of a word, found by
  -- stepping through the run-and-lemma token index from one pair to the next (a
  -- skip scan), so the read costs the word's distinct forms and not every
  -- occurrence of a common lemma.
  (SELECT e.book_id, e.analysis_run_id, e.corpus_id, w.canonical_lemma, w.upos, w.lexical_discriminator,
          first.surface, first.dependency
     FROM wanted w
     CROSS JOIN eligible e
     CROSS JOIN LATERAL (
       SELECT t.surface, t.dependency::text AS dependency
         FROM corpus_tokens t
        WHERE t.owner_id = e.owner_id AND t.analysis_run_id = e.analysis_run_id
          AND t.canonical_lemma = w.canonical_lemma AND t.upos = w.upos
          AND t.lexical_discriminator = w.lexical_discriminator
          AND t.corpus_id = e.corpus_id AND t.language = sqlc.arg('language')::text
        ORDER BY t.surface, t.dependency
        LIMIT 1
     ) first)
  UNION ALL
  SELECT k.book_id, k.analysis_run_id, k.corpus_id, k.canonical_lemma, k.upos, k.lexical_discriminator,
         n.surface, n.dependency
    FROM walk k
    CROSS JOIN LATERAL (
      SELECT t.surface, t.dependency::text AS dependency
        FROM corpus_tokens t
       WHERE t.owner_id = sqlc.arg('owner')::uuid AND t.analysis_run_id = k.analysis_run_id
         AND t.canonical_lemma = k.canonical_lemma AND t.upos = k.upos
         AND t.lexical_discriminator = k.lexical_discriminator
         AND t.corpus_id = k.corpus_id AND t.language = sqlc.arg('language')::text
         AND (t.surface, t.dependency) > (k.surface, k.dependency)
       ORDER BY t.surface, t.dependency
       LIMIT 1
    ) n
),
walked_forms AS MATERIALIZED (
  -- Each distinct form, with the Books the walk found it in.
  SELECT f.canonical_lemma, f.upos, f.lexical_discriminator, f.surface, f.dependency,
         array_agg(f.book_id) AS books
    FROM walk f
   GROUP BY f.canonical_lemma, f.upos, f.lexical_discriminator, f.surface, f.dependency
),
raw_forms AS (
  -- A form counts once one token in any eligible Book is vocabulary evidence,
  -- so each distinct form is checked once, not once per Book it occurs in, and
  -- only in the Books the walk found it in (#3829). Each Book's check starts
  -- from the form's tokens in that Book's run, as when the check was made per
  -- Book; the lateral LIMITs keep both levels probes that stop at the first
  -- token found. Flattened, the planner may instead read every token of every
  -- Book, or every sentence of a Book for each form.
  SELECT f.canonical_lemma, f.upos, f.lexical_discriminator, f.surface, f.dependency
    FROM walked_forms f
   CROSS JOIN LATERAL (
     SELECT 1
       FROM eligible e
      CROSS JOIN LATERAL (
        SELECT 1
          FROM corpus_tokens tokens
          JOIN corpus_sentences s ON s.owner_id = e.owner_id AND s.analysis_run_id = tokens.analysis_run_id
           AND s.corpus_id = tokens.corpus_id AND s.sentence_ordinal = tokens.sentence_ordinal
          LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = e.owner_id AND d.book_id = e.book_id
           AND d.analysis_run_id = tokens.analysis_run_id AND d.corpus_id = tokens.corpus_id
           AND d.source_document_id = s.unit_id AND d.start_offset = tokens.start_offset AND d.end_offset = tokens.end_offset
           AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
             WHERE dw.owner_id = e.owner_id AND dw.analysis_run_id = tokens.analysis_run_id AND dw.corpus_id = tokens.corpus_id
               AND dw.sentence_ordinal = tokens.sentence_ordinal
               AND dw.start_offset = tokens.start_offset AND dw.end_offset = tokens.end_offset
               AND dw.token_ordinal < tokens.token_ordinal)
         WHERE tokens.owner_id = e.owner_id AND tokens.analysis_run_id = e.analysis_run_id
           AND tokens.corpus_id = e.corpus_id AND tokens.language = sqlc.arg('language')::text
           AND tokens.canonical_lemma = f.canonical_lemma AND tokens.upos = f.upos
           AND tokens.lexical_discriminator = f.lexical_discriminator
           AND tokens.surface = f.surface AND tokens.dependency = f.dependency
           AND NOT COALESCE(d.excluded, false)
           AND (d.canonical_lemma IS NULL OR d.canonical_lemma = f.canonical_lemma)
           AND NOT EXISTS (SELECT 1 FROM corpus_named_entities pe
             WHERE pe.owner_id = e.owner_id AND pe.analysis_run_id = tokens.analysis_run_id
               AND pe.corpus_id = tokens.corpus_id AND pe.sentence_ordinal = tokens.sentence_ordinal
               AND pe.type = 'person'
               AND pe.first_word_ordinal <= tokens.token_ordinal AND pe.last_word_ordinal >= tokens.token_ordinal)
           AND NOT EXISTS (SELECT 1 FROM source_material_unit_role_spans rs
             WHERE rs.owner_id = e.owner_id AND rs.source_material_id = e.source_material_id
               AND rs.snapshot_id = e.snapshot_id AND rs.unit_id = s.unit_id AND rs.role = 'speaker'
               AND rs.start_offset < tokens.end_offset AND rs.end_offset > tokens.start_offset)
         LIMIT 1
      ) book_evidence
      WHERE e.book_id = ANY(f.books)
      LIMIT 1
   ) evidence
),
corrections AS MATERIALIZED (
  -- The learner's lemma corrections naming a wanted word in an eligible Book,
  -- read first: they are few, and starting from them keeps the read of the
  -- corrected tokens from visiting every sentence of a Book for every word
  -- when the planner misjudges how many words were asked for (#3829).
  SELECT w.canonical_lemma, w.upos, w.lexical_discriminator, d.analysis_run_id, d.corpus_id,
         d.source_document_id, d.start_offset, d.end_offset, e.owner_id, e.source_material_id, e.snapshot_id
    FROM occurrence_lemma_corrections d
    JOIN eligible e ON e.owner_id = d.owner_id AND e.book_id = d.book_id
     AND e.analysis_run_id = d.analysis_run_id AND e.corpus_id = d.corpus_id
    JOIN wanted w ON w.canonical_lemma = d.canonical_lemma
   WHERE d.owner_id = sqlc.arg('owner')::uuid AND NOT d.excluded
),
corrected_forms AS (
  SELECT c.canonical_lemma, c.upos, c.lexical_discriminator, t.surface, t.dependency::text AS dependency
    FROM corrections c
    JOIN corpus_sentences s ON s.owner_id = c.owner_id AND s.analysis_run_id = c.analysis_run_id
     AND s.corpus_id = c.corpus_id AND s.unit_id = c.source_document_id
    JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
     AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
     AND t.start_offset = c.start_offset AND t.end_offset = c.end_offset
     AND t.upos = c.upos AND t.lexical_discriminator = c.lexical_discriminator
   WHERE NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = t.owner_id AND dw.analysis_run_id = t.analysis_run_id AND dw.corpus_id = t.corpus_id
       AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
     AND NOT (
       t.canonical_lemma = c.canonical_lemma
       AND EXISTS (SELECT 1 FROM corpus_named_entities pe
         WHERE pe.owner_id = c.owner_id AND pe.analysis_run_id = t.analysis_run_id
           AND pe.corpus_id = t.corpus_id AND pe.sentence_ordinal = t.sentence_ordinal
           AND pe.type = 'person'
           AND pe.first_word_ordinal <= t.token_ordinal AND pe.last_word_ordinal >= t.token_ordinal))
     AND NOT EXISTS (SELECT 1 FROM source_material_unit_role_spans rs
       WHERE rs.owner_id = c.owner_id AND rs.source_material_id = c.source_material_id
         AND rs.snapshot_id = c.snapshot_id AND rs.unit_id = s.unit_id AND rs.role = 'speaker'
         AND rs.start_offset < t.end_offset AND rs.end_offset > t.start_offset)
)
SELECT DISTINCT canonical_lemma, upos, lexical_discriminator, surface, dependency
  FROM (SELECT * FROM raw_forms UNION ALL SELECT * FROM corrected_forms) forms
 ORDER BY canonical_lemma, upos, lexical_discriminator, surface;

-- name: ListCurrentStudyMaterial :many
-- Every word's current material. An in-flight refresh (refresh_of_id is set)
-- is not current yet: the earlier material stays in use until completion
-- clears the reference (ADR 0154), so every reader that assumes one record per
-- word keeps seeing exactly one.
SELECT id::text AS id, item_kind, language, canonical_lemma, upos, lexical_discriminator, state, omission_reason,
       COALESCE(book_id::text, '')::text AS book_id,
       COALESCE(analysis_run_id::text, '')::text AS analysis_run_id,
       COALESCE(corpus_id::text, '')::text AS corpus_id,
       COALESCE(sentence_ordinal, 0)::bigint AS sentence_ordinal,
       COALESCE(token_ordinal, 0)::bigint AS token_ordinal,
       sentence, target_word, gloss, sentence_translation, sentence_translation_targets, evidence_fingerprint,
       COALESCE(reading_evidence_fingerprint, '')::text AS reading_evidence_fingerprint,
       cited_sense_ids, cited_entry_ids, dictionary_pin, passage_context, passage_citation, passage_translation_pin,
       omission_dictionary_pin, matched_token_ordinals, COALESCE(refresh_of_id::text, '')::text AS refresh_of_id,
       created_at, updated_at
  FROM study_material
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language') AND superseded_at IS NULL
   AND refresh_of_id IS NULL
 ORDER BY canonical_lemma, upos, lexical_discriminator;

-- name: ListStudyWaitingMaterial :many
-- The pending Study material in the language that recorded a reading-evidence
-- attempt, with its identity and the evidence it saw. The evidence page counts
-- the words still waiting on the current evidence (spec #3349). Only pending
-- material that recorded an attempt can wait, so ready, untried and in-flight
-- refresh material is not read.
SELECT item_kind, language, canonical_lemma, upos, lexical_discriminator,
       reading_evidence_fingerprint::text AS reading_evidence_fingerprint
  FROM study_material
 WHERE owner_id = sqlc.arg('owner')::uuid AND language = sqlc.arg('language')::text
   AND state = 'pending' AND superseded_at IS NULL AND refresh_of_id IS NULL
   AND reading_evidence_fingerprint IS NOT NULL AND reading_evidence_fingerprint <> ''
 ORDER BY canonical_lemma, upos, lexical_discriminator;

-- name: GetStudyMaterial :one
SELECT id::text AS id, item_kind, language, canonical_lemma, upos, lexical_discriminator, state, omission_reason,
       COALESCE(book_id::text, '')::text AS book_id,
       COALESCE(analysis_run_id::text, '')::text AS analysis_run_id,
       COALESCE(corpus_id::text, '')::text AS corpus_id,
       COALESCE(sentence_ordinal, 0)::bigint AS sentence_ordinal,
       COALESCE(token_ordinal, 0)::bigint AS token_ordinal,
       sentence, target_word, gloss, sentence_translation, sentence_translation_targets, evidence_fingerprint,
       COALESCE(reading_evidence_fingerprint, '')::text AS reading_evidence_fingerprint,
       cited_sense_ids, cited_entry_ids, dictionary_pin, passage_context, passage_citation, passage_translation_pin,
       omission_dictionary_pin, matched_token_ordinals, COALESCE(refresh_of_id::text, '')::text AS refresh_of_id,
       created_at, updated_at
  FROM study_material
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id');

-- name: CountCurrentStudyMaterial :many
SELECT state, count(*)::bigint AS total
  FROM study_material
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language') AND superseded_at IS NULL
   AND refresh_of_id IS NULL
 GROUP BY state;

-- name: ReserveStudyMaterial :one
-- Starts a Study item's material as pending. A word that already has current
-- material returns no row.
INSERT INTO study_material (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, state)
VALUES (sqlc.arg('owner'), sqlc.arg('item_kind'), sqlc.arg('language'), sqlc.arg('canonical_lemma'), sqlc.arg('upos'), sqlc.arg('lexical_discriminator'), 'pending')
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) WHERE superseded_at IS NULL AND refresh_of_id IS NULL DO NOTHING
RETURNING id::text AS id;

-- name: ReserveStudyRefresh :one
-- Starts a replacement for a word's current material: the pending record points
-- at the material it refreshes and carries the pinned occurrence it is prepared
-- from (ADR 0154). A second refresh of the same material returns no row. The
-- earlier material stays current until completion. A held word (an open
-- Wrong-word report or a discard, ADR 0146 §5) returns no row either: the hold
-- is checked here, not only in planning's earlier read of Study progress, so a
-- report made while planning runs starts no refresh (issue #3390).
INSERT INTO study_material (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, state,
                            refresh_of_id, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal)
SELECT sqlc.arg('owner')::uuid, sqlc.arg('item_kind')::text, sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text,
       sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text, 'pending', sqlc.arg('refresh_of')::uuid,
       sqlc.arg('book')::uuid, sqlc.arg('analysis_run')::uuid, sqlc.arg('corpus')::uuid,
       sqlc.arg('sentence_ordinal')::bigint, sqlc.arg('token_ordinal')::bigint
 WHERE NOT EXISTS (SELECT 1 FROM study_report w
                    WHERE w.owner_id = sqlc.arg('owner')::uuid AND w.item_kind = sqlc.arg('item_kind')::text
                      AND w.language = sqlc.arg('language')::text AND w.canonical_lemma = sqlc.arg('canonical_lemma')::text
                      AND w.upos = sqlc.arg('upos')::text AND w.lexical_discriminator = sqlc.arg('lexical_discriminator')::text
                      AND w.kind = 'wrong_word' AND w.ended_at IS NULL)
   AND NOT EXISTS (SELECT 1 FROM study_discard d
                    WHERE d.owner_id = sqlc.arg('owner')::uuid AND d.item_kind = sqlc.arg('item_kind')::text
                      AND d.language = sqlc.arg('language')::text AND d.canonical_lemma = sqlc.arg('canonical_lemma')::text
                      AND d.upos = sqlc.arg('upos')::text AND d.lexical_discriminator = sqlc.arg('lexical_discriminator')::text)
ON CONFLICT (owner_id, refresh_of_id) WHERE refresh_of_id IS NOT NULL DO NOTHING
RETURNING id::text AS id;

-- name: ListStudyRefreshes :many
-- The in-flight replacements of a word's Study material: pending or
-- unpreparable records that point at the material they refresh. A ready one is
-- waiting for completion; a completed one has cleared the reference and is the
-- word's current material.
SELECT id::text AS id, refresh_of_id::text AS refresh_of_id, state, evidence_fingerprint,
       omission_reason, omission_dictionary_pin
  FROM study_material
 WHERE owner_id = sqlc.arg('owner') AND language = sqlc.arg('language')
   AND refresh_of_id IS NOT NULL AND superseded_at IS NULL
 ORDER BY refresh_of_id, created_at;

-- name: DeleteStudyRefreshesOfMaterial :exec
-- An Unsuitable-context report retired the sentence the material was taken
-- from, so any refresh already preparing it is discarded: the learner judged
-- that context and it must not come back (ADR 0154 §8, ADR 0135 §3).
DELETE FROM study_material
 WHERE owner_id = sqlc.arg('owner') AND refresh_of_id = sqlc.arg('material')::uuid AND superseded_at IS NULL;

-- name: DeleteStudyRefresh :execrows
-- Discards an in-flight replacement that can never be used: its preparation
-- failed, or its sentence was retired. The earlier material stays current and a
-- later attempt for different evidence may start again.
DELETE FROM study_material
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id')
   AND refresh_of_id IS NOT NULL AND superseded_at IS NULL;

-- name: MarkStudyMaterialReady :execrows
UPDATE study_material
   SET state = 'ready', book_id = sqlc.arg('book'), analysis_run_id = sqlc.arg('analysis_run'),
       corpus_id = sqlc.arg('corpus'), sentence_ordinal = sqlc.arg('sentence_ordinal'),
       token_ordinal = sqlc.arg('token_ordinal'), sentence = sqlc.arg('sentence'),
       target_word = sqlc.arg('target_word'), gloss = sqlc.arg('gloss'),
       sentence_translation = sqlc.arg('sentence_translation'),
       sentence_translation_targets = sqlc.arg('sentence_translation_targets')::jsonb,
       cited_sense_ids = sqlc.arg('cited_sense_ids')::text[], cited_entry_ids = sqlc.arg('cited_entry_ids')::text[],
       dictionary_pin = sqlc.arg('dictionary_pin'), passage_context = sqlc.arg('passage_context'),
       passage_citation = sqlc.arg('passage_citation'), passage_translation_pin = sqlc.arg('passage_translation_pin'),
       matched_token_ordinals = sqlc.arg('matched_token_ordinals')::int[],
       updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND state = 'pending';

-- name: MarkStudyMaterialUnpreparable :execrows
UPDATE study_material
   SET state = 'unpreparable', omission_reason = sqlc.arg('reason'), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND state = 'pending';

-- name: MarkStudyMaterialNoDictionaryEntry :execrows
-- A source-evidence word the dictionary has no entry for, with the pin of the
-- dictionary that was asked (ADR 0138 §2).
UPDATE study_material
   SET state = 'unpreparable', omission_reason = 'no-dictionary-entry', omission_dictionary_pin = sqlc.arg('pin'), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND state = 'pending';

-- name: ReopenStudyMaterialNoDictionaryEntry :execrows
-- Makes a no-dictionary-entry omission pending again when the dictionary's pin
-- is not the one it was recorded against. An omission for any other reason, or
-- one made against the current pin, is left alone.
UPDATE study_material
   SET state = 'pending', omission_reason = '', omission_dictionary_pin = '', evidence_fingerprint = '', updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND state = 'unpreparable' AND superseded_at IS NULL
   AND omission_reason = 'no-dictionary-entry' AND omission_dictionary_pin <> sqlc.arg('pin');

-- name: SetStudyMaterialEvidence :execrows
-- Records the occurrences a preparation attempt saw, before it finds the
-- material unpreparable.
UPDATE study_material
   SET evidence_fingerprint = sqlc.arg('evidence'), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND state = 'pending';

-- name: SetStudyMaterialReadingEvidence :execrows
-- Records the reading evidence an attempt was made against when its only
-- passing sentences lay outside Read text, so planning skips the waiting item
-- while that evidence is unchanged (spec #3261, issue #3314, #3349).
UPDATE study_material
   SET reading_evidence_fingerprint = sqlc.arg('evidence'), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND state = 'pending';

-- name: RelocateStudyMaterial :execrows
-- An Analysis update re-published the word's introducing occurrence in a new
-- run: the material keeps its sentence, Gloss and translation and names the
-- occurrence where it now is.
UPDATE study_material
   SET analysis_run_id = sqlc.arg('analysis_run'), corpus_id = sqlc.arg('corpus'),
       sentence_ordinal = sqlc.arg('sentence_ordinal'), token_ordinal = sqlc.arg('token_ordinal'), updated_at = now()
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('id') AND state = 'ready' AND superseded_at IS NULL;

-- name: GetStudyOccurrenceLocator :one
-- Where an analyzed token sits in its Book's extracted unit: the locator an
-- Analysis update carries decisions across runs by.
SELECT s.unit_id::text AS unit_id, t.start_offset::bigint AS start_offset, t.end_offset::bigint AS end_offset
  FROM corpus_tokens t
  JOIN corpus_sentences s ON s.owner_id = t.owner_id AND s.analysis_run_id = t.analysis_run_id
   AND s.corpus_id = t.corpus_id AND s.sentence_ordinal = t.sentence_ordinal
 WHERE t.owner_id = sqlc.arg('owner') AND t.analysis_run_id = sqlc.arg('analysis_run') AND t.corpus_id = sqlc.arg('corpus')
   AND t.sentence_ordinal = sqlc.arg('sentence_ordinal') AND t.token_ordinal = sqlc.arg('token_ordinal');

-- name: GetStudyOccurrenceSentence :one
-- The sentence that holds a stored occurrence's token in the Book's current
-- analysis, found by the locator an Analysis update carries decisions across
-- runs by: the same unit and source span (ADR 0126). A token the current
-- analysis does not hold returns no row. The sentence decides whether Study
-- material needs a refresh (ADR 0154), so the current run and sentence text
-- come back with the occurrence.
WITH current_run AS MATERIALIZED (
  SELECT ca.owner_id, ca.analysis_run_id, ca.corpus_id
    FROM current_analysis_identity ca
   WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid
)
SELECT cr.analysis_run_id::text AS analysis_run_id,
       cr.corpus_id::text AS corpus_id,
       t.sentence_ordinal,
       t.token_ordinal,
       s.unit_id::text AS unit_id,
       t.start_offset::bigint AS start_offset,
       t.end_offset::bigint AS end_offset,
       s.sentence_text AS sentence_text
  FROM current_run cr
  JOIN corpus_sentences s ON s.owner_id = cr.owner_id AND s.analysis_run_id = cr.analysis_run_id
   AND s.corpus_id = cr.corpus_id
  JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
   AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
 WHERE sqlc.arg('unit_id')::text <> ''
   AND s.unit_id = sqlc.arg('unit_id')::text
   AND t.start_offset = sqlc.arg('start_offset')::bigint
   AND t.end_offset = sqlc.arg('end_offset')::bigint
 ORDER BY t.sentence_ordinal, t.token_ordinal
 LIMIT 1;

-- name: ListStudySourceTokens :many
-- The tokens of one Book's current analysis that a Study word's introducing
-- occurrence can be found as: the token itself when its run is still current,
-- and the token at the same unit and offsets when an Analysis update
-- re-published it in a new run. Each branch reads tokens by their primary key
-- through the Book's one current analysis, never the word's occurrences, so the
-- correction check costs the same for any word (#2705). Predicates on the
-- owner and language stay out of the token scans: they match an index that
-- holds every token of the owner. The eligibility is the concordance's: a
-- current analysis of a Book in the study language whose sentence's unit is in
-- the current snapshot. The effective lemma, Occurrence exclusion and part of
-- speech come back for Go to decide, as the listing's ranked stage does.
WITH current_run AS MATERIALIZED (
  SELECT ca.owner_id, ca.book_id, ca.analysis_run_id, ca.corpus_id, ca.source_material_id, ca.snapshot_id
    FROM current_analysis_identity ca
    JOIN books b ON b.owner_id = ca.owner_id AND b.id = ca.book_id
      AND b.language_tag = sqlc.arg('language')::text
   WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid
),
located AS MATERIALIZED (
  SELECT t.owner_id, t.language, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.upos, t.start_offset, t.end_offset, t.surface, t.raw_lemma
    FROM current_run cr
    JOIN corpus_tokens t ON t.analysis_run_id = cr.analysis_run_id
   WHERE cr.analysis_run_id = sqlc.arg('analysis_run')::uuid
     AND t.sentence_ordinal = sqlc.arg('sentence_ordinal')::bigint
     AND t.token_ordinal = sqlc.arg('token_ordinal')::bigint
  UNION ALL
  SELECT t.owner_id, t.language, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.upos, t.start_offset, t.end_offset, t.surface, t.raw_lemma
    FROM current_run cr
    JOIN corpus_sentences s ON s.analysis_run_id = cr.analysis_run_id
    JOIN corpus_tokens t ON t.analysis_run_id = s.analysis_run_id
      AND t.sentence_ordinal = s.sentence_ordinal
   WHERE sqlc.arg('unit_id')::text <> ''
     AND s.unit_id = sqlc.arg('unit_id')::text
     AND t.start_offset = sqlc.arg('start_offset')::bigint AND t.end_offset = sqlc.arg('end_offset')::bigint
)
SELECT l.analysis_run_id::text AS analysis_run_id,
       l.corpus_id::text AS corpus_id,
       l.sentence_ordinal,
       l.token_ordinal,
       l.canonical_lemma,
       l.upos,
       l.surface,
       l.raw_lemma,
       l.start_offset AS unit_start_offset,
       l.end_offset AS unit_end_offset,
       s.unit_id,
       s.sentence_text,
       s.citations AS sentence_citations,
       s.start_offset::bigint AS sentence_unit_start_offset,
       s.end_offset::bigint AS sentence_unit_end_offset,
       (u.start_offset + l.start_offset)::bigint AS book_start_offset,
       (u.start_offset + l.end_offset)::bigint AS book_end_offset,
       cr.book_id::text AS book_id,
       cr.source_material_id::text AS source_material_id,
       cr.snapshot_id::text AS snapshot_id,
       d.canonical_lemma AS decision_lemma,
       COALESCE(d.excluded, false)::boolean AS decision_excluded
  FROM located l
  JOIN current_run cr ON cr.owner_id = l.owner_id
    AND cr.analysis_run_id = l.analysis_run_id AND cr.corpus_id = l.corpus_id
  JOIN corpus_sentences s ON s.analysis_run_id = l.analysis_run_id
    AND s.sentence_ordinal = l.sentence_ordinal
    AND s.owner_id = l.owner_id AND s.corpus_id = l.corpus_id
  JOIN source_material_units u ON u.owner_id = cr.owner_id
    AND u.source_material_id = cr.source_material_id
    AND u.snapshot_id = cr.snapshot_id AND u.unit_id = s.unit_id
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = cr.owner_id
    AND d.book_id = cr.book_id AND d.corpus_id = l.corpus_id
    AND d.analysis_run_id = l.analysis_run_id AND d.source_document_id = s.unit_id
    AND d.start_offset = l.start_offset AND d.end_offset = l.end_offset
    -- A decision on a shared span applies to its first word only (ADR 0150).
    AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
      WHERE dw.analysis_run_id = l.analysis_run_id AND dw.sentence_ordinal = l.sentence_ordinal
        AND dw.owner_id = l.owner_id AND dw.corpus_id = l.corpus_id
        AND dw.start_offset = l.start_offset AND dw.end_offset = l.end_offset
        AND dw.token_ordinal < l.token_ordinal)
 WHERE l.language = sqlc.arg('language')::text;

-- name: ListStudyMaterialCurrentSentences :many
-- For each of the owner's current ready Study material records in the study
-- language, the token it was taken from in its own run, the same token in the
-- Book's current analysis (found by the locator an Analysis update carries
-- decisions by), the sentence holding it there, and the material's target
-- token's effective lemma, part of speech, dependency and exclusion. A token
-- the current analysis does not hold has no row. The current occurrence ref
-- resolves a shared span (a Multiword token's words, ADR 0150) to its first
-- token, as GetStudyOccurrenceSentence does, while the identity facts belong to
-- the material's target word at its source span rank. Planning reads it once to
-- decide every refresh (ADR 0154). The dependency is a persisted fact for Go to
-- judge eligibility (ADR 0180 §2).
SELECT DISTINCT ON (m.id) m.id::text AS material_id,
       m.book_id::text AS book_id,
       st.analysis_run_id::text AS source_analysis_run_id,
       st.corpus_id::text AS source_corpus_id,
       st.sentence_ordinal AS source_sentence_ordinal,
       st.token_ordinal AS source_token_ordinal,
       ss.unit_id AS source_unit_id,
       st.start_offset::bigint AS source_start_offset,
       st.end_offset::bigint AS source_end_offset,
       ca.analysis_run_id::text AS current_analysis_run_id,
       ca.corpus_id::text AS current_corpus_id,
       ct.sentence_ordinal AS current_sentence_ordinal,
       ct.token_ordinal AS current_token_ordinal,
       cs.unit_id AS current_unit_id,
       ct.start_offset::bigint AS current_start_offset,
       ct.end_offset::bigint AS current_end_offset,
       (csu.start_offset + ct.start_offset)::bigint AS current_book_start_offset,
       cs.sentence_text AS current_sentence_text,
       COALESCE(d.canonical_lemma, target.canonical_lemma) AS effective_lemma,
       target.upos AS upos,
       target.dependency AS dependency,
       COALESCE(d.excluded, false)::boolean AS excluded
  FROM study_material m
  JOIN corpus_tokens st ON st.owner_id = m.owner_id AND st.analysis_run_id = m.analysis_run_id
   AND st.corpus_id = m.corpus_id AND st.sentence_ordinal = m.sentence_ordinal AND st.token_ordinal = m.token_ordinal
  JOIN corpus_sentences ss ON ss.owner_id = st.owner_id AND ss.analysis_run_id = st.analysis_run_id
   AND ss.corpus_id = st.corpus_id AND ss.sentence_ordinal = st.sentence_ordinal
  JOIN current_analysis_identity ca ON ca.owner_id = m.owner_id AND ca.book_id = m.book_id
  -- Only the sentences that can hold the token (#3451). A token lies within
  -- its sentence's offsets: the analyzer gives a sentence the span from its
  -- first token to its last, and the Ancient Greek import rejects a token
  -- outside its sentence.
  JOIN corpus_sentences cs ON cs.owner_id = ca.owner_id AND cs.analysis_run_id = ca.analysis_run_id
   AND cs.corpus_id = ca.corpus_id AND cs.unit_id = ss.unit_id
   AND cs.start_offset <= st.start_offset AND cs.end_offset >= st.end_offset
  JOIN source_material_units csu ON csu.owner_id = ca.owner_id
   AND csu.source_material_id = ca.source_material_id AND csu.snapshot_id = ca.snapshot_id
   AND csu.unit_id = cs.unit_id
  JOIN corpus_tokens ct ON ct.owner_id = cs.owner_id AND ct.analysis_run_id = cs.analysis_run_id
   AND ct.corpus_id = cs.corpus_id AND ct.sentence_ordinal = cs.sentence_ordinal
   AND ct.start_offset = st.start_offset AND ct.end_offset = st.end_offset
  -- The material's target word of a shared span (a Multiword token's words,
  -- ADR 0150): the word at the source token's rank in the current span, or the
  -- last one when the span lost words. ct above resolves the occurrence ref to
  -- the span's first token; target supplies the identity facts. A shared span's
  -- first word is always at rank 0, so a decision on it still applies below.
  JOIN LATERAL (
    SELECT w.canonical_lemma, w.upos, w.dependency, w.token_ordinal
      FROM (SELECT it.canonical_lemma, it.upos, it.dependency, it.token_ordinal,
                   (row_number() OVER (ORDER BY it.token_ordinal) - 1) AS rank,
                   count(*) OVER () AS size
              FROM corpus_tokens it
             WHERE it.owner_id = ct.owner_id AND it.analysis_run_id = ct.analysis_run_id
               AND it.corpus_id = ct.corpus_id AND it.sentence_ordinal = ct.sentence_ordinal
               AND it.start_offset = ct.start_offset AND it.end_offset = ct.end_offset) w
     WHERE w.rank = LEAST((SELECT count(*) FROM corpus_tokens sw
                            WHERE sw.owner_id = st.owner_id AND sw.analysis_run_id = st.analysis_run_id
                              AND sw.corpus_id = st.corpus_id AND sw.sentence_ordinal = st.sentence_ordinal
                              AND sw.start_offset = st.start_offset AND sw.end_offset = st.end_offset
                              AND sw.token_ordinal < st.token_ordinal), w.size - 1)
  ) target ON true
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = m.owner_id
   AND d.book_id = m.book_id AND d.analysis_run_id = ca.analysis_run_id AND d.corpus_id = ca.corpus_id
   AND d.source_document_id = cs.unit_id AND d.start_offset = ct.start_offset AND d.end_offset = ct.end_offset
   -- A decision on a shared span applies to its first word only (ADR 0150).
   AND target.token_ordinal = ct.token_ordinal
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = ct.owner_id AND dw.analysis_run_id = ct.analysis_run_id AND dw.corpus_id = ct.corpus_id
       AND dw.sentence_ordinal = ct.sentence_ordinal AND dw.start_offset = ct.start_offset AND dw.end_offset = ct.end_offset
       AND dw.token_ordinal < ct.token_ordinal)
 WHERE m.owner_id = sqlc.arg('owner') AND m.language = sqlc.arg('language')::text
   AND m.superseded_at IS NULL AND m.state = 'ready' AND m.refresh_of_id IS NULL AND m.book_id IS NOT NULL
 ORDER BY m.id, ct.sentence_ordinal, ct.token_ordinal;
