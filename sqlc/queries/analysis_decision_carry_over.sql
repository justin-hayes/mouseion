-- Decision carry-over across an Analysis update (ADR 0126): the Book's Lemma
-- corrections and Occurrence exclusions move onto identical tokens of the run
-- being published, and the outcome is recorded for /jobs.

-- name: DecisionCarryOverPreviousRun :one
-- The Book's previous current analysis, when it differs from the new run and
-- shares its content revision and extracted-unit snapshot. A Source structure
-- update (ADR 0103) adopts a new snapshot under the same content revision, and
-- a changed source has a new revision; both carry nothing.
SELECT p.analysis_run_id
FROM book_current_analyses p
JOIN analysis_runs previous ON previous.owner_id = p.owner_id AND previous.id = p.analysis_run_id
JOIN analysis_runs next ON next.owner_id = p.owner_id AND next.id = sqlc.arg(new_analysis_run_id)::uuid
WHERE p.owner_id = sqlc.arg(owner_id)::uuid
  AND p.book_id = sqlc.arg(book_id)::uuid
  AND p.analysis_run_id <> next.id
  AND previous.content_revision_id = next.content_revision_id
  AND previous.snapshot_id = next.snapshot_id;

-- name: DecisionCarryOverIdenticalTokens :one
-- A token is identical when its source document, offset span, surface and source
-- (raw) lemma all match; UPOS and morphology are deliberately not compared. A
-- correction whose lemma the new token already has is not copied but counts as
-- carried over ("absorbed"). A decision addresses its span's first word (ADR
-- 0150: the words of a Multiword token share its span), so tokens with an
-- earlier token in the same span are skipped.
WITH matched AS (
	SELECT DISTINCT ON (o.source_document_id, o.start_offset, o.end_offset)
	       o.source_document_id, o.start_offset, o.end_offset, o.excluded, o.canonical_lemma,
	       o.normalization_profile, o.normalization_version,
	       nt.canonical_lemma AS new_canonical_lemma
	FROM occurrence_lemma_corrections o
	JOIN corpus_sentences os ON os.owner_id=o.owner_id AND os.analysis_run_id=o.analysis_run_id AND os.unit_id=o.source_document_id
	JOIN corpus_tokens ot ON ot.owner_id=os.owner_id AND ot.analysis_run_id=os.analysis_run_id AND ot.sentence_ordinal=os.sentence_ordinal
	 AND ot.start_offset=o.start_offset AND ot.end_offset=o.end_offset
	JOIN corpus_sentences ns ON ns.owner_id=o.owner_id AND ns.analysis_run_id=sqlc.arg(new_analysis_run_id)::uuid AND ns.unit_id=o.source_document_id
	JOIN corpus_tokens nt ON nt.owner_id=ns.owner_id AND nt.analysis_run_id=ns.analysis_run_id AND nt.sentence_ordinal=ns.sentence_ordinal
	 AND nt.start_offset=o.start_offset AND nt.end_offset=o.end_offset
	 AND nt.surface=ot.surface AND nt.raw_lemma=ot.raw_lemma
	 AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
	  WHERE dw.analysis_run_id=ot.analysis_run_id AND dw.sentence_ordinal=ot.sentence_ordinal
	   AND dw.owner_id=ot.owner_id AND dw.corpus_id=ot.corpus_id
	   AND dw.start_offset=ot.start_offset AND dw.end_offset=ot.end_offset
	   AND dw.token_ordinal<ot.token_ordinal)
	 AND NOT EXISTS (SELECT 1 FROM corpus_tokens dw
	  WHERE dw.analysis_run_id=nt.analysis_run_id AND dw.sentence_ordinal=nt.sentence_ordinal
	   AND dw.owner_id=nt.owner_id AND dw.corpus_id=nt.corpus_id
	   AND dw.start_offset=nt.start_offset AND dw.end_offset=nt.end_offset
	   AND dw.token_ordinal<nt.token_ordinal)
	WHERE o.owner_id=sqlc.arg(owner_id)::uuid AND o.book_id=sqlc.arg(book_id)::uuid AND o.analysis_run_id=sqlc.arg(previous_analysis_run_id)::uuid
	ORDER BY o.source_document_id, o.start_offset, o.end_offset, nt.sentence_ordinal, nt.token_ordinal
), inserted AS (
	INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
	SELECT sqlc.arg(owner_id)::uuid,sqlc.arg(book_id)::uuid,sqlc.arg(corpus_id)::uuid,sqlc.arg(new_analysis_run_id)::uuid,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded
	FROM matched
	WHERE excluded OR canonical_lemma IS DISTINCT FROM new_canonical_lemma
	ON CONFLICT DO NOTHING
	RETURNING 1
)
SELECT (SELECT count(*) FROM inserted) AS copied,
       (SELECT count(*) FROM matched WHERE NOT excluded AND canonical_lemma IS NOT DISTINCT FROM new_canonical_lemma) AS absorbed,
       (SELECT count(*) FROM occurrence_lemma_corrections WHERE owner_id=sqlc.arg(owner_id)::uuid AND book_id=sqlc.arg(book_id)::uuid AND analysis_run_id=sqlc.arg(previous_analysis_run_id)::uuid) AS total;

-- name: DecisionCarryOverRecord :exec
-- Records the outcome for a published run, including 0 of 0, with the River job
-- that published it (zero means none did).
INSERT INTO analysis_decision_carry_overs(owner_id,book_id,analysis_run_id,previous_analysis_run_id,river_job_id,carried,total)
VALUES(
  sqlc.arg(owner_id)::uuid,
  sqlc.arg(book_id)::uuid,
  sqlc.arg(analysis_run_id)::uuid,
  sqlc.arg(previous_analysis_run_id)::uuid,
  NULLIF(sqlc.arg(river_job_id)::bigint, 0),
  sqlc.arg(carried)::int,
  sqlc.arg(total)::int
)
ON CONFLICT(owner_id,analysis_run_id) DO NOTHING;
