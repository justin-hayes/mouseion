-- Development convenience only (ADR 0038, ADR 0070).
ALTER TABLE public.analysis_runs
    DROP COLUMN native_tag_scheme;

ALTER TABLE public.corpus_tokens
    DROP COLUMN native_tag;
