-- A Read span from a classical Book's generated Library file is kept but not
-- placed (spec #3392, ticket #3410). Its spine files do not map to the Book's
-- one Reading unit until per-file matching (#3395), so the new reason says the
-- file is classical rather than that the revision does not accept it or that
-- its text is outside the analysis.
--
-- The reason is a file-level one like another_file: the row names the analysis
-- run but no corpus or unit, because the span is not placed in one.
--
-- Additive and non-destructive: existing rows satisfy the widened checks.
-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback.
ALTER TABLE public.read_span_placements
    DROP CONSTRAINT read_span_placements_reason_check,
    ADD CONSTRAINT read_span_placements_reason_check CHECK (reason IS NULL OR reason IN (
        'another_file'::text, 'no_analysis'::text, 'outside_analysed_text'::text,
        'too_coarse'::text, 'ends_out_of_order'::text, 'classical_file'::text));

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
            WHEN reason = ANY (ARRAY['another_file'::text, 'classical_file'::text]) THEN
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
