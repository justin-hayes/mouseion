-- Read text (#3349, ADR 0159): the sentences of a Book's current analysis that
-- its counting Read spans cover entirely. A span counts when it is placed in
-- the current analysis and lasts at least the Encounter threshold; coverage is
-- taken across spans together, so a sentence split by a page break is read once
-- both parts are. The rule itself is domain.StudyReadTextOf; this query reads
-- only the sentences a placed piece could cover, in units a piece touches.

-- name: ListStudyReadTextBooks :many
-- The current analysis of every Book in the language Read text may come from:
-- chosen language, active My Books membership, a current analysis. Browse-count
-- readiness is not required, so a Book that cannot supply upcoming counts still
-- supplies Read text, and a span it gains changes the reading evidence
-- (spec #3349).
SELECT cai.book_id::text AS book_id,
       cai.analysis_run_id::text AS analysis_run_id,
       cai.corpus_id::text AS corpus_id
  FROM current_analysis_identity cai
  JOIN books b ON b.owner_id = cai.owner_id AND b.id = cai.book_id
   AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text
  JOIN book_membership m ON m.owner_id = cai.owner_id AND m.book_id = cai.book_id AND m.state = 'active'
 WHERE cai.owner_id = sqlc.arg('owner')::uuid
 ORDER BY cai.book_id;

-- name: ListStudyBookSentenceCounts :many
-- How many sentences each asked-for Book's current analysis holds, so the rule
-- knows when the sentences its spans cover are all of them, and the whole Book
-- is Read text.
SELECT cai.book_id::text AS book_id,
       count(cs.sentence_ordinal)::bigint AS sentence_count
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id = cai.owner_id
   AND cs.analysis_run_id = cai.analysis_run_id AND cs.corpus_id = cai.corpus_id
 WHERE cai.owner_id = sqlc.arg('owner')::uuid
   AND cai.book_id = ANY(sqlc.arg('books')::uuid[])
 GROUP BY cai.book_id;

-- name: ListReadSpanSentenceCandidatesForBooks :many
-- Every sentence of the asked-for Books' current analyses that one of their
-- placed Read span pieces touches, with the unit's Book-absolute start so the
-- rule can turn a covered sentence into a Book-absolute range. A sentence no
-- piece touches, its ends included, cannot be wholly covered, so it is left
-- out: the rule covers a sentence only when it lies inside a run of pieces that
-- overlap or adjoin, and one of those pieces then touches it (an empty sentence
-- at a piece's end included). One row per sentence however many pieces touch
-- it.
--
-- The placed pieces are read first, each once with its unit's start, and
-- materialized so the planner always starts from them, whatever statistics the
-- small tables have; only the sentences a piece touches are then read (#3451).
-- The unit's start is looked up per piece rather than joined, which kept the
-- pieces' own plan fast when those tables lack statistics; a piece whose unit
-- the snapshot does not hold has none and is left out, as a join would.
WITH pieces AS MATERIALIZED (
  SELECT DISTINCT k.book_id, cai.analysis_run_id, cai.corpus_id, p.unit_id,
         (SELECT su.start_offset FROM source_material_units su
           WHERE su.owner_id = cai.owner_id AND su.source_material_id = cai.source_material_id
             AND su.snapshot_id = cai.snapshot_id AND su.unit_id = p.unit_id) AS unit_start,
         p.span_start, p.span_end
    FROM read_spans s
    JOIN document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
    JOIN current_analysis_identity cai ON cai.owner_id = k.owner_id AND cai.book_id = k.book_id
    JOIN read_span_placements p ON p.read_span_id = s.id
     AND p.reason IS NULL
     AND p.analysis_run_id = cai.analysis_run_id
     AND p.corpus_id = cai.corpus_id
   WHERE s.owner_id = sqlc.arg('owner')::uuid
     AND k.book_id = ANY(sqlc.arg('books')::uuid[])
)
SELECT p.book_id::text AS book_id,
       cs.unit_id::text AS unit_id,
       p.unit_start::bigint AS unit_start_offset,
       cs.start_offset::bigint AS sentence_start,
       cs.end_offset::bigint AS sentence_end
  FROM pieces p
  JOIN corpus_sentences cs ON cs.owner_id = sqlc.arg('owner')::uuid
   AND cs.analysis_run_id = p.analysis_run_id AND cs.corpus_id = p.corpus_id
   AND cs.unit_id = p.unit_id
   AND cs.start_offset <= p.span_end AND cs.end_offset >= p.span_start
 WHERE p.unit_start IS NOT NULL
 GROUP BY p.book_id, cs.unit_id, p.unit_start, cs.start_offset, cs.end_offset
 ORDER BY p.book_id, cs.unit_id, cs.start_offset;
