-- Concordance occurrence queries read from the shared occurrence model.

-- name: GetVocabularySentenceStudy :many
-- Raw analyzer token evidence for one sentence. Occurrence decisions are not
-- joined here: the caller attributes them only after proving uniqueness over
-- every persisted word the decision addresses (GetSentenceStudyDecisions).
SELECT COALESCE(t.surface, '')::text AS surface,
       COALESCE(t.raw_lemma, '')::text AS raw_lemma,
       COALESCE(t.upos, '')::text AS upos,
       COALESCE(t.dependency, '')::text AS dependency,
       COALESCE(t.head, 0)::bigint AS head,
       -- A token headed by an unprinted node is self-headed, so the join below
       -- would return the token itself. Its head_surface is empty instead.
       CASE WHEN t.head_unprinted_node IS NULL THEN COALESCE(h.surface, '') ELSE '' END::text AS head_surface,
       COALESCE(t.head_unprinted_node, '')::text AS head_unprinted_node,
       COALESCE(t.token_ordinal, -1)::bigint AS token_ordinal,
       COALESCE(t.start_offset, -1)::bigint AS start_offset,
       COALESCE(t.end_offset, -1)::bigint AS end_offset,
       COALESCE(t.morphology, '{}'::jsonb)::jsonb AS morphology,
       COALESCE(t.canonical_lemma, '')::text AS canonical_lemma,
       COALESCE(t.headword, '')::text AS headword,
       COALESCE(t.language, '')::text AS language,
       COALESCE(t.native_tag, '')::text AS native_tag,
       ar.syntax_state,
       COALESCE(ar.native_tag_scheme, '')::text AS native_tag_scheme,
       s.sentence_text,
       s.start_offset::bigint AS sentence_start_offset,
       s.end_offset::bigint AS sentence_end_offset,
       u.text AS unit_text,
       s.sentence_ordinal,
       sqlc.arg('target_ordinal')::bigint AS target_ordinal,
       s.unit_id,
       ca.source_material_id::text AS source_material_id,
       ca.snapshot_id::text AS snapshot_id,
       ca.book_id::text AS book_id,
       b.title AS book_title,
       u.title AS chapter_title,
       s.citations AS sentence_citations
  FROM current_analysis_identity ca
  JOIN analysis_runs ar ON ar.owner_id=ca.owner_id AND ar.id=ca.analysis_run_id
  JOIN books b ON b.owner_id=ca.owner_id AND b.id=ca.book_id
  JOIN corpus_sentences s ON s.owner_id=ca.owner_id AND s.analysis_run_id=ca.analysis_run_id
       AND s.corpus_id=ca.corpus_id AND s.unit_id=sqlc.arg('unit_id')
  LEFT JOIN corpus_tokens t ON t.owner_id=s.owner_id AND t.analysis_run_id=s.analysis_run_id
       AND t.corpus_id=s.corpus_id AND t.sentence_ordinal=s.sentence_ordinal
  JOIN source_material_units u ON u.owner_id=ca.owner_id AND u.source_material_id=ca.source_material_id
       AND u.snapshot_id=ca.snapshot_id AND u.unit_id=s.unit_id
  LEFT JOIN corpus_tokens h ON h.owner_id=t.owner_id AND h.language=t.language
       AND h.analysis_run_id=t.analysis_run_id AND h.corpus_id=t.corpus_id
       AND h.sentence_ordinal=t.sentence_ordinal AND h.token_ordinal=t.head
 WHERE ca.owner_id=sqlc.arg('owner') AND ca.book_id=sqlc.arg('book')
   AND ca.analysis_run_id=sqlc.arg('analysis_run') AND ca.corpus_id=sqlc.arg('corpus')
   AND s.sentence_ordinal=sqlc.arg('sentence_ordinal')
 ORDER BY t.token_ordinal;

-- name: GetSentenceStudyMultiwordTokens :many
-- The Multiword tokens of one sentence, in word order. Every syntax state can
-- carry them; an analysis from before they were stored has none.
SELECT m.first_word_ordinal,
       m.last_word_ordinal,
       m.written_form,
       m.start_offset,
       m.end_offset
  FROM corpus_multiword_tokens m
 WHERE m.owner_id=sqlc.arg('owner') AND m.analysis_run_id=sqlc.arg('analysis_run')
   AND m.corpus_id=sqlc.arg('corpus') AND m.sentence_ordinal=sqlc.arg('sentence_ordinal')
 ORDER BY m.first_word_ordinal;

-- name: GetSentenceStudyUnprintedNodes :many
-- The Unprinted syntax nodes of one sentence of a native_agdt run. A run of any
-- other syntax state stores none, and the caller does not ask.
SELECT n.source_id,
       n.dependency,
       n.head_token_ordinal,
       COALESCE(n.head_unprinted_node, '')::text AS head_unprinted_node
  FROM corpus_unprinted_syntax_nodes n
 WHERE n.owner_id=sqlc.arg('owner') AND n.analysis_run_id=sqlc.arg('analysis_run')
   AND n.corpus_id=sqlc.arg('corpus') AND n.sentence_ordinal=sqlc.arg('sentence_ordinal')
 ORDER BY n.source_id;

-- name: GetSentenceStudyConstructions :many
-- One sentence's Construction occurrences, read only when the run's marker
-- carries the current detector version. No marker, or an older one, returns no
-- rows.
SELECT c.construction_id,
       COALESCE(c.subtype_id, '')::text AS subtype_id,
       c.anchor_token_ordinal,
       c.extent_token_ordinals::bigint[] AS extent_token_ordinals
  FROM construction_occurrences c
  JOIN construction_run_markers m ON m.analysis_run_id=c.analysis_run_id
       AND m.owner_id=c.owner_id AND m.detector_version=sqlc.arg('detector_version')
 WHERE c.owner_id=sqlc.arg('owner') AND c.analysis_run_id=sqlc.arg('analysis_run')
   AND c.corpus_id=sqlc.arg('corpus') AND c.sentence_ordinal=sqlc.arg('sentence_ordinal')
 ORDER BY c.extent_token_ordinals[1], c.anchor_token_ordinal, c.construction_id;

