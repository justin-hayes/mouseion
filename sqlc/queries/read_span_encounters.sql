-- Encounters (#3103, spec #3101, ADR 0152): the words a learner met while
-- reading a Book, worked out from the placed pieces of its linked Read spans
-- and the occurrences in them. Every query is scoped to the owner.

-- name: ListBookReadSpanPieces :many
-- The placed pieces of the Book's linked Read spans in its current analysis,
-- one row per piece, with the span's Device, start and duration. A span is
-- listed even when it has no placed piece here, with no piece columns: it
-- still counts for "newly shows", because the Encounter rule treats a counting
-- span with nothing placed as the previous span (internal/domain/encounter.go).
-- A span placed against another analysis run has no placed piece here either.
SELECT s.id::text AS span_id,
       s.document_digest::text AS document_digest,
       s.device_id::text AS device_id,
       s.started_at,
       s.duration_seconds::bigint AS duration_seconds,
       (p.id IS NOT NULL)::boolean AS placed,
       COALESCE(p.unit_id, '')::text AS unit_id,
       COALESCE(p.span_start, 0)::bigint AS span_start,
       COALESCE(p.span_end, 0)::bigint AS span_end
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  JOIN current_analysis_identity cai ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
  LEFT JOIN read_span_placements p ON p.read_span_id = s.id
   AND p.reason IS NULL
   AND p.analysis_run_id = cai.analysis_run_id
   AND p.corpus_id = cai.corpus_id
 WHERE s.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid
 ORDER BY s.started_at, s.id, p.unit_id, p.span_start;

-- name: ListReadSpanEncounterPiecesForBooks :many
-- The placed pieces of every Read span of the asked-for Books, one row per
-- piece, with the span's Device, start and duration. A span is listed even when
-- it has no placed piece here, with no piece columns: it still counts for
-- "newly shows", because the Encounter rule treats a counting span with nothing
-- placed as the previous span (internal/domain/encounter.go). A span placed
-- against another analysis run has no placed piece here either. Ordered so a
-- span's pieces stay together and spans are in start order, as the derivation
-- requires.
SELECT k.book_id::text AS book_id,
       s.id::text AS span_id,
       s.document_digest::text AS document_digest,
       s.device_id::text AS device_id,
       s.started_at,
       s.duration_seconds::bigint AS duration_seconds,
       (p.id IS NOT NULL)::boolean AS placed,
       COALESCE(p.unit_id, '')::text AS unit_id,
       COALESCE(p.span_start, 0)::bigint AS span_start,
       COALESCE(p.span_end, 0)::bigint AS span_end
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  JOIN current_analysis_identity cai ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
  LEFT JOIN read_span_placements p ON p.read_span_id = s.id
   AND p.reason IS NULL
   AND p.analysis_run_id = cai.analysis_run_id
   AND p.corpus_id = cai.corpus_id
 WHERE s.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = ANY(sqlc.arg('books')::uuid[])
 ORDER BY k.book_id, s.started_at, s.id, p.unit_id, p.span_start;

-- name: ListReadSpanEncounterOccurrences :many
-- The occurrences of the Books' current analyses that start inside one of the
-- placed pieces of their Read spans and whose analyzer or corrected lemma is one
-- of the asked-for lemmas, or whose written form matches the asked-for form,
-- with the analyzer's facts and any learner decision. A token is listed once
-- however many pieces cover it. The term filter is a prefilter only: the Go
-- reader applies the effective identity, the same way the word list does. The
-- correction applies to the first word of a shared span only (ADR 0150), and a
-- person entity is not vocabulary evidence unless corrected (ADR 0148).
SELECT k.book_id::text AS book_id,
       cs.unit_id::text AS unit_id,
       t.start_offset::bigint AS token_start,
       t.end_offset::bigint AS token_end,
       t.language::text AS language,
       t.canonical_lemma::text AS canonical_lemma,
       t.upos::text AS upos,
       t.dependency::text AS dependency,
       t.lexical_discriminator::text AS lexical_discriminator,
       COALESCE(t.headword, '')::text AS headword,
       COALESCE(c.canonical_lemma, '')::text AS corrected_lemma,
       COALESCE(c.excluded, false)::boolean AS excluded,
       COALESCE(EXISTS (
         SELECT 1 FROM corpus_named_entities e
          WHERE e.owner_id = t.owner_id AND e.analysis_run_id = t.analysis_run_id
            AND e.corpus_id = t.corpus_id AND e.sentence_ordinal = t.sentence_ordinal
            AND e.type = 'person'
            AND t.token_ordinal BETWEEN e.first_word_ordinal AND e.last_word_ordinal), false)::boolean AS in_person_entity
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  JOIN current_analysis_identity cai ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
  JOIN read_span_placements p ON p.read_span_id = s.id
  JOIN corpus_sentences cs ON cs.owner_id = s.owner_id AND cs.analysis_run_id = cai.analysis_run_id
   AND cs.corpus_id = cai.corpus_id AND cs.unit_id = p.unit_id
  JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = cs.analysis_run_id
   AND t.corpus_id = cs.corpus_id AND t.sentence_ordinal = cs.sentence_ordinal
   AND t.start_offset >= p.span_start AND t.start_offset < p.span_end
  LEFT JOIN occurrence_lemma_corrections c ON c.owner_id = s.owner_id AND c.book_id = k.book_id
   AND c.corpus_id = cai.corpus_id AND c.analysis_run_id = cai.analysis_run_id
   AND c.source_document_id = p.unit_id AND c.start_offset = t.start_offset AND c.end_offset = t.end_offset
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = t.owner_id AND dw.analysis_run_id = t.analysis_run_id
       AND dw.corpus_id = t.corpus_id AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE s.owner_id = sqlc.arg('owner')::uuid
   AND p.reason IS NULL
   AND p.analysis_run_id = cai.analysis_run_id
   AND p.corpus_id = cai.corpus_id
   AND t.language = ANY(sqlc.arg('languages')::text[])
   AND (
     (sqlc.arg('form')::text = ''
       AND (btrim(t.canonical_lemma) = ANY(sqlc.arg('lemmas')::text[])
         OR btrim(c.canonical_lemma) = ANY(sqlc.arg('lemmas')::text[])))
     OR (sqlc.arg('form')::text <> '' AND (
       -- The same written-form rule the Concordance candidates use: a word
       -- inside a Multiword token is not written on its own, and the token's
       -- first word shares the written form.
       (NOT sqlc.arg('form_on_key')::boolean
         AND NOT EXISTS (SELECT 1 FROM corpus_multiword_tokens w
           WHERE w.owner_id = t.owner_id AND w.analysis_run_id = t.analysis_run_id
             AND w.corpus_id = t.corpus_id AND w.sentence_ordinal = t.sentence_ordinal
             AND t.token_ordinal BETWEEN w.first_word_ordinal AND w.last_word_ordinal)
         AND translate(lower(t.surface), 'ς', 'σ') = sqlc.arg('form')::text)
       OR (sqlc.arg('form_on_key')::boolean AND t.search_key = sqlc.arg('form')::text)
       OR (NOT sqlc.arg('form_on_key')::boolean AND EXISTS (
         SELECT 1 FROM corpus_multiword_tokens m
          WHERE m.owner_id = t.owner_id AND m.analysis_run_id = t.analysis_run_id
            AND m.corpus_id = t.corpus_id AND m.sentence_ordinal = t.sentence_ordinal
            AND t.token_ordinal = m.first_word_ordinal
            AND translate(lower(m.written_form), 'ς', 'σ') = sqlc.arg('form')::text))
     ))
   )
 GROUP BY k.book_id, cs.unit_id, t.start_offset, t.end_offset, t.language, t.canonical_lemma, t.upos,
          t.dependency, t.lexical_discriminator, t.headword, c.canonical_lemma, c.excluded,
          t.owner_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal;

-- name: ListBookReadSpanEncounterOccurrences :many
-- The occurrences of the Book's current analysis that start inside one of the
-- placed pieces of its Read spans, with the analyzer's facts and any learner
-- decision on them. A token is listed once however many pieces cover it. The
-- correction applies to the first word of a shared span only (ADR 0150), and a
-- person entity is not vocabulary evidence unless corrected (ADR 0148).
SELECT cs.unit_id::text AS unit_id,
       t.start_offset::bigint AS token_start,
       t.end_offset::bigint AS token_end,
       t.language::text AS language,
       t.canonical_lemma::text AS canonical_lemma,
       t.upos::text AS upos,
       t.dependency::text AS dependency,
       t.lexical_discriminator::text AS lexical_discriminator,
       COALESCE(t.headword, '')::text AS headword,
       COALESCE(c.canonical_lemma, '')::text AS corrected_lemma,
       COALESCE(c.excluded, false)::boolean AS excluded,
       COALESCE(EXISTS (
         SELECT 1 FROM corpus_named_entities e
          WHERE e.owner_id = t.owner_id AND e.analysis_run_id = t.analysis_run_id
            AND e.corpus_id = t.corpus_id AND e.sentence_ordinal = t.sentence_ordinal
            AND e.type = 'person'
            AND t.token_ordinal BETWEEN e.first_word_ordinal AND e.last_word_ordinal), false)::boolean AS in_person_entity
  FROM read_spans s
  JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  JOIN current_analysis_identity cai ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
  JOIN read_span_placements p ON p.read_span_id = s.id
  JOIN corpus_sentences cs ON cs.owner_id = s.owner_id AND cs.analysis_run_id = cai.analysis_run_id
   AND cs.corpus_id = cai.corpus_id AND cs.unit_id = p.unit_id
  JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = cs.analysis_run_id
   AND t.corpus_id = cs.corpus_id AND t.sentence_ordinal = cs.sentence_ordinal
   AND t.start_offset >= p.span_start AND t.start_offset < p.span_end
  LEFT JOIN occurrence_lemma_corrections c ON c.owner_id = s.owner_id AND c.book_id = k.book_id
   AND c.corpus_id = cai.corpus_id AND c.analysis_run_id = cai.analysis_run_id
   AND c.source_document_id = p.unit_id AND c.start_offset = t.start_offset AND c.end_offset = t.end_offset
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.owner_id = t.owner_id AND dw.analysis_run_id = t.analysis_run_id
       AND dw.corpus_id = t.corpus_id AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE s.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid
   AND p.reason IS NULL
   AND p.analysis_run_id = cai.analysis_run_id
   AND p.corpus_id = cai.corpus_id
 GROUP BY cs.unit_id, t.start_offset, t.end_offset, t.language, t.canonical_lemma, t.upos,
          t.dependency, t.lexical_discriminator, t.headword, c.canonical_lemma, c.excluded,
          t.owner_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal;
