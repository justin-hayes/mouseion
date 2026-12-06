-- Development convenience only, not a supported production rollback (ADR 0038,
-- ADR 0070).
--
-- The reverse of the one successor migration. Derived data leaves first: the
-- text ranges and the classical_file placement rows. Replacing the shape
-- cannot keep generated rows, because a generated row has no Calibre library
-- and the old column is NOT NULL. Drop them first; their bytes on the Library
-- file volume are left in place.
DROP TABLE public.library_file_text_ranges;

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

ALTER TABLE public.library_files
    DROP CONSTRAINT library_files_replaced_previous_check,
    DROP COLUMN replaced_previous;

DELETE FROM public.library_files WHERE provenance = 'generated'::text;

ALTER TABLE public.library_files
    DROP CONSTRAINT library_files_generator_version_nonempty_check,
    DROP CONSTRAINT library_files_generator_version_check,
    DROP CONSTRAINT library_files_calibre_library_check,
    DROP CONSTRAINT library_files_provenance_check,
    ALTER COLUMN calibre_library_id SET NOT NULL,
    DROP COLUMN generator_version,
    DROP COLUMN provenance;