-- name: GetSentenceStudyDecisions :many
-- Stored occurrence decisions addressing the selected sentence, each with the
-- number of persisted analyzed words its exact owner/Book/analysis/
-- source-document/span addresses and the token ordinal of the addressed word.
-- The words of a Multiword token share its span; a decision on that span
-- addresses only the span's first word (ADR 0150), so the words count one.
-- The count spans the whole addressed scope, not just the selected sentence,
-- so a filtered-away sibling still proves the decision is not unique. The
-- decision is attributed only when this count is exactly one and the addressed
-- word is in the selected sentence.
SELECT d.start_offset::bigint AS start_offset,
       d.end_offset::bigint AS end_offset,
       COALESCE(d.canonical_lemma, '')::text AS canonical_lemma,
       d.excluded::boolean AS excluded,
       (SELECT count(*)
          FROM corpus_tokens w
          JOIN corpus_sentences ws ON ws.owner_id=w.owner_id
            AND ws.analysis_run_id=w.analysis_run_id AND ws.corpus_id=w.corpus_id
            AND ws.sentence_ordinal=w.sentence_ordinal
         WHERE w.owner_id=d.owner_id AND w.analysis_run_id=d.analysis_run_id
           AND w.corpus_id=d.corpus_id AND ws.unit_id=d.source_document_id
           AND w.start_offset=d.start_offset AND w.end_offset=d.end_offset
           -- A decision on a shared span applies to its first word only (ADR 0150).
           AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
             WHERE dw.analysis_run_id = w.analysis_run_id AND dw.sentence_ordinal = w.sentence_ordinal
               AND dw.owner_id = w.owner_id AND dw.corpus_id = w.corpus_id
               AND dw.start_offset = w.start_offset AND dw.end_offset = w.end_offset
               AND dw.token_ordinal < w.token_ordinal))::bigint AS addressed_words,
       COALESCE((SELECT min(w.token_ordinal)
          FROM corpus_tokens w
          JOIN corpus_sentences ws ON ws.owner_id=w.owner_id
            AND ws.analysis_run_id=w.analysis_run_id AND ws.corpus_id=w.corpus_id
            AND ws.sentence_ordinal=w.sentence_ordinal
         WHERE w.owner_id=d.owner_id AND w.analysis_run_id=d.analysis_run_id
           AND w.corpus_id=d.corpus_id AND ws.unit_id=d.source_document_id
           AND w.start_offset=d.start_offset AND w.end_offset=d.end_offset
           -- A decision on a shared span applies to its first word only (ADR 0150).
           AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
             WHERE dw.analysis_run_id = w.analysis_run_id AND dw.sentence_ordinal = w.sentence_ordinal
               AND dw.owner_id = w.owner_id AND dw.corpus_id = w.corpus_id
               AND dw.start_offset = w.start_offset AND dw.end_offset = w.end_offset
               AND dw.token_ordinal < w.token_ordinal)), -1)::bigint AS word_ordinal,
       -- A correction stores only the lemma key, so its citation form is the
       -- headword of any analyzed word of the owner, in the sentence's
       -- language, that carries the same key. Empty when none does, or for an
       -- exclusion.
       COALESCE(
         (SELECT x.headword FROM corpus_tokens x
           WHERE x.owner_id=d.owner_id AND x.language=sqlc.arg('language')::text
             AND x.canonical_lemma=d.canonical_lemma
             AND x.headword IS NOT NULL AND x.headword <> ''
           ORDER BY x.headword LIMIT 1),
         '')::text AS headword
  FROM occurrence_lemma_corrections d
 WHERE d.owner_id=sqlc.arg('owner') AND d.book_id=sqlc.arg('book')
   AND d.analysis_run_id=sqlc.arg('analysis_run') AND d.corpus_id=sqlc.arg('corpus')
   AND d.source_document_id=sqlc.arg('unit_id')
   AND d.start_offset >= sqlc.arg('sentence_start')::bigint
   AND d.end_offset <= sqlc.arg('sentence_end')::bigint
 ORDER BY d.start_offset, d.end_offset;

