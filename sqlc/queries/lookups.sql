-- Lookups (ADR 0143, spec #2882): the log of dictionary lookups the KOReader
-- plugin sends, keyed by Document digest. Every query is scoped to the owner.

-- name: InsertLookup :execrows
-- Stores one Lookup. The same owner, digest, word and looked-up time is a
-- duplicate and stores nothing, so zero rows affected means a duplicate.
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, context_before, context_after, looked_up_at, received_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('document'), sqlc.arg('device')::uuid, sqlc.arg('word'), sqlc.arg('selection'),
        sqlc.arg('context_before'), sqlc.arg('context_after'), sqlc.arg('looked_up_at'), sqlc.arg('received_at'))
ON CONFLICT (owner_id, document_digest, word, looked_up_at) DO NOTHING;

-- name: ListBookLookups :many
-- The Lookups of the Book's linked digests with the sending Device's name and
-- the resolution made against the Book's current analysis, newest first. A
-- resolution made against another analysis is stale and is not joined, so its
-- Lookup reads as not tried yet. A "no text" resolution reads as "no analysis"
-- once the Book has text. A resolved Lookup carries its occurrence's
-- analyzer facts and any learner decision on it, so the caller applies
-- confirmed corrections and exclusions when it shows the Lookups. The caller
-- asks for one row more than a page to know whether another page follows.
SELECT l.id::text AS id, l.document_digest, l.word, l.selection, l.context_before, l.context_after, l.looked_up_at, d.name AS device_name,
       (r.lookup_id IS NOT NULL)::boolean AS tried,
       CASE WHEN r.reason = 'no_text' AND EXISTS (
                SELECT 1 FROM source_materials m
                 WHERE m.owner_id = l.owner_id AND m.book_id = k.book_id AND m.current_snapshot_id IS NOT NULL)
            THEN 'no_analysis' ELSE COALESCE(r.reason, '') END::text AS reason,
       (r.lookup_id IS NOT NULL AND r.reason IS NULL)::boolean AS resolved,
       COALESCE(r.span_start, 0)::bigint AS span_start,
       COALESCE(r.span_end, 0)::bigint AS span_end,
       COALESCE(r.unit_id, '')::text AS unit_id,
       COALESCE(r.analysis_run_id::text, '')::text AS analysis_run_id,
       COALESCE(cai.corpus_id::text, '')::text AS corpus_id,
       COALESCE(r.sentence_ordinal, 0)::bigint AS sentence_ordinal,
       (t.owner_id IS NOT NULL)::boolean AS has_occurrence,
       COALESCE(s.sentence_text, '')::text AS sentence_text,
       COALESCE(s.start_offset, 0)::bigint AS sentence_start,
       COALESCE(t.start_offset, 0)::bigint AS token_start,
       COALESCE(t.end_offset, 0)::bigint AS token_end,
       COALESCE(m.first_word_ordinal, -1)::bigint AS multiword_first_word,
       COALESCE(m.last_word_ordinal, -1)::bigint AS multiword_last_word,
       COALESCE(t.language, '')::text AS language,
       COALESCE(t.canonical_lemma, '')::text AS canonical_lemma,
       COALESCE(t.upos, '')::text AS upos,
       COALESCE(t.dependency, '')::text AS dependency,
       COALESCE(t.lexical_discriminator, '')::text AS lexical_discriminator,
       COALESCE(t.headword, '')::text AS headword,
       COALESCE(c.canonical_lemma, '')::text AS corrected_lemma,
       COALESCE(c.excluded, false)::boolean AS excluded,
       -- A person name is not vocabulary evidence unless a Lemma correction
       -- names it (ADR 0148 decision 5).
       COALESCE(EXISTS (
         SELECT 1 FROM corpus_named_entities e
          WHERE e.owner_id = t.owner_id AND e.analysis_run_id = t.analysis_run_id
            AND e.corpus_id = t.corpus_id AND e.sentence_ordinal = t.sentence_ordinal
            AND e.type = 'person'
            AND t.token_ordinal BETWEEN e.first_word_ordinal AND e.last_word_ordinal), false)::boolean AS in_person_entity
  FROM lookups l
  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  JOIN devices d ON d.owner_id = l.owner_id AND d.id = l.device_id
  LEFT JOIN current_analysis_identity cai ON cai.owner_id = l.owner_id AND cai.book_id = k.book_id
  LEFT JOIN lookup_resolutions r ON r.lookup_id = l.id
   AND r.analysis_run_id IS NOT DISTINCT FROM cai.analysis_run_id
   AND r.reason IS DISTINCT FROM 'no_link'
  LEFT JOIN corpus_sentences s ON s.owner_id = l.owner_id AND s.analysis_run_id = r.analysis_run_id
   AND s.corpus_id = cai.corpus_id AND s.sentence_ordinal = r.sentence_ordinal
  LEFT JOIN corpus_tokens t ON t.owner_id = l.owner_id AND t.analysis_run_id = r.analysis_run_id
   AND t.corpus_id = cai.corpus_id AND t.sentence_ordinal = r.sentence_ordinal AND t.token_ordinal = r.token_ordinal
  LEFT JOIN corpus_multiword_tokens m ON m.owner_id = l.owner_id AND m.analysis_run_id = r.analysis_run_id
   AND m.corpus_id = cai.corpus_id AND m.sentence_ordinal = r.sentence_ordinal
   AND r.token_ordinal BETWEEN m.first_word_ordinal AND m.last_word_ordinal
  LEFT JOIN occurrence_lemma_corrections c ON c.owner_id = l.owner_id AND c.book_id = k.book_id
   AND c.corpus_id = cai.corpus_id AND c.analysis_run_id = r.analysis_run_id
   AND c.source_document_id = r.unit_id AND c.start_offset = t.start_offset AND c.end_offset = t.end_offset
   -- A decision on a shared span applies to its first word only (ADR 0150).
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.analysis_run_id = t.analysis_run_id AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.owner_id = t.owner_id AND dw.corpus_id = t.corpus_id
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid
 ORDER BY l.looked_up_at DESC, l.id
 LIMIT sqlc.arg('row_limit')::int
