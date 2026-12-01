-- Development convenience only (ADR 0038, ADR 0070).
DROP TABLE public.corpus_named_entities;
ALTER TABLE public.analysis_runs
    DROP COLUMN named_entity_labels;
