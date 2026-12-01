-- Highlights (#2895, ADR 0143): the passages the KOReader plugin sends, keyed by
-- Document digest. Every query is scoped to the owner.

-- name: UpsertHighlight :exec
-- Stores one Highlight. The same owner, digest and key replaces the stored one,
-- so a Highlight sent again is idempotent and an edit replaces every field,
-- including the sending Device (the last applied wins).
INSERT INTO highlights (owner_id, document_digest, key, device_id, created_at, updated_at, pos0, pos1, text, text_edited, note, chapter, drawer, color, received_at)
VALUES (sqlc.arg('owner')::uuid, sqlc.arg('document'), sqlc.arg('key'), sqlc.arg('device')::uuid, sqlc.arg('created_at'), sqlc.arg('updated_at'),
        sqlc.arg('pos0'), sqlc.arg('pos1'), sqlc.arg('text'), sqlc.arg('text_edited'), sqlc.arg('note'), sqlc.arg('chapter'),
        sqlc.arg('drawer'), sqlc.arg('color'), sqlc.arg('received_at'))
ON CONFLICT (owner_id, document_digest, key) DO UPDATE
   SET device_id = EXCLUDED.device_id, created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at,
       pos0 = EXCLUDED.pos0, pos1 = EXCLUDED.pos1, text = EXCLUDED.text, text_edited = EXCLUDED.text_edited,
       note = EXCLUDED.note, chapter = EXCLUDED.chapter, drawer = EXCLUDED.drawer, color = EXCLUDED.color,
       received_at = EXCLUDED.received_at;

-- name: DeleteHighlight :execrows
-- Removes one Highlight of the owner's by digest and key; none stored removes
-- nothing.
DELETE FROM highlights
 WHERE owner_id = sqlc.arg('owner')::uuid AND document_digest = sqlc.arg('document') AND key = sqlc.arg('key');

-- name: ListBookHighlights :many
-- The Highlights of the Book's linked digests with the sending Device's name and
-- the resolution made against the Book's current analysis. A resolution made
-- against another analysis is stale and is not joined, so its Highlight reads
-- as not tried yet. A "no text" resolution reads as "no analysis" once the Book
-- has text. The caller orders them, which SQL cannot: by the fragment of pos0.
SELECT h.document_digest, h.key, h.created_at, h.updated_at, h.pos0, h.pos1, h.text, h.text_edited,
       h.note, h.chapter, h.drawer, h.color, d.name AS device_name,
       (r.highlight_id IS NOT NULL)::boolean AS tried,
       CASE WHEN r.reason = 'no_text' AND EXISTS (
                SELECT 1 FROM source_materials m
                 WHERE m.owner_id = h.owner_id AND m.book_id = k.book_id AND m.current_snapshot_id IS NOT NULL)
            THEN 'no_analysis' ELSE COALESCE(r.reason, '') END::text AS reason,
       (r.highlight_id IS NOT NULL AND r.reason IS NULL)::boolean AS resolved,
       COALESCE(r.analysis_run_id::text, '')::text AS analysis_run_id,
       COALESCE(r.corpus_id::text, '')::text AS corpus_id,
       COALESCE(r.unit_id, '')::text AS unit_id,
       COALESCE(r.span_start, 0)::bigint AS span_start,
       COALESCE(r.span_end, 0)::bigint AS span_end,
       COALESCE((SELECT array_agg(s.sentence_ordinal ORDER BY s.sentence_ordinal)
                   FROM highlight_sentences s WHERE s.highlight_id = r.highlight_id), '{}')::bigint[] AS sentences
  FROM highlights h
  JOIN document_links k ON k.owner_id = h.owner_id AND k.document_digest = h.document_digest
  JOIN devices d ON d.owner_id = h.owner_id AND d.id = h.device_id
  LEFT JOIN current_analysis_identity cai ON cai.owner_id = h.owner_id AND cai.book_id = k.book_id
  LEFT JOIN highlight_resolutions r ON r.highlight_id = h.id
   AND r.analysis_run_id IS NOT DISTINCT FROM cai.analysis_run_id
   AND r.reason IS DISTINCT FROM 'no_link'
 WHERE h.owner_id = sqlc.arg('owner')::uuid
   AND k.book_id = sqlc.arg('book')::uuid;

-- name: ListHighlightStudyWords :many
-- The words of one analysed sentence that a Highlight's span overlaps, in order,
-- with the sentence's offsets and the snapshot it was analysed from, for the
-- Book's current analysis only. A run that is no longer current reads nothing.
-- The span is in the unit's text, as the words' offsets are. A word of a
-- Multiword token carries the token's range and written form, so the caller
-- covers the token once.
SELECT s.start_offset::bigint AS sentence_start, s.end_offset::bigint AS sentence_end,
       ca.source_material_id::text AS source_material_id, ca.snapshot_id::text AS snapshot_id,
       t.token_ordinal, t.surface, t.upos,
       m.first_word_ordinal AS multiword_first, m.last_word_ordinal AS multiword_last, m.written_form AS multiword_written_form
  FROM current_analysis_identity ca
  JOIN corpus_sentences s ON s.owner_id = ca.owner_id AND s.analysis_run_id = ca.analysis_run_id
       AND s.corpus_id = ca.corpus_id AND s.unit_id = sqlc.arg('unit_id')::text
       AND s.sentence_ordinal = sqlc.arg('sentence_ordinal')::bigint
  LEFT JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
       AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
       AND t.start_offset < sqlc.arg('span_end')::bigint AND t.end_offset > sqlc.arg('span_start')::bigint
  LEFT JOIN corpus_multiword_tokens m ON m.owner_id = t.owner_id AND m.analysis_run_id = t.analysis_run_id
       AND m.corpus_id = t.corpus_id AND m.sentence_ordinal = t.sentence_ordinal
       AND t.token_ordinal BETWEEN m.first_word_ordinal AND m.last_word_ordinal
 WHERE ca.owner_id = sqlc.arg('owner')::uuid AND ca.book_id = sqlc.arg('book')::uuid
   AND ca.analysis_run_id = sqlc.arg('analysis_run')::uuid
 ORDER BY t.token_ordinal;
