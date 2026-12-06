-- Development convenience only, not a supported production rollback (ADR 0038).
--
-- The narrower checks cannot hold a classical reason row, so drop those first.
-- The Read spans themselves and their other placements stay.
DELETE FROM public.read_span_placements WHERE reason = 'classical_file'::text;

ALTER TABLE public.read_span_placements
    DROP CONSTRAINT read_span_placements_reason_check,
    ADD CONSTRAINT read_span_placements_reason_check CHECK (reason IS NULL OR reason IN (
        'another_file'::text, 'no_analysis'::text, 'outside_analysed_text'::text,
        'too_coarse'::text, 'ends_out_of_order'::text));

ALTER TABLE public.read_span_placements
    DROP CONSTRAINT read_span_placements_shape_check,
    ADD CONSTRAINT read_span_placements_shape_check CHECK (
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
        END);