-- name: ListVocabularyConcordance :many
-- One page of the concordance_occurrences model, read selectively (#2595).
-- Filtering the view's output joins and sorts the whole corpus before the
-- lemma or form filter applies. This query states the view's eligibility over
-- the base tables instead, in fenced stages whose plans stay small even when
-- the planner has no statistics (small tables such as analysis_runs are never
-- auto-analyzed, so each looks like one row):
--   candidates  token keys that can match: the indexed analyzer lemma, the
--               decisions that name the lemma, or one pass over the owner's
--               tokens for a form. Each branch is gated by the match mode, so
--               a cached generic plan never runs another mode's branches.
--   located     each candidate's sentence, giving its unit.
--   eligible    the owner's current analyses of chosen-language Books.
--   current     candidates in an eligible analysis, with their Book.
--   matched     the candidate's current-snapshot unit and occurrence
--               decision, the filter, and one word per written token.
--   scoped      one row per match.
--   forms       the forms a lemma is found in, with their counts.
--   chosen      scoped under the form filter, with how many sit in a table of
--               contents.
--   ranked      the order and page of the chosen matches outside a table of
--               contents, as narrow rows.
--   (final)     the page's at most 27 rows fetch the wide text.
-- Each stage joins one relation to the previous stage. Later stages restrict
-- big and unit tables only through join keys, never a literal owner, so the
-- planner cannot mistake them for one row and rescan the candidates per row.
-- Eligibility is the Corpus: current analyses of chosen-language Books that are
-- active members of My Books, Read Books included (ADR 0136 §2). A removed Book
-- is not searched. The concordance_occurrences view (whose migration is
-- immutable) does not state the membership, so it is wider than the lookups.
-- The same eligibility is stated three times: in the concordance_occurrences
-- view, here across located, eligible, current
-- and the units join in matched, and in ConcordanceLemmaEvidenced. Change all
-- three together; TestConcordanceLookupMatchesTheOccurrenceView compares them.
WITH candidates AS MATERIALIZED (
  SELECT t.owner_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.start_offset, t.end_offset, t.surface, t.search_key
    FROM corpus_tokens t
   WHERE sqlc.arg('match')::text = 'lemma'
     AND t.owner_id = sqlc.arg('owner')::uuid AND t.language = sqlc.arg('language')::text
     AND t.canonical_lemma = sqlc.arg('term')::text
     AND (sqlc.arg('upos')::text = '' OR t.upos = sqlc.arg('upos')::text)
  UNION ALL
  -- A learner decision can attribute an occurrence to the lemma although its
  -- analyzer lemma differs. Decisions are few, so start from them; the
  -- analyzer-lemma branch above already holds every other occurrence.
  SELECT DISTINCT t.owner_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.start_offset, t.end_offset, t.surface, t.search_key
    FROM occurrence_lemma_corrections dc
    JOIN corpus_sentences ds ON ds.analysis_run_id = dc.analysis_run_id
      AND ds.owner_id = dc.owner_id AND ds.corpus_id = dc.corpus_id
      AND ds.unit_id = dc.source_document_id
    JOIN corpus_tokens t ON t.analysis_run_id = ds.analysis_run_id
      AND t.sentence_ordinal = ds.sentence_ordinal AND t.owner_id = ds.owner_id
      AND t.corpus_id = ds.corpus_id
      AND t.start_offset = dc.start_offset AND t.end_offset = dc.end_offset
      -- A decision on a shared span applies to its first word only (ADR 0150).
      AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
        WHERE dw.analysis_run_id = t.analysis_run_id AND dw.sentence_ordinal = t.sentence_ordinal
          AND dw.owner_id = t.owner_id AND dw.corpus_id = t.corpus_id
          AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
          AND dw.token_ordinal < t.token_ordinal)
   WHERE sqlc.arg('match')::text = 'lemma'
     AND dc.owner_id = sqlc.arg('owner')::uuid AND dc.canonical_lemma = sqlc.arg('term')::text
     AND t.language = sqlc.arg('language')::text
     AND t.canonical_lemma <> sqlc.arg('term')::text
     AND (sqlc.arg('upos')::text = '' OR t.upos = sqlc.arg('upos')::text)
  UNION ALL
  SELECT t.owner_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.start_offset, t.end_offset, t.surface, t.search_key
    FROM corpus_tokens t
   WHERE sqlc.arg('match')::text = 'form'
     AND t.owner_id = sqlc.arg('owner')::uuid AND t.language = sqlc.arg('language')::text
     -- A dedicated-profile language (the Go side's DedicatedProfileLanguage)
     -- matches its stored Go-computed ancient-greek/1 search key, never SQL
     -- lower(), so NFC/NFD, case and final-sigma variants unify while
     -- accents stay significant. Every other language keeps today's
     -- case-and-final-sigma form matching.
     AND ((sqlc.arg('form_on_key')::boolean AND t.search_key = sqlc.arg('term')::text)
       OR (NOT sqlc.arg('form_on_key')::boolean
           AND translate(lower(t.surface), 'ς', 'σ') = sqlc.arg('term')::text))
     -- A word inside a Multiword token (dem in zum) is not written on its own:
     -- the written-form branch below finds the token instead.
     AND NOT EXISTS (
       SELECT 1 FROM corpus_multiword_tokens w
        WHERE w.owner_id = t.owner_id AND w.analysis_run_id = t.analysis_run_id
          AND w.corpus_id = t.corpus_id AND w.sentence_ordinal = t.sentence_ordinal
          AND t.token_ordinal BETWEEN w.first_word_ordinal AND w.last_word_ordinal)
  UNION ALL
  -- A Multiword token's written form (zum) is no word's surface: its words
  -- (zu, dem) carry their own. A written-form query starts at the token's
  -- first word, which shares the written token's span. Dedicated-profile
  -- languages have no Multiword tokens, and their stored search key is
  -- word-level.
  SELECT t.owner_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
         t.canonical_lemma, t.start_offset, t.end_offset, t.surface, t.search_key
    FROM corpus_multiword_tokens m
    JOIN corpus_tokens t ON t.owner_id = m.owner_id AND t.analysis_run_id = m.analysis_run_id
      AND t.corpus_id = m.corpus_id AND t.sentence_ordinal = m.sentence_ordinal
      AND t.token_ordinal = m.first_word_ordinal
   WHERE sqlc.arg('match')::text = 'form' AND NOT sqlc.arg('form_on_key')::boolean
     AND m.owner_id = sqlc.arg('owner')::uuid AND t.language = sqlc.arg('language')::text
     AND translate(lower(m.written_form), 'ς', 'σ') = sqlc.arg('term')::text
),
located AS MATERIALIZED (
  SELECT c.*, s.unit_id
    FROM candidates c
    JOIN corpus_sentences s ON s.analysis_run_id = c.analysis_run_id
      AND s.sentence_ordinal = c.sentence_ordinal
      AND s.owner_id = c.owner_id AND s.corpus_id = c.corpus_id
),
eligible AS MATERIALIZED (
  SELECT ca.owner_id, ca.analysis_run_id, ca.corpus_id, ca.book_id,
         ca.source_material_id, ca.snapshot_id, b.title AS book_title
    FROM current_analysis_identity ca
    JOIN books b ON b.owner_id = ca.owner_id AND b.id = ca.book_id
      AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text
    JOIN book_membership bm ON bm.owner_id = ca.owner_id AND bm.book_id = ca.book_id AND bm.state = 'active'
   WHERE ca.owner_id = sqlc.arg('owner')::uuid
),
current AS MATERIALIZED (
  SELECT l.*, e.book_id, e.source_material_id, e.snapshot_id, e.book_title
    FROM located l
    JOIN eligible e ON e.owner_id = l.owner_id
      AND e.analysis_run_id = l.analysis_run_id AND e.corpus_id = l.corpus_id
),
matched AS MATERIALIZED (
  SELECT c.analysis_run_id, c.corpus_id, c.sentence_ordinal, c.token_ordinal,
         c.book_id, c.source_material_id, c.snapshot_id, c.book_title,
         c.unit_id, u.unit_order,
         -- A unit the EPUB's own landmarks name as its table of contents holds
         -- navigation, not prose: its matches are counted, never listed. The
         -- test is hasLandmark's in Go (trimmed, case-insensitive).
         -- A unit stored without landmarks holds JSON null, not an array.
         CASE WHEN jsonb_typeof(u.landmark_types) = 'array' THEN EXISTS (
                SELECT 1 FROM jsonb_array_elements_text(u.landmark_types) AS lt(value)
                 WHERE lower(btrim(lt.value)) = 'toc') ELSE false END AS in_toc,
         d.canonical_lemma AS decision_lemma, d.excluded AS decision_excluded,
         -- What a form filter and the forms found compare: the same key the
         -- form lookup matches on, and the written surface shown for it.
         CASE WHEN sqlc.arg('form_on_key')::boolean THEN c.search_key
              ELSE translate(lower(c.surface), 'ς', 'σ') END AS form_key,
         c.surface AS form_surface,
         -- A written token holding several matching words is one match: its
         -- words rank by ordinal and only the first stays (#3051).
         row_number() OVER (
           PARTITION BY c.analysis_run_id, c.sentence_ordinal,
                        COALESCE(m.first_word_ordinal, c.token_ordinal)
           ORDER BY c.token_ordinal) AS word_rank
    FROM current c
    JOIN source_material_units u ON u.owner_id = c.owner_id
      AND u.source_material_id = c.source_material_id
      AND u.snapshot_id = c.snapshot_id AND u.unit_id = c.unit_id
    LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = c.owner_id
      AND d.book_id = c.book_id AND d.corpus_id = c.corpus_id
      AND d.analysis_run_id = c.analysis_run_id AND d.source_document_id = c.unit_id
      AND d.start_offset = c.start_offset AND d.end_offset = c.end_offset
      -- A decision on a shared span applies to its first word only (ADR 0150).
      AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
        WHERE dw.analysis_run_id = c.analysis_run_id AND dw.sentence_ordinal = c.sentence_ordinal
          AND dw.owner_id = c.owner_id AND dw.corpus_id = c.corpus_id
          AND dw.start_offset = c.start_offset AND dw.end_offset = c.end_offset
          AND dw.token_ordinal < c.token_ordinal)
    LEFT JOIN corpus_multiword_tokens m ON m.owner_id = c.owner_id
      AND m.analysis_run_id = c.analysis_run_id AND m.corpus_id = c.corpus_id
      AND m.sentence_ordinal = c.sentence_ordinal
      AND c.token_ordinal BETWEEN m.first_word_ordinal AND m.last_word_ordinal
   WHERE NOT COALESCE(d.excluded, false)
     AND (sqlc.arg('match')::text <> 'lemma'
       OR COALESCE(d.canonical_lemma, c.canonical_lemma) = sqlc.arg('term')::text)
     -- Read by you (spec #3101) narrows the matched set before paging, so the
     -- page, the next-page probe and the priority state all read the same
     -- filtered set. It keeps only occurrences with at least one Encounter.
     -- The Go reader works those out with the same effective-identity path as
     -- the rest of the word list (ADR 0087 keeps that rule out of SQL) and
     -- passes their exact occurrence keys; membership is the whole filter.
     AND (NOT sqlc.arg('read_by_you')::boolean OR (
       c.book_id::text || chr(31) || c.unit_id || chr(31) || c.start_offset::text
         || chr(31) || c.end_offset::text
     ) = ANY(sqlc.arg('read_occurrences')::text[]))
),
scoped AS MATERIALIZED (
  -- One row per match, before any form filter or table-of-contents cut.
  SELECT x.analysis_run_id, x.corpus_id, x.sentence_ordinal, x.token_ordinal,
         x.book_id, x.source_material_id, x.snapshot_id, x.book_title,
         x.unit_id, x.unit_order, x.in_toc, x.form_key, x.form_surface,
         x.decision_lemma, x.decision_excluded
    FROM matched x
   WHERE x.word_rank = 1
),
forms AS MATERIALIZED (
  -- The forms a lemma is found in, each as the way it is most often written,
  -- most frequent first, over the visible
  -- matches of the whole lookup, never narrowed by the form filter itself.
  SELECT jsonb_agg(jsonb_build_object('form', f.form, 'count', f.matches)
                   ORDER BY f.matches DESC, f.form) AS forms
    FROM (SELECT mode() WITHIN GROUP (ORDER BY x.form_surface) AS form, count(*) AS matches
            FROM scoped x
           WHERE sqlc.arg('match')::text = 'lemma' AND NOT x.in_toc
           GROUP BY x.form_key) f
),
chosen AS MATERIALIZED (
  -- The form filter, then how many of the chosen matches sit in a table of
  -- contents, computed before those rows are dropped and the page is cut.
  SELECT x.analysis_run_id, x.corpus_id, x.sentence_ordinal, x.token_ordinal,
         x.book_id, x.source_material_id, x.snapshot_id, x.book_title,
         x.unit_id, x.unit_order, x.in_toc, x.form_key,
         x.decision_lemma, x.decision_excluded,
         count(*) FILTER (WHERE x.in_toc) OVER () AS toc_hidden
    FROM scoped x
   WHERE sqlc.arg('form')::text = '' OR x.form_key = sqlc.arg('form')::text
),
ranked AS MATERIALIZED (
  SELECT x.analysis_run_id, x.corpus_id, x.sentence_ordinal, x.token_ordinal,
         x.book_id, x.source_material_id, x.snapshot_id, x.book_title,
         x.unit_id, x.unit_order, x.decision_lemma, x.decision_excluded, x.toc_hidden,
         -- Computed over the whole visible set, before paging.
         COALESCE(bool_or(x.book_id::text = sqlc.arg('priority_book')::text) OVER (), false) AS priority_matched
    FROM chosen x
   WHERE NOT x.in_toc
   ORDER BY (x.book_id::text = sqlc.arg('priority_book')::text) DESC,
            lower(x.book_title), x.book_title, x.book_id::text,
            x.unit_order, x.sentence_ordinal, x.token_ordinal
   -- The caller starts one row early on later pages and reads one row past
   -- the page: the first row decides "continued", the last decides "next".
   LIMIT 27 OFFSET sqlc.arg('offset')::bigint
)
SELECT t.surface,
       t.canonical_lemma,
       t.upos,
       t.dependency,
       t.head AS head_ordinal,
       head.surface AS head_surface,
       s.sentence_text,
       (t.start_offset - s.start_offset)::bigint AS sentence_start_offset,
       (t.end_offset - s.start_offset)::bigint AS sentence_end_offset,
       t.start_offset AS unit_start_offset,
       t.end_offset AS unit_end_offset,
       (u.start_offset + t.start_offset)::bigint AS book_start_offset,
       (u.start_offset + t.end_offset)::bigint AS book_end_offset,
       r.book_id::text AS book_id,
       r.book_title,
       r.source_material_id::text AS source_material_id,
       r.analysis_run_id::text AS analysis_run_id,
       r.corpus_id::text AS corpus_id,
       r.unit_id,
       u.title AS chapter_title,
       s.citations AS sentence_citations,
       r.unit_order,
       r.sentence_ordinal,
       r.token_ordinal,
       r.snapshot_id::text AS snapshot_id,
       -- The sentence's exact unit text and unit-relative range let Go derive
       -- speaker restrictions and quiet attribution from the same snapshot's
       -- role spans. SQL never decides either itself.
       u.text AS unit_text,
       s.start_offset::bigint AS sentence_unit_start_offset,
       s.end_offset::bigint AS sentence_unit_end_offset,
       t.raw_lemma,
       t.lexical_discriminator::text AS lexical_discriminator,
       COALESCE(t.headword, '')::text AS headword,
       COALESCE(r.decision_lemma, t.canonical_lemma)::text AS effective_lemma,
       (r.decision_lemma IS NOT NULL AND NOT COALESCE(r.decision_excluded, false))::boolean AS corrected,
       COALESCE(r.decision_excluded, false)::boolean AS excluded,
       r.priority_matched::boolean AS priority_matched,
       r.toc_hidden::bigint AS toc_hidden,
       (SELECT forms FROM forms)::jsonb AS forms
  FROM ranked r
  JOIN corpus_tokens t ON t.analysis_run_id = r.analysis_run_id
    AND t.sentence_ordinal = r.sentence_ordinal AND t.token_ordinal = r.token_ordinal
  JOIN corpus_sentences s ON s.analysis_run_id = r.analysis_run_id
    AND s.sentence_ordinal = r.sentence_ordinal
  JOIN source_material_units u ON u.owner_id = t.owner_id
    AND u.source_material_id = r.source_material_id
    AND u.snapshot_id = r.snapshot_id AND u.unit_id = r.unit_id
  LEFT JOIN corpus_tokens head ON head.owner_id = t.owner_id AND head.language = t.language
    AND head.analysis_run_id = t.analysis_run_id AND head.corpus_id = t.corpus_id
    AND head.sentence_ordinal = t.sentence_ordinal AND head.token_ordinal = t.head
 ORDER BY (r.book_id::text = sqlc.arg('priority_book')::text) DESC,
          lower(r.book_title), r.book_title, r.book_id::text,
          r.unit_order, r.sentence_ordinal, r.token_ordinal;

-- name: GetConcordancePriorityBook :one
-- An owned Book in the study language, with whether it has a current analysis
-- that can contribute occurrences.
SELECT b.title,
       EXISTS (SELECT 1 FROM current_analysis_identity ca
                WHERE ca.owner_id=b.owner_id AND ca.book_id=b.id)::boolean AS analyzed
  FROM books b
 WHERE b.owner_id=sqlc.arg('owner') AND b.id=sqlc.arg('book')
   AND b.language_state='chosen' AND b.language_tag=sqlc.arg('language');

-- name: ConcordanceLemmaEvidenced :one
-- A lemma is recognized only from non-excluded effective identities in the
-- eligible owner/language corpus, across every evidenced part of speech.
-- concordance_occurrences' eligibility is stated over the base tables and
-- entered through the term (the indexed analyzer lemma, or a decision that
-- names it), so a term that is not a lemma never reads the whole corpus
-- (#2595). Keep the eligibility identical to the concordance_occurrences view
-- and to ListVocabularyConcordance's located, eligible, current and matched stages.
-- The decision branch omits the listing's DISTINCT and analyzer-lemma
-- exclusion: a duplicate cannot change EXISTS.
SELECT EXISTS (
  SELECT 1
    FROM (SELECT t.owner_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
                 t.canonical_lemma, t.start_offset, t.end_offset
            FROM corpus_tokens t
           WHERE t.owner_id = sqlc.arg('owner')::uuid AND t.language = sqlc.arg('language')::text
             AND t.canonical_lemma = sqlc.arg('term')::text
          UNION ALL
          SELECT t.owner_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
                 t.canonical_lemma, t.start_offset, t.end_offset
            FROM occurrence_lemma_corrections dc
            JOIN corpus_sentences ds ON ds.analysis_run_id = dc.analysis_run_id
              AND ds.owner_id = dc.owner_id AND ds.corpus_id = dc.corpus_id
              AND ds.unit_id = dc.source_document_id
            JOIN corpus_tokens t ON t.analysis_run_id = ds.analysis_run_id
              AND t.sentence_ordinal = ds.sentence_ordinal AND t.owner_id = ds.owner_id
              AND t.corpus_id = ds.corpus_id
              AND t.start_offset = dc.start_offset AND t.end_offset = dc.end_offset
              -- A decision on a shared span applies to its first word only (ADR 0150).
              AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
                WHERE dw.analysis_run_id = t.analysis_run_id AND dw.sentence_ordinal = t.sentence_ordinal
                  AND dw.owner_id = t.owner_id AND dw.corpus_id = t.corpus_id
                  AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
                  AND dw.token_ordinal < t.token_ordinal)
           WHERE dc.owner_id = sqlc.arg('owner')::uuid AND dc.canonical_lemma = sqlc.arg('term')::text
             AND t.language = sqlc.arg('language')::text) c
    JOIN corpus_sentences s ON s.analysis_run_id = c.analysis_run_id
      AND s.sentence_ordinal = c.sentence_ordinal
      AND s.owner_id = sqlc.arg('owner')::uuid AND s.corpus_id = c.corpus_id
    JOIN current_analysis_identity ca ON ca.owner_id = s.owner_id
      AND ca.analysis_run_id = c.analysis_run_id AND ca.corpus_id = c.corpus_id
    JOIN books b ON b.owner_id = ca.owner_id AND b.id = ca.book_id
      AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text
    JOIN book_membership bm ON bm.owner_id = ca.owner_id AND bm.book_id = ca.book_id AND bm.state = 'active'
    LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = ca.owner_id
      AND d.book_id = ca.book_id AND d.corpus_id = c.corpus_id
      AND d.analysis_run_id = c.analysis_run_id AND d.source_document_id = s.unit_id
      AND d.start_offset = c.start_offset AND d.end_offset = c.end_offset
      -- A decision on a shared span applies to its first word only (ADR 0150).
      AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
        WHERE dw.analysis_run_id = c.analysis_run_id AND dw.sentence_ordinal = c.sentence_ordinal
          AND dw.owner_id = c.owner_id AND dw.corpus_id = c.corpus_id
          AND dw.start_offset = c.start_offset AND dw.end_offset = c.end_offset
          AND dw.token_ordinal < c.token_ordinal)
   WHERE NOT COALESCE(d.excluded, false)
     AND COALESCE(d.canonical_lemma, c.canonical_lemma) = sqlc.arg('term')::text
     AND EXISTS (
       SELECT 1
         FROM source_material_units u
        WHERE u.owner_id = ca.owner_id AND u.source_material_id = ca.source_material_id
          AND u.snapshot_id = ca.snapshot_id AND u.unit_id = s.unit_id
       -- Keep this check correlated to the exact sentence and snapshot.
       -- Flattening it lets the planner pair every candidate with every
       -- unit in the snapshot before finding the candidate's sentence.
       OFFSET 0
     )
)::boolean AS evidenced;

-- name: GetConstructionOrigin :one
-- The origin occurrence of a construction lookup (ADR 0125): the owner's run
-- (current or historical), the Book it analysed, the sentence and anchor word
-- the lookup came from, and the Work and author of the Book's Reading unit.
-- Only result rows must come from current analyses; the origin may not. No row
-- means the run is not the owner's, the Book is not a chosen-language Book
-- whose Reading unit has a Work, or the sentence or word does not exist, so the
-- caller sends the safe restart. current says whether the run is still the
-- Book's current analysis: Sentence study reads only those, so a historical
-- origin has no sentence to link back to.
SELECT sm.book_id::text AS book_id,
       b.title AS book_title,
       r.corpus_id::text AS corpus_id,
       s.unit_id,
       t.surface AS anchor_surface,
       COALESCE(d.canonical_lemma, t.canonical_lemma)::text AS anchor_lemma,
       -- The citation form of the effective lemma: the anchor's own headword
       -- unless a correction replaced the lemma, else the headword of any
       -- analyzed word of the owner that carries the same lemma key.
       COALESCE(
         CASE WHEN d.canonical_lemma IS NULL THEN NULLIF(t.headword, '') END,
         (SELECT x.headword FROM corpus_tokens x
           WHERE x.owner_id = r.owner_id AND x.language = t.language
             AND x.canonical_lemma = COALESCE(d.canonical_lemma, t.canonical_lemma) AND x.headword IS NOT NULL AND x.headword <> ''
           ORDER BY x.headword LIMIT 1),
         '')::text AS anchor_headword,
       w.id::text AS work_id,
       w.title AS work_title,
       w.author AS author,
       EXISTS (SELECT 1 FROM current_analysis_identity ca
                WHERE ca.owner_id = r.owner_id AND ca.analysis_run_id = r.id)::boolean AS current
  FROM analysis_runs r
  JOIN source_materials sm ON sm.owner_id = r.owner_id AND sm.id = r.source_material_id
  JOIN books b ON b.owner_id = sm.owner_id AND b.id = sm.book_id
       AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text
  JOIN corpus_sentences s ON s.owner_id = r.owner_id AND s.analysis_run_id = r.id
       AND s.corpus_id = r.corpus_id AND s.sentence_ordinal = sqlc.arg('sentence_ordinal')::bigint
  JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.analysis_run_id = s.analysis_run_id
       AND t.corpus_id = s.corpus_id AND t.sentence_ordinal = s.sentence_ordinal
       AND t.token_ordinal = sqlc.arg('anchor_ordinal')::bigint
  LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = r.owner_id AND d.book_id = sm.book_id
       AND d.corpus_id = r.corpus_id AND d.analysis_run_id = r.id AND d.source_document_id = s.unit_id
       AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset AND NOT d.excluded
       -- A decision on a shared span applies to its first word only (ADR 0150).
       AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
         WHERE dw.analysis_run_id = t.analysis_run_id AND dw.sentence_ordinal = t.sentence_ordinal
           AND dw.owner_id = t.owner_id AND dw.corpus_id = t.corpus_id
           AND dw.start_offset = t.start_offset AND dw.end_offset = t.end_offset
           AND dw.token_ordinal < t.token_ordinal)
  JOIN book_reading_units bru ON bru.owner_id = sm.owner_id AND bru.book_id = sm.book_id
  JOIN reading_units ru ON ru.id = bru.reading_unit_id
  JOIN editions e ON e.id = ru.edition_id
  JOIN works w ON w.id = e.work_id
 WHERE r.owner_id = sqlc.arg('owner')::uuid
   AND r.id = sqlc.arg('analysis_run')::uuid
   AND sm.book_id = sqlc.arg('book')::uuid;

