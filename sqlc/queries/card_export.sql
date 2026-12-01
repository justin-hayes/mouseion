-- name: ListCorpusSentences :many
SELECT s.sentence_ordinal,
       s.sentence_text,
       s.citations,
       s.start_offset,
       COALESCE(t.token_ordinal, -1::bigint)::bigint AS token_ordinal,
       COALESCE(t.surface, '')::text AS surface,
       COALESCE(t.raw_lemma, '')::text AS raw_lemma,
       COALESCE(t.canonical_lemma, '')::text AS canonical_lemma,
       COALESCE(t.upos, '')::text AS upos,
       COALESCE(t.morphology, '{}'::jsonb)::jsonb AS morphology,
       COALESCE(t.dependency, '')::text AS dependency,
       COALESCE(t.head, 0::bigint)::bigint AS head,
       COALESCE(t.start_offset, 0::bigint)::bigint AS token_start_offset,
       COALESCE(t.end_offset, 0::bigint)::bigint AS token_end_offset
FROM corpus_sentences s
LEFT JOIN corpus_tokens t
  ON t.owner_id = s.owner_id
 AND t.corpus_id = s.corpus_id
 AND t.analysis_run_id = s.analysis_run_id
 AND t.sentence_ordinal = s.sentence_ordinal
WHERE s.owner_id = sqlc.arg('owner')
  AND s.corpus_id = sqlc.arg('corpus')
  AND s.sentence_ordinal = ANY(sqlc.arg('sentence_ordinals')::bigint[])
ORDER BY s.sentence_ordinal, t.token_ordinal;

-- name: ListCorpusMultiwordTokens :many
-- The Multiword tokens of the requested sentences, for the same analysis run
-- ListCorpusSentences reads, in word order. Card export and representative
-- sentence selection anchor a target inside one to its written form.
SELECT m.sentence_ordinal,
       m.first_word_ordinal,
       m.last_word_ordinal,
       m.written_form,
       m.start_offset,
       m.end_offset
  FROM corpus_multiword_tokens m
 WHERE m.owner_id = sqlc.arg('owner')
   AND m.corpus_id = sqlc.arg('corpus')
   AND m.sentence_ordinal = ANY(sqlc.arg('sentence_ordinals')::bigint[])
 ORDER BY m.sentence_ordinal, m.first_word_ordinal;

-- name: ListCorpusNamedEntities :many
-- The Named entities of the requested sentences, for the same analysis run
-- ListCorpusSentences reads, in word order. Representative sentence selection
-- rejects a target inside one (ADR 0148).
SELECT n.sentence_ordinal,
       n.first_word_ordinal,
       n.last_word_ordinal,
       n.type
  FROM corpus_named_entities n
 WHERE n.owner_id = sqlc.arg('owner')
   AND n.corpus_id = sqlc.arg('corpus')
   AND n.sentence_ordinal = ANY(sqlc.arg('sentence_ordinals')::bigint[])
 ORDER BY n.sentence_ordinal, n.first_word_ordinal;

-- Card export and generated-vocabulary persistence queries.

