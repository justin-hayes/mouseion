-- Development convenience only (ADR 0038, ADR 0070).
ALTER TABLE ONLY public.analysis_runs
    DROP CONSTRAINT analysis_runs_native_tag_scheme_check,
    DROP COLUMN native_tag_scheme;

ALTER TABLE public.corpus_tokens
    DROP COLUMN native_tag;
