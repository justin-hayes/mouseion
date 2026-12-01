-- Native tags: the analyzer's language-specific part-of-speech tag, and a
-- run-level marker naming the tagset it belongs to.
--
-- A run records, verbatim, the Native tag scheme the corpus it analysed
-- declared for its language (stts, isdt, gdt, or agdt for an imported Ancient
-- Greek analysis), or NULL when it recorded none. The column is deliberately
-- unconstrained: a producer that declares a new scheme must not break run
-- completion. Consumers show a token's native_tag only for a run that names a
-- scheme, so a language without one never presents a bare tag.
--
-- Structural DDL only, with no backfill: existing runs keep their rows unchanged
-- and get no Native tags until they are analysed again (Analysis update, ADR
-- 0107). Forward-only in production (ADR 0038, ADR 0070).
ALTER TABLE public.corpus_tokens
    ADD COLUMN native_tag text;

ALTER TABLE public.analysis_runs
    ADD COLUMN native_tag_scheme text;