OFFSET sqlc.arg('row_offset')::int;

-- name: ListLookupMultiwordWords :many
-- The words of one Multiword token a Lookup resolved to, in order, with the
-- analyzer's facts and any learner decision on each, so the caller applies
-- confirmed corrections and exclusions as it does for a single word.
SELECT t.token_ordinal::bigint AS token_ordinal,
       t.surface::text AS surface,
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
  FROM corpus_tokens t
  LEFT JOIN occurrence_lemma_corrections c ON c.owner_id = t.owner_id AND c.book_id = sqlc.arg('book')::uuid
   AND c.corpus_id = t.corpus_id AND c.analysis_run_id = t.analysis_run_id
   AND c.source_document_id = sqlc.arg('unit')::text AND c.start_offset = t.start_offset AND c.end_offset = t.end_offset
   -- A decision on a shared span applies to its first word only (ADR 0150).
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.analysis_run_id = t.analysis_run_id AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.owner_id = t.owner_id AND dw.corpus_id = t.corpus_id
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE t.owner_id = sqlc.arg('owner')::uuid AND t.analysis_run_id = sqlc.arg('analysis_run')::uuid
   AND t.corpus_id = sqlc.arg('corpus')::uuid AND t.sentence_ordinal = sqlc.arg('sentence_ordinal')::bigint
   AND t.token_ordinal BETWEEN sqlc.arg('first_word')::bigint AND sqlc.arg('last_word')::bigint
 ORDER BY t.token_ordinal;

-- name: GetBookCurrentAnalysisForLookups :one
-- The Book's current completed analysis, which Lookups resolve against.
SELECT analysis_run_id::text AS analysis_run_id, source_material_id::text AS source_material_id,
       snapshot_id::text AS snapshot_id, corpus_id::text AS corpus_id
  FROM current_analysis_identity
 WHERE owner_id = sqlc.arg('owner')::uuid AND book_id = sqlc.arg('book')::uuid;

-- name: BookHasSourceText :one
-- Whether the Book has acquired text: a source with an extracted snapshot.
SELECT EXISTS (
    SELECT 1 FROM source_materials
     WHERE owner_id = sqlc.arg('owner')::uuid AND book_id = sqlc.arg('book')::uuid
       AND current_snapshot_id IS NOT NULL)::boolean AS has_text;