-- name: ListConstructionConcordance :many
-- One page of construction parallels (ADR 0125), read in fenced stages like
-- ListVocabularyConcordance:
--   candidates  the owner's rows for one construction and optional subtype,
--               without the origin occurrence.
--   eligible    the owner's current analyses of chosen-language Books whose
--               readiness marker carries the current detector version, with
--               each Book's Work and Reading unit. A run with no marker, or an
--               older one, contributes nothing.
--   ranked      candidates in an eligible run, their tier and order, paged.
--   (final)     the page's at most 27 rows fetch the wide text.
-- Eligibility matches the word lookups' (owner, chosen language, current
-- analysis identity, and the unit in the snapshot). Corrections and exclusions
-- are not read, unless the learner asks for "Only with {lemma}": then the
-- anchor's effective lemma (a correction's lemma, else the token's) must equal
-- the lemma key, and an anchor with an exclusion is dropped. Without a lemma
-- the decisions are never touched: detection ignores them.
-- Tiers: this_book is the origin Book, this_author is every Book whose Work's
-- author equals the origin Work's author exactly, other_authors the rest.
-- Order: this_author lists the origin Work first; then author, Work title,
-- Reading-unit order (constituent_book, then definition key), unit, sentence and
-- anchor.
WITH candidates AS MATERIALIZED (
  SELECT c.owner_id, c.corpus_id, c.analysis_run_id, c.sentence_ordinal, c.anchor_token_ordinal,
         c.construction_id, c.subtype_id, c.extent_token_ordinals
    FROM construction_occurrences c
   WHERE c.owner_id = sqlc.arg('owner')::uuid AND c.language = sqlc.arg('language')::text
     AND c.construction_id = sqlc.arg('construction')::text
     AND (sqlc.arg('subtype')::text = '' OR c.subtype_id = sqlc.arg('subtype')::text)
     AND NOT (c.analysis_run_id = sqlc.arg('origin_run')::uuid
              AND c.sentence_ordinal = sqlc.arg('origin_sentence')::bigint
              AND c.anchor_token_ordinal = sqlc.arg('origin_anchor')::bigint)
),
eligible AS MATERIALIZED (
  SELECT ca.owner_id, ca.analysis_run_id, ca.corpus_id, ca.book_id,
         ca.source_material_id, ca.snapshot_id, b.title AS book_title,
         w.id AS work_id, w.title AS work_title, w.author,
         ru.constituent_book, ru.definition_key
    FROM current_analysis_identity ca
    JOIN books b ON b.owner_id = ca.owner_id AND b.id = ca.book_id
      AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text
    JOIN book_membership bm ON bm.owner_id = ca.owner_id AND bm.book_id = ca.book_id AND bm.state = 'active'
    JOIN construction_run_markers m ON m.owner_id = ca.owner_id
      AND m.analysis_run_id = ca.analysis_run_id AND m.corpus_id = ca.corpus_id
      AND m.detector_version = sqlc.arg('detector_version')::integer
    JOIN book_reading_units bru ON bru.owner_id = ca.owner_id AND bru.book_id = ca.book_id
    JOIN reading_units ru ON ru.id = bru.reading_unit_id
    JOIN editions ed ON ed.id = ru.edition_id
    JOIN works w ON w.id = ed.work_id
   WHERE ca.owner_id = sqlc.arg('owner')::uuid
),
current AS MATERIALIZED (
  SELECT c.*, e.book_id, e.source_material_id, e.snapshot_id, e.book_title,
         e.work_id, e.work_title, e.author, e.constituent_book, e.definition_key,
         s.unit_id
    FROM candidates c
    JOIN eligible e ON e.owner_id = c.owner_id
      AND e.analysis_run_id = c.analysis_run_id AND e.corpus_id = c.corpus_id
    JOIN corpus_sentences s ON s.analysis_run_id = c.analysis_run_id
      AND s.sentence_ordinal = c.sentence_ordinal
      AND s.owner_id = c.owner_id AND s.corpus_id = c.corpus_id
   WHERE sqlc.arg('lemma')::text = ''
      OR EXISTS (
        SELECT 1
          FROM corpus_tokens a
          LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = c.owner_id
            AND d.book_id = e.book_id AND d.corpus_id = c.corpus_id
            AND d.analysis_run_id = c.analysis_run_id AND d.source_document_id = s.unit_id
            AND d.start_offset = a.start_offset AND d.end_offset = a.end_offset
            -- A decision on a shared span applies to its first word only (ADR 0150).
            AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
              WHERE dw.analysis_run_id = a.analysis_run_id AND dw.sentence_ordinal = a.sentence_ordinal
                AND dw.owner_id = a.owner_id AND dw.corpus_id = a.corpus_id
                AND dw.start_offset = a.start_offset AND dw.end_offset = a.end_offset
                AND dw.token_ordinal < a.token_ordinal)
         WHERE a.analysis_run_id = c.analysis_run_id AND a.sentence_ordinal = c.sentence_ordinal
           AND a.token_ordinal = c.anchor_token_ordinal
           AND a.owner_id = c.owner_id AND a.corpus_id = c.corpus_id
           AND NOT COALESCE(d.excluded, false)
           AND COALESCE(d.canonical_lemma, a.canonical_lemma) = sqlc.arg('lemma')::text)
),
ranked AS MATERIALIZED (
  SELECT c.analysis_run_id, c.corpus_id, c.sentence_ordinal, c.anchor_token_ordinal,
         c.construction_id, c.subtype_id, c.extent_token_ordinals,
         c.book_id, c.source_material_id, c.snapshot_id, c.book_title,
         c.unit_id, u.unit_order,
         CASE WHEN c.book_id = sqlc.arg('origin_book')::uuid THEN 'this_book'
              WHEN c.author = sqlc.arg('origin_author')::text THEN 'this_author'
              ELSE 'other_authors' END AS tier,
         ROW_NUMBER() OVER (ORDER BY
           (CASE WHEN c.book_id = sqlc.arg('origin_book')::uuid THEN 0
                 WHEN c.author = sqlc.arg('origin_author')::text THEN 1 ELSE 2 END),
           (CASE WHEN c.work_id = sqlc.arg('origin_work')::uuid THEN 0 ELSE 1 END),
           c.author, c.work_title, c.work_id::text,
           c.constituent_book NULLS FIRST, c.definition_key, c.book_id::text,
           u.unit_order, c.sentence_ordinal, c.anchor_token_ordinal) AS position
    FROM current c
    JOIN source_material_units u ON u.owner_id = c.owner_id
      AND u.source_material_id = c.source_material_id
      AND u.snapshot_id = c.snapshot_id AND u.unit_id = c.unit_id
   ORDER BY position
   -- The caller starts one row early on later pages and reads one row past the
   -- page: the first row decides "continued", the last decides "next".
   LIMIT 27 OFFSET sqlc.arg('offset')::bigint
)
SELECT r.tier::text AS tier,
       r.construction_id,
       COALESCE(r.subtype_id, '')::text AS subtype_id,
       r.extent_token_ordinals::bigint[] AS extent_token_ordinals,
       t.surface,
       t.canonical_lemma,
       t.upos,
       t.dependency,
       t.head AS head_ordinal,
       s.sentence_text,
       (t.start_offset - s.start_offset)::bigint AS sentence_start_offset,
       (t.end_offset - s.start_offset)::bigint AS sentence_end_offset,
       t.start_offset AS unit_start_offset,
       t.end_offset AS unit_end_offset,
       (u.start_offset + t.start_offset)::bigint AS book_start_offset,
       (u.start_offset + t.end_offset)::bigint AS book_end_offset,
       r.book_id::text AS book_id,
       r.book_title,
       r.source_material_id::text AS source_material_id,
       r.analysis_run_id::text AS analysis_run_id,
       r.corpus_id::text AS corpus_id,
       r.unit_id,
       u.title AS chapter_title,
       s.citations AS sentence_citations,
       r.unit_order,
       r.sentence_ordinal,
       r.anchor_token_ordinal AS token_ordinal,
       r.snapshot_id::text AS snapshot_id,
       u.text AS unit_text,
       s.start_offset::bigint AS sentence_unit_start_offset,
       s.end_offset::bigint AS sentence_unit_end_offset,
       COALESCE(t.headword, '')::text AS headword
  FROM ranked r
  JOIN corpus_tokens t ON t.analysis_run_id = r.analysis_run_id
    AND t.sentence_ordinal = r.sentence_ordinal AND t.token_ordinal = r.anchor_token_ordinal
  JOIN corpus_sentences s ON s.analysis_run_id = r.analysis_run_id
    AND s.sentence_ordinal = r.sentence_ordinal
  JOIN source_material_units u ON u.owner_id = t.owner_id
    AND u.source_material_id = r.source_material_id
    AND u.snapshot_id = r.snapshot_id AND u.unit_id = r.unit_id
 ORDER BY r.position;

