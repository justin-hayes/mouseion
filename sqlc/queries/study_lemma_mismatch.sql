-- Study lemma mismatches (issue #2723): the occurrences the provider answered
-- lemma_mismatch for a word, which material preparation never sends again.

-- name: RecordStudyLemmaMismatch :exec
-- Records one rejected occurrence. Recording it again changes nothing.
INSERT INTO study_lemma_mismatch (owner_id, language, canonical_lemma, upos, lexical_discriminator,
       book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('language')::text, sqlc.arg('canonical_lemma')::text, sqlc.arg('upos')::text, sqlc.arg('lexical_discriminator')::text,
        sqlc.arg('book_id')::uuid, sqlc.arg('analysis_run_id')::uuid, sqlc.arg('corpus_id')::uuid, sqlc.arg('sentence_ordinal')::bigint, sqlc.arg('token_ordinal')::bigint)
ON CONFLICT DO NOTHING;

-- name: ListStudyLemmaMismatches :many
-- The word's rejected occurrences, oldest first.
SELECT book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal
  FROM study_lemma_mismatch
 WHERE owner_id = sqlc.arg('owner')::uuid AND language = sqlc.arg('language')::text
   AND canonical_lemma = sqlc.arg('canonical_lemma')::text AND upos = sqlc.arg('upos')::text
   AND lexical_discriminator = sqlc.arg('lexical_discriminator')::text
 ORDER BY created_at, analysis_run_id, sentence_ordinal, token_ordinal;