-- name: ListBookLookupsToResolve :many
-- The Book's Lookups that are pending (the lookups_to_resolve view): none yet,
-- stale, or waiting for a link, the text or an analysis that may have arrived.
SELECT l.id::text AS id, l.word, l.selection, l.context_before, l.context_after
  FROM lookups_to_resolve p
  JOIN lookups l ON l.id = p.lookup_id
 WHERE p.owner_id = sqlc.arg('owner')::uuid AND p.book_id = sqlc.arg('book')::uuid
 ORDER BY l.id;

-- name: ListSnapshotUnitTexts :many
-- The text of each unit of the extracted snapshot, in reading order.
SELECT unit_id, text
  FROM source_material_units
 WHERE owner_id = sqlc.arg('owner')::uuid AND source_material_id = sqlc.arg('source')::uuid
   AND snapshot_id = sqlc.arg('snapshot')::uuid
 ORDER BY unit_order;

-- name: FindLookupOccurrence :one
-- The analysed occurrence in the unit whose source span covers the start of
-- the span, preferring one that covers the whole span.
SELECT s.sentence_ordinal, t.token_ordinal
  FROM corpus_sentences s
  JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
   AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
 WHERE s.owner_id = sqlc.arg('owner')::uuid AND s.analysis_run_id = sqlc.arg('analysis_run')::uuid
   AND s.corpus_id = sqlc.arg('corpus')::uuid AND s.unit_id = sqlc.arg('unit')
   AND t.start_offset <= sqlc.arg('span_start')::bigint AND t.end_offset > sqlc.arg('span_start')::bigint
 ORDER BY (t.end_offset >= sqlc.arg('span_end')::bigint) DESC, s.sentence_ordinal, t.token_ordinal
 LIMIT 1;

-- name: PutLookupResolution :exec
-- Stores the Lookup's resolution, replacing an earlier one. The owner scopes the
-- Lookup. An unresolved Lookup names a reason; a resolved one names the
-- analysis run, the unit, the span and the occurrence.
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, reason, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
SELECT l.id, sqlc.narg('analysis_run')::uuid, sqlc.narg('reason')::text, sqlc.narg('unit')::text,
       sqlc.narg('span_start')::bigint, sqlc.narg('span_end')::bigint,
       sqlc.narg('sentence_ordinal')::bigint, sqlc.narg('token_ordinal')::bigint
  FROM lookups l
 WHERE l.owner_id = sqlc.arg('owner')::uuid AND l.id = sqlc.arg('lookup')::uuid
ON CONFLICT (lookup_id) DO UPDATE
   SET analysis_run_id = EXCLUDED.analysis_run_id, reason = EXCLUDED.reason, unit_id = EXCLUDED.unit_id,
       span_start = EXCLUDED.span_start, span_end = EXCLUDED.span_end,
       sentence_ordinal = EXCLUDED.sentence_ordinal, token_ordinal = EXCLUDED.token_ordinal,
       resolved_at = now();

-- name: ListBooksWithLookupsToResolve :many
-- The Books with a pending Lookup (the lookups_to_resolve view), with how many
-- there are and when the latest arrived: a revision that changes when another
-- Lookup arrives or the Book's analysis changes.
SELECT p.owner_id::text AS owner_id, p.book_id::text AS book_id, count(*)::bigint AS pending, max(p.received_at)::timestamptz AS latest,
       coalesce(max(p.current_run_id::text), '')::text AS analysis_run
  FROM lookups_to_resolve p
 GROUP BY p.owner_id, p.book_id
 ORDER BY p.owner_id, p.book_id;

