-- Corpus writes for one analysis run (ADR 0185). Analysis hands persistence the
-- normalized sentences and their tokens, and persistence owns the statements.
-- Measurements chose COPY for the plain bulk inserts and array parameters with
-- unnest for the ones that need conflict handling; see the PR for the numbers.

-- name: InsertAnalysisCorpusSentences :copyfrom
INSERT INTO corpus_sentences(owner_id, analysis_run_id, corpus_id, unit_id, sentence_ordinal, sentence_text, start_offset, end_offset, citations)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: InsertAnalysisCorpusUnprintedSyntaxNodes :copyfrom
INSERT INTO corpus_unprinted_syntax_nodes(owner_id, analysis_run_id, corpus_id, sentence_ordinal, source_id, dependency, head_token_ordinal, head_unprinted_node)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: InsertAnalysisCorpusTokens :copyfrom
INSERT INTO corpus_tokens(owner_id, language, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, surface, raw_lemma, canonical_lemma, upos, dependency, head, morphology, start_offset, end_offset, lexical_discriminator, headword, search_key, native_tag, head_unprinted_node)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20);

-- name: InsertAnalysisCorpusMultiwordTokens :copyfrom
INSERT INTO corpus_multiword_tokens(owner_id, analysis_run_id, corpus_id, sentence_ordinal, first_word_ordinal, last_word_ordinal, written_form, start_offset, end_offset)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: InsertAnalysisCorpusNamedEntitiesUnnest :exec
INSERT INTO corpus_named_entities(owner_id, analysis_run_id, corpus_id, sentence_ordinal, first_word_ordinal, last_word_ordinal, type)
SELECT e.owner_id, e.analysis_run_id, e.corpus_id, e.sentence_ordinal, e.first_word_ordinal, e.last_word_ordinal, e.type
FROM ROWS FROM (
    unnest(sqlc.arg(owner_ids)::uuid[]),
    unnest(sqlc.arg(analysis_run_ids)::uuid[]),
    unnest(sqlc.arg(corpus_ids)::uuid[]),
    unnest(sqlc.arg(sentence_ordinals)::bigint[]),
    unnest(sqlc.arg(first_word_ordinals)::bigint[]),
    unnest(sqlc.arg(last_word_ordinals)::bigint[]),
    unnest(sqlc.arg(types)::text[])
) AS e(owner_id, analysis_run_id, corpus_id, sentence_ordinal, first_word_ordinal, last_word_ordinal, type);

-- name: UpsertAnalysisSharedLemmas :exec
INSERT INTO shared_lemmas(content_hash, language, canonical_lemma, upos, morphology, frequency)
SELECT l.content_hash, l.language, l.canonical_lemma, l.upos, l.morphology, l.frequency
FROM ROWS FROM (
    unnest(sqlc.arg(content_hashes)::text[]),
    unnest(sqlc.arg(languages)::text[]),
    unnest(sqlc.arg(canonical_lemmas)::text[]),
    unnest(sqlc.arg(uposes)::text[]),
    unnest(sqlc.arg(morphologies)::jsonb[]),
    unnest(sqlc.arg(frequencies)::bigint[])
) AS l(content_hash, language, canonical_lemma, upos, morphology, frequency)
ON CONFLICT(content_hash, canonical_lemma, upos, morphology) DO UPDATE SET frequency=excluded.frequency;

-- name: InsertAnalysisCompletedCorpus :one
INSERT INTO corpora(owner_id, source_material_id, artifact_hash, analysis_run_id, status, analyzable_token_count, distinct_lemma_count, sentence_count, normalized_token_count, empty_sentence_count, median_sentence_token_count, p90_sentence_token_count, long_sentence_count)
VALUES (
    sqlc.arg(owner_id)::uuid,
    sqlc.arg(source_material_id)::uuid,
    sqlc.arg(artifact_hash)::text,
    sqlc.arg(analysis_run_id)::uuid,
    'complete',
    sqlc.arg(analyzable_token_count)::bigint,
    sqlc.arg(distinct_lemma_count)::bigint,
    sqlc.arg(sentence_count)::bigint,
    sqlc.arg(normalized_token_count)::bigint,
    sqlc.arg(empty_sentence_count)::bigint,
    sqlc.arg(median_sentence_token_count)::float8,
    sqlc.arg(p90_sentence_token_count)::bigint,
    sqlc.arg(long_sentence_count)::bigint
)
ON CONFLICT(owner_id, analysis_run_id) WHERE analysis_run_id IS NOT NULL DO NOTHING
RETURNING id::text;

-- name: GetAnalysisCorpusIDByRun :one
SELECT id::text FROM corpora WHERE owner_id=sqlc.arg(owner_id)::uuid AND analysis_run_id=sqlc.arg(analysis_run_id)::uuid;