-- name: ListConstructionSentenceWords :many
-- The analyzed words of one sentence with their unit offsets, for the extract
-- an expanded parallels row reprints.
SELECT t.token_ordinal, t.surface, t.start_offset::bigint AS start_offset, t.end_offset::bigint AS end_offset
  FROM corpus_tokens t
 WHERE t.owner_id = sqlc.arg('owner')::uuid AND t.analysis_run_id = sqlc.arg('analysis_run')::uuid
   AND t.corpus_id = sqlc.arg('corpus')::uuid AND t.sentence_ordinal = sqlc.arg('sentence_ordinal')::bigint
 ORDER BY t.token_ordinal;

-- name: ListConstructionUnsearchedBooks :many
-- The owner's chosen-language Books in the lookup language whose current
-- analysis has no construction evidence: an absent run (an older Greek import)
-- or a Stanza-path run. A native_agdt run is never listed, even when its marker
-- is behind: that is a rebuild, and it stays silent.
SELECT b.id::text AS book_id, b.title
  FROM current_analysis_identity ca
  JOIN books b ON b.owner_id = ca.owner_id AND b.id = ca.book_id
    AND b.language_state = 'chosen' AND b.language_tag = sqlc.arg('language')::text
  JOIN analysis_runs r ON r.owner_id = ca.owner_id AND r.id = ca.analysis_run_id
 WHERE ca.owner_id = sqlc.arg('owner')::uuid AND r.syntax_state <> 'native_agdt'
 ORDER BY lower(b.title), b.title, b.id::text;