-- name: ListBookResolvedLookupOccurrences :many
-- The occurrence each of the Book's Lookups resolved to against the Book's
-- current analysis, with the analyzer's facts and any learner decision on it, so
-- the caller counts the Lookups by effective vocabulary identity. A Lookup with
-- no resolution, an unresolved one or a stale one is not listed.
SELECT COALESCE(r.unit_id, '')::text AS unit_id,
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
  FROM lookups l
  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  JOIN current_analysis_identity cai ON cai.owner_id = l.owner_id AND cai.book_id = k.book_id
  JOIN lookup_resolutions r ON r.lookup_id = l.id
   AND r.analysis_run_id = cai.analysis_run_id AND r.reason IS NULL
  JOIN corpus_tokens t ON t.owner_id = l.owner_id AND t.analysis_run_id = r.analysis_run_id
   AND t.corpus_id = cai.corpus_id AND t.sentence_ordinal = r.sentence_ordinal AND t.token_ordinal = r.token_ordinal
  LEFT JOIN occurrence_lemma_corrections c ON c.owner_id = l.owner_id AND c.book_id = k.book_id
   AND c.corpus_id = cai.corpus_id AND c.analysis_run_id = r.analysis_run_id
   AND c.source_document_id = r.unit_id AND c.start_offset = t.start_offset AND c.end_offset = t.end_offset
   -- A decision on a shared span applies to its first word only (ADR 0150).
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.analysis_run_id = t.analysis_run_id AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.owner_id = t.owner_id AND dw.corpus_id = t.corpus_id
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid;

-- name: ListResolvedLookupOccurrencesForLanguage :many
-- The occurrence each of the learner's Lookups in one study language resolved
-- to against its Book's current analysis, across every Book, with the
-- analyzer's facts and any learner decision on it, so the caller totals the
-- Lookups by effective vocabulary identity. A Lookup with no resolution, an
-- unresolved one or a stale one is not listed.
SELECT k.book_id::text AS book_id,
       COALESCE(r.unit_id, '')::text AS unit_id,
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
  FROM lookups l
  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  JOIN current_analysis_identity cai ON cai.owner_id = l.owner_id AND cai.book_id = k.book_id
  JOIN lookup_resolutions r ON r.lookup_id = l.id
   AND r.analysis_run_id = cai.analysis_run_id AND r.reason IS NULL
  JOIN corpus_tokens t ON t.owner_id = l.owner_id AND t.analysis_run_id = r.analysis_run_id
   AND t.corpus_id = cai.corpus_id AND t.sentence_ordinal = r.sentence_ordinal AND t.token_ordinal = r.token_ordinal
  LEFT JOIN occurrence_lemma_corrections c ON c.owner_id = l.owner_id AND c.book_id = k.book_id
   AND c.corpus_id = cai.corpus_id AND c.analysis_run_id = r.analysis_run_id
   AND c.source_document_id = r.unit_id AND c.start_offset = t.start_offset AND c.end_offset = t.end_offset
   -- A decision on a shared span applies to its first word only (ADR 0150).
   AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
     WHERE dw.analysis_run_id = t.analysis_run_id AND dw.sentence_ordinal = t.sentence_ordinal
       AND dw.owner_id = t.owner_id AND dw.corpus_id = t.corpus_id
       AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
       AND dw.token_ordinal < t.token_ordinal)
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND t.language = sqlc.arg('language')::text;

-- name: CountBookLookupsToResolve :one
-- How many of one Book's Lookups are pending (the lookups_to_resolve view), and
-- when the latest arrived: the revision a write queues the Book's resolution
-- under.
SELECT count(*)::bigint AS pending, coalesce(max(p.received_at), 'epoch')::timestamptz AS latest,
       coalesce(max(p.current_run_id::text), '')::text AS analysis_run
  FROM lookups_to_resolve p
 WHERE p.owner_id = sqlc.arg('owner')::uuid AND p.book_id = sqlc.arg('book')::uuid;

-- name: ClearDocumentLookupResolutions :exec
-- Returns the resolutions of the digest's Lookups to unresolved for want of a
-- link, as the Document's link is removed. The Lookups stay: the owner scopes
-- them, and linking the digest again resolves them against its Book.
UPDATE lookup_resolutions r
   SET analysis_run_id = NULL, reason = 'no_link', unit_id = NULL, span_start = NULL, span_end = NULL,
       sentence_ordinal = NULL, token_ordinal = NULL, resolved_at = now()
  FROM lookups l
 WHERE l.id = r.lookup_id AND l.owner_id = sqlc.arg('owner')::uuid AND l.document_digest = sqlc.arg('document');
