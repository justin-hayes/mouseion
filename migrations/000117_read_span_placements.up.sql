-- Read span placements (#3096, spec #3091, ADR 0152). Where a Read span sits in
-- the analysed text of the Book its Document digest is linked to. One row per
-- placed piece, and one row for a span that could not be placed, with the
-- reason. A placement belongs to one analysis run, so a span is pending when it
-- has no placement or only placements from an earlier run, as Lookup and
-- Highlight resolutions are.
--
-- A placed row names the analysis run, the corpus, the unit and the span in the
-- unit's stored text: code-point offsets, start inclusive and end exclusive,
-- with the precision each end was placed at (exact, unwrapped or element). An
-- unplaced row names its reason. no_analysis carries no analysis run because it
-- has none to record; another_file carries the run whose content revision does
-- not accept the span's Document digest (ADR 0149); the rest carry the run,
-- corpus and, when the spine item has one, the unit they were tried against.
--
-- Structural DDL only, no data backfill: every existing Read span is simply not
-- tried yet, and the placement job writes its rows. Forward-only in production
-- (ADR 0038, ADR 0070).
CREATE TABLE public.read_span_placements (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    read_span_id uuid NOT NULL,
    analysis_run_id uuid,
    corpus_id uuid,
    unit_id text,
    span_start bigint,
    span_end bigint,
    start_precision text,
    end_precision text,
    reason text,
    placed_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT read_span_placements_pkey PRIMARY KEY (id),
    CONSTRAINT read_span_placements_span_fkey FOREIGN KEY (read_span_id) REFERENCES public.read_spans(id) ON DELETE CASCADE,
    CONSTRAINT read_span_placements_run_fkey FOREIGN KEY (analysis_run_id) REFERENCES public.analysis_runs(id) ON DELETE CASCADE,
    CONSTRAINT read_span_placements_reason_check CHECK (reason IS NULL OR reason IN (
        'another_file', 'no_analysis', 'outside_analysed_text', 'too_coarse', 'ends_out_of_order')),
    CONSTRAINT read_span_placements_precision_check CHECK (
        (start_precision IS NULL OR start_precision IN ('exact', 'unwrapped', 'element'))
        AND (end_precision IS NULL OR end_precision IN ('exact', 'unwrapped', 'element'))),
    CONSTRAINT read_span_placements_shape_check CHECK (
        CASE
            WHEN reason IS NULL THEN
                analysis_run_id IS NOT NULL AND corpus_id IS NOT NULL AND unit_id IS NOT NULL
                AND span_start IS NOT NULL AND span_end IS NOT NULL AND span_start >= 0 AND span_end > span_start
                AND start_precision IS NOT NULL AND end_precision IS NOT NULL
            WHEN reason = 'no_analysis' THEN
                analysis_run_id IS NULL AND corpus_id IS NULL AND unit_id IS NULL
                AND span_start IS NULL AND span_end IS NULL
                AND start_precision IS NULL AND end_precision IS NULL
            WHEN reason = 'another_file' THEN
                analysis_run_id IS NOT NULL AND corpus_id IS NULL AND unit_id IS NULL
                AND span_start IS NULL AND span_end IS NULL
                AND start_precision IS NULL AND end_precision IS NULL
            WHEN reason = 'outside_analysed_text' THEN
                analysis_run_id IS NOT NULL AND corpus_id IS NOT NULL
                AND span_start IS NULL AND span_end IS NULL
                AND start_precision IS NULL AND end_precision IS NULL
            ELSE
                analysis_run_id IS NOT NULL AND corpus_id IS NOT NULL AND unit_id IS NOT NULL
                AND span_start IS NULL AND span_end IS NULL
                AND start_precision IS NULL AND end_precision IS NULL
        END)
);
CREATE UNIQUE INDEX read_span_placements_span_unit_key ON public.read_span_placements (read_span_id, unit_id) WHERE reason IS NULL;
CREATE UNIQUE INDEX read_span_placements_unplaced_key ON public.read_span_placements (read_span_id) WHERE reason IS NOT NULL;

-- The Read spans the placement job still has to place, the one definition of
-- "pending" every queue, sweep and job reads. A span is pending when its digest
-- is linked to a Book and it has no placement, or only placements from another
-- run than the Book's current analysis. A no_analysis row from a Book with no
-- analysis is not pending, so running the job again rewrites nothing; the span
-- becomes pending when an analysis arrives, since its run is then NULL where the
-- Book's is not. current_run_id is the Book's current completed analysis, NULL
-- when it has none.
CREATE VIEW public.read_spans_to_place AS
SELECT s.owner_id, s.id AS read_span_id, k.book_id, cai.analysis_run_id AS current_run_id, s.received_at
  FROM public.read_spans s
  JOIN public.document_links k ON k.owner_id = s.owner_id AND k.document_digest = s.document_digest
  LEFT JOIN public.current_analysis_identity cai ON cai.owner_id = s.owner_id AND cai.book_id = k.book_id
 WHERE NOT EXISTS (
           SELECT 1 FROM public.read_span_placements p
            WHERE p.read_span_id = s.id)
    OR EXISTS (
           SELECT 1 FROM public.read_span_placements p
            WHERE p.read_span_id = s.id
              AND p.analysis_run_id IS DISTINCT FROM cai.analysis_run_id);
