-- Study Boosts (ADR 0141, spec #2842): the fixed, ranked lists of a Book's
-- Study items the learner asked to come first.

-- name: GetStudyBoostBookFacts :one
-- What a Boost of the Book is checked against: its language, whether it is in
-- My Books, and whether it has a current completed analysis whose word counts
-- are ready (the counts a Boost is ranked from).
SELECT b.language_state::text AS language_state,
       COALESCE(b.language_tag, '')::text AS language_tag,
       EXISTS (
         SELECT 1 FROM book_membership m
          WHERE m.owner_id = b.owner_id AND m.book_id = b.id AND m.state = 'active'
       )::boolean AS in_reading,
       EXISTS (
         SELECT 1 FROM current_analysis_identity cai
           JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
            AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
            AND r.language = b.language_tag AND r.builder_version = 5
          WHERE cai.owner_id = b.owner_id AND cai.book_id = b.id
       )::boolean AS analysed
  FROM books b
 WHERE b.owner_id = sqlc.arg('owner') AND b.id = sqlc.arg('book');

-- name: ListStudyBoostWordCounts :many
-- The Book's effective words with their occurrences in it: the Browse count
-- projection of its current analysis, which already applies confirmed Lemma
-- corrections and Occurrence exclusions. Nothing while its counts are not ready.
SELECT c.canonical_lemma::text AS canonical_lemma,
       c.upos::text AS upos,
       c.lexical_discriminator::text AS lexical_discriminator,
       sum(c.occurrence_count)::bigint AS occurrences
  FROM current_analysis_identity cai
  JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
   AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
   AND r.language = sqlc.arg('language')::text AND r.builder_version = 5
  JOIN vocabulary_browse_counts c ON c.owner_id = cai.owner_id AND c.book_id = cai.book_id
   AND c.analysis_run_id = cai.analysis_run_id AND c.corpus_id = cai.corpus_id
 WHERE cai.owner_id = sqlc.arg('owner') AND cai.book_id = sqlc.arg('book')
   AND c.language = sqlc.arg('language')::text
 GROUP BY c.canonical_lemma, c.upos, c.lexical_discriminator;

-- name: ListStudyBoostIdiomCounts :many
-- The Book's Idiom headwords with their candidate counts in it. Nothing while
-- the Book's Idiom counts are not ready for its current analysis, the builder
-- and the Idiom index version.
SELECT c.headword::text AS headword, sum(c.candidate_count)::bigint AS occurrences
  FROM current_analysis_identity cai
  JOIN idiom_candidate_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
   AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
   AND r.builder_version = sqlc.arg('builder_version')::int AND r.index_version = sqlc.arg('index_version')::text
  JOIN idiom_candidate_counts c ON c.owner_id = cai.owner_id AND c.book_id = cai.book_id
   AND c.analysis_run_id = cai.analysis_run_id AND c.corpus_id = cai.corpus_id
 WHERE cai.owner_id = sqlc.arg('owner') AND cai.book_id = sqlc.arg('book')
   AND c.language = sqlc.arg('language')::text
 GROUP BY c.headword;

-- name: ListStudyBoostUnavailableItems :many
-- The items a new Boost of the Book cannot list: those in study (a withdrawn
-- progress row still counts), those held by an open Wrong-word report, those
-- the learner discarded (ADR 0146), and those on the Book's other active
-- Boosts. An item on another Book's Boost is
-- not listed here.
SELECT p.item_kind::text AS item_kind, p.canonical_lemma::text AS canonical_lemma, p.upos::text AS upos, p.lexical_discriminator::text AS lexical_discriminator
  FROM study_progress p
 WHERE p.owner_id = sqlc.arg('owner') AND p.language = sqlc.arg('language')::text
UNION
SELECT r.item_kind, r.canonical_lemma, r.upos, r.lexical_discriminator
  FROM study_report r
 WHERE r.owner_id = sqlc.arg('owner') AND r.language = sqlc.arg('language')::text
   AND r.kind = 'wrong_word' AND r.ended_at IS NULL
UNION
SELECT d.item_kind, d.canonical_lemma, d.upos, d.lexical_discriminator
  FROM study_discard d
 WHERE d.owner_id = sqlc.arg('owner') AND d.language = sqlc.arg('language')::text
UNION
SELECT i.item_kind, i.canonical_lemma, i.upos, i.lexical_discriminator
  FROM study_boost_item i
  JOIN study_boost b ON b.owner_id = i.owner_id AND b.id = i.boost_id
 WHERE b.owner_id = sqlc.arg('owner') AND b.book_id = sqlc.arg('book') AND b.ended_at IS NULL;

-- name: InsertStudyBoost :one
INSERT INTO study_boost (owner_id, language, book_id, created_at)
VALUES (sqlc.arg('owner'), sqlc.arg('language'), sqlc.arg('book'), sqlc.arg('created_at'))
RETURNING id::text AS id, created_at;

-- name: InsertStudyBoostItem :exec
-- One item of a Boost at its rank; rank 1 is the most frequent in the Book.
INSERT INTO study_boost_item (owner_id, boost_id, rank, item_kind, language, canonical_lemma, upos, lexical_discriminator)
VALUES (sqlc.arg('owner'), sqlc.arg('boost'), sqlc.arg('rank')::int, sqlc.arg('item_kind'), sqlc.arg('language'), sqlc.arg('canonical_lemma'), sqlc.arg('upos'), sqlc.arg('lexical_discriminator'));

-- name: GetStudyBoostBook :one
-- The Book of the most recent active Boost that lists the item: the Book its
-- material is introduced in, when the Book is still in the item's language. No row when no active Boost lists it.
SELECT b.book_id::text AS book_id
  FROM study_boost b
  JOIN study_boost_item i ON i.owner_id = b.owner_id AND i.boost_id = b.id
  JOIN books bk ON bk.owner_id = b.owner_id AND bk.id = b.book_id
   AND bk.language_state = 'chosen' AND bk.language_tag = sqlc.arg('language')::text
 WHERE b.owner_id = sqlc.arg('owner') AND b.ended_at IS NULL
   AND i.language = sqlc.arg('language')::text AND i.item_kind = sqlc.arg('item_kind')::text
   AND i.canonical_lemma = sqlc.arg('canonical_lemma')::text AND i.upos = sqlc.arg('upos')::text
   AND i.lexical_discriminator = sqlc.arg('lexical_discriminator')::text
 ORDER BY b.created_at DESC, b.id DESC
 LIMIT 1;

-- name: EndStudyBoost :execrows
-- Ends the learner's active Boost of the language as removed; nothing else changes.
UPDATE study_boost
   SET ended_at = sqlc.arg('ended_at'), end_reason = sqlc.arg('end_reason')::text
 WHERE owner_id = sqlc.arg('owner') AND id = sqlc.arg('boost')::uuid
   AND language = sqlc.arg('language')::text AND ended_at IS NULL;


-- name: EndStudyBoostsOfBook :exec
-- Ends every active Boost of a Book that left Reading. A later Add leaves them
-- ended. Study progress is not touched.
UPDATE study_boost
   SET ended_at = now(), end_reason = 'book_removed'
 WHERE owner_id = sqlc.arg('owner') AND book_id = sqlc.arg('book') AND ended_at IS NULL;

-- name: ListStudyBoostItemStatuses :many
-- The items of the learner's active Boosts, the most recent Boost first, each in
-- rank order, with what decides whether each is done (ADR 0141): in study (a
-- withdrawn progress row counts), dropped (a word whose Book has ready counts
-- but no effective occurrence of it, after corrections and exclusions; an Idiom
-- whose Book has ready Idiom counts but no candidate of its headword), or
-- unpreparable (its current Study material is omitted), or discarded (ADR
-- 0146). held says an open Wrong-word report holds it. language and book narrow the Boosts when given.
SELECT b.id::text AS boost_id, b.language::text AS language, b.book_id::text AS book_id, k.title::text AS book_title, b.created_at,
       i.item_kind::text AS item_kind, i.canonical_lemma::text AS canonical_lemma,
       i.upos::text AS upos, i.lexical_discriminator::text AS lexical_discriminator,
       EXISTS (
         SELECT 1 FROM study_progress p
          WHERE p.owner_id = i.owner_id AND p.language = i.language AND p.item_kind = i.item_kind
            AND p.canonical_lemma = i.canonical_lemma AND p.upos = i.upos AND p.lexical_discriminator = i.lexical_discriminator
       )::boolean AS in_study,
       EXISTS (
         SELECT 1 FROM study_report r
          WHERE r.owner_id = i.owner_id AND r.language = i.language AND r.item_kind = i.item_kind
            AND r.canonical_lemma = i.canonical_lemma AND r.upos = i.upos AND r.lexical_discriminator = i.lexical_discriminator
            AND r.kind = 'wrong_word' AND r.ended_at IS NULL
       )::boolean AS held,
       EXISTS (
         SELECT 1 FROM study_discard d
          WHERE d.owner_id = i.owner_id AND d.language = i.language AND d.item_kind = i.item_kind
            AND d.canonical_lemma = i.canonical_lemma AND d.upos = i.upos AND d.lexical_discriminator = i.lexical_discriminator
       )::boolean AS discarded,
       EXISTS (
         SELECT 1 FROM study_material m
          WHERE m.owner_id = i.owner_id AND m.language = i.language AND m.item_kind = i.item_kind
            AND m.canonical_lemma = i.canonical_lemma AND m.upos = i.upos AND m.lexical_discriminator = i.lexical_discriminator
            AND m.refresh_of_id IS NULL
            AND m.superseded_at IS NULL AND m.state = 'unpreparable'
       )::boolean AS unpreparable,
       ((i.item_kind = 'word'
        AND EXISTS (
          SELECT 1 FROM current_analysis_identity cai
            JOIN vocabulary_browse_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
             AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
             AND r.language = i.language AND r.builder_version = 5
           WHERE cai.owner_id = b.owner_id AND cai.book_id = b.book_id)
        AND NOT EXISTS (
          SELECT 1 FROM current_analysis_identity cai
            JOIN vocabulary_browse_counts c ON c.owner_id = cai.owner_id AND c.book_id = cai.book_id
             AND c.analysis_run_id = cai.analysis_run_id AND c.corpus_id = cai.corpus_id
           WHERE cai.owner_id = b.owner_id AND cai.book_id = b.book_id AND c.language = i.language
             AND c.canonical_lemma = i.canonical_lemma AND c.upos = i.upos AND c.lexical_discriminator = i.lexical_discriminator
             AND c.occurrence_count > 0))
        OR (i.item_kind = 'idiom'
        AND EXISTS (
          SELECT 1 FROM current_analysis_identity cai
            JOIN idiom_candidate_count_readiness r ON r.owner_id = cai.owner_id AND r.book_id = cai.book_id
             AND r.analysis_run_id = cai.analysis_run_id AND r.corpus_id = cai.corpus_id
             AND r.builder_version = sqlc.arg('idiom_builder_version')::int
           WHERE cai.owner_id = b.owner_id AND cai.book_id = b.book_id)
        AND NOT EXISTS (
          SELECT 1 FROM current_analysis_identity cai
            JOIN idiom_candidate_counts c ON c.owner_id = cai.owner_id AND c.book_id = cai.book_id
             AND c.analysis_run_id = cai.analysis_run_id AND c.corpus_id = cai.corpus_id
           WHERE cai.owner_id = b.owner_id AND cai.book_id = b.book_id AND c.language = i.language
             AND c.headword = i.canonical_lemma AND c.candidate_count > 0))
       )::boolean AS dropped
  FROM study_boost b
  JOIN books k ON k.owner_id = b.owner_id AND k.id = b.book_id
  JOIN study_boost_item i ON i.owner_id = b.owner_id AND i.boost_id = b.id
 WHERE b.owner_id = sqlc.arg('owner') AND b.ended_at IS NULL
   AND (sqlc.narg('language')::text IS NULL OR b.language = sqlc.narg('language')::text)
   AND (sqlc.narg('book')::uuid IS NULL OR b.book_id = sqlc.narg('book')::uuid)
 ORDER BY b.created_at DESC, b.id DESC, i.rank;
