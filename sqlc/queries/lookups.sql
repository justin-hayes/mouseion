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
-- Lookup reads as not tried yet. A resolved Lookup carries its occurrence's
-- analyzer facts and any learner decision on it, so the caller applies
-- confirmed corrections and exclusions when it shows the Lookups. The caller
-- asks for one row more than a page to know whether another page follows.
SELECT l.id::text AS id, l.document_digest, l.word, l.selection, l.context_before, l.context_after, l.looked_up_at, d.name AS device_name,
       (r.lookup_id IS NOT NULL)::boolean AS tried,
       COALESCE(r.reason, '')::text AS reason,
       (r.lookup_id IS NOT NULL AND r.reason IS NULL)::boolean AS resolved,
       COALESCE(r.span_start, 0)::bigint AS span_start,
       COALESCE(r.span_end, 0)::bigint AS span_end,
       (t.owner_id IS NOT NULL)::boolean AS has_occurrence,
       COALESCE(s.sentence_text, '')::text AS sentence_text,
       COALESCE(s.start_offset, 0)::bigint AS sentence_start,
       COALESCE(t.start_offset, 0)::bigint AS token_start,
       COALESCE(t.end_offset, 0)::bigint AS token_end,
       COALESCE(t.language, '')::text AS language,
       COALESCE(t.canonical_lemma, '')::text AS canonical_lemma,
       COALESCE(t.upos, '')::text AS upos,
       COALESCE(t.dependency, '')::text AS dependency,
       COALESCE(t.lexical_discriminator, '')::text AS lexical_discriminator,
       COALESCE(c.canonical_lemma, '')::text AS corrected_lemma,
       COALESCE(c.excluded, false)::boolean AS excluded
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
  LEFT JOIN occurrence_lemma_corrections c ON c.owner_id = l.owner_id AND c.book_id = k.book_id
   AND c.corpus_id = cai.corpus_id AND c.analysis_run_id = r.analysis_run_id
   AND c.source_document_id = r.unit_id AND c.start_offset = t.start_offset AND c.end_offset = t.end_offset
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid
 ORDER BY l.looked_up_at DESC, l.id
 LIMIT sqlc.arg('row_limit')::int
OFFSET sqlc.arg('row_offset')::int;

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
-- The Lookups of the Book's linked digests that have no resolution against the
-- analysis (the Book's current completed analysis, NULL when it has none). A
-- resolution of no link, no text or no analysis is made again: the Book's text
-- may have arrived since.
SELECT l.id::text AS id, l.word, l.selection, l.context_before, l.context_after
  FROM lookups l
  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  LEFT JOIN lookup_resolutions r ON r.lookup_id = l.id
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid
   AND (r.lookup_id IS NULL
        OR r.analysis_run_id IS DISTINCT FROM sqlc.narg('analysis_run')::uuid
        OR r.reason IN ('no_link', 'no_text', 'no_analysis'))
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

-- name: ListBooksWithLookupsToResolveOfDigests :many
-- The Books the owner's Document digests are linked to that have a linked
-- Lookup with no resolution against the Book's current analysis, with how many
-- such Lookups there are and when the latest arrived: a revision that changes
-- when another Lookup arrives or the Book's analysis changes.
SELECT k.book_id::text AS book_id, count(*)::bigint AS pending, max(l.received_at)::timestamptz AS latest,
       coalesce(max(cai.analysis_run_id::text), '')::text AS analysis_run
  FROM lookups l
  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  LEFT JOIN current_analysis_identity cai ON cai.owner_id = l.owner_id AND cai.book_id = k.book_id
  LEFT JOIN lookup_resolutions r ON r.lookup_id = l.id
 WHERE l.owner_id = sqlc.arg('owner')::uuid AND l.document_digest = ANY(sqlc.arg('digests')::text[])
   AND (r.lookup_id IS NULL OR r.analysis_run_id IS DISTINCT FROM cai.analysis_run_id)
 GROUP BY k.book_id
 ORDER BY k.book_id;

-- name: ListBooksWithLookupsToResolve :many
-- The Books with a linked Lookup that has no resolution against the Book's
-- current analysis: the work the resolve job has not done yet.
SELECT k.owner_id::text AS owner_id, k.book_id::text AS book_id, count(*)::bigint AS pending, max(l.received_at)::timestamptz AS latest,
       coalesce(max(cai.analysis_run_id::text), '')::text AS analysis_run
  FROM lookups l
  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  LEFT JOIN current_analysis_identity cai ON cai.owner_id = l.owner_id AND cai.book_id = k.book_id
  LEFT JOIN lookup_resolutions r ON r.lookup_id = l.id
 WHERE r.lookup_id IS NULL OR r.analysis_run_id IS DISTINCT FROM cai.analysis_run_id
 GROUP BY k.owner_id, k.book_id
 ORDER BY k.owner_id, k.book_id;

-- name: ListBookResolvedLookupOccurrences :many
-- The occurrence each of the Book's Lookups resolved to against the Book's
-- current analysis, with the analyzer's facts and any learner decision on it, so
-- the caller counts the Lookups by effective vocabulary identity. A Lookup with
-- no resolution, an unresolved one or a stale one is not listed.
SELECT t.language::text AS language,
       t.canonical_lemma::text AS canonical_lemma,
       t.upos::text AS upos,
       t.dependency::text AS dependency,
       t.lexical_discriminator::text AS lexical_discriminator,
       COALESCE(c.canonical_lemma, '')::text AS corrected_lemma,
       COALESCE(c.excluded, false)::boolean AS excluded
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
 WHERE l.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid;

-- name: CountBookLookupsToResolve :one
-- How many of one Book's linked Lookups have no resolution against the Book's
-- current analysis, and when the latest arrived: the revision the publication
-- of an analysis queues the Book's resolution under.
SELECT count(*)::bigint AS pending, coalesce(max(l.received_at), 'epoch')::timestamptz AS latest,
       coalesce(max(cai.analysis_run_id::text), '')::text AS analysis_run
  FROM lookups l
  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest
  LEFT JOIN current_analysis_identity cai ON cai.owner_id = l.owner_id AND cai.book_id = k.book_id
  LEFT JOIN lookup_resolutions r ON r.lookup_id = l.id
 WHERE l.owner_id = sqlc.arg('owner')::uuid AND k.book_id = sqlc.arg('book')::uuid
   AND (r.lookup_id IS NULL OR r.analysis_run_id IS DISTINCT FROM cai.analysis_run_id);

-- name: ClearDocumentLookupResolutions :exec
-- Returns the resolutions of the digest's Lookups to unresolved for want of a
-- link, as the Document's link is removed. The Lookups stay: the owner scopes
-- them, and linking the digest again resolves them against its Book.
UPDATE lookup_resolutions r
   SET analysis_run_id = NULL, reason = 'no_link', unit_id = NULL, span_start = NULL, span_end = NULL,
       sentence_ordinal = NULL, token_ordinal = NULL, resolved_at = now()
  FROM lookups l
 WHERE l.id = r.lookup_id AND l.owner_id = sqlc.arg('owner')::uuid AND l.document_digest = sqlc.arg('document');
