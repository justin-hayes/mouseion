-- Lookup resolutions (#2891, spec #2883, ADR 0143). The result of finding a
-- Lookup's context in its linked Book's text: unresolved with a reason, or
-- resolved to the Annotation occurrence the learner selected. One row per
-- Lookup; a Lookup without a row has not been tried yet. The row lives and dies
-- with its Lookup.
--
-- analysis_run_id is the Book's current completed analysis the Lookup was tried
-- against. A resolution whose run is no longer the Book's current analysis is
-- stale and is shown as not tried yet; the resolve job tries it again. It is
-- NULL when the Book had no current analysis (no_text, no_analysis) or when
-- the Lookup's digest was linked to no Book (no_link).
--
-- A resolved row names the unit, the surface's span in the unit's text (rune
-- offsets, the analyzer's), and the occurrence by its sentence and token ordinal
-- in that run. The occurrence's effective vocabulary identity is not stored:
-- it is read when the Lookups are shown, so confirmed corrections and
-- exclusions apply.
--
-- Structural DDL only, no data backfill: every existing Lookup is simply not
-- tried yet, and the resolve job writes its rows. Forward-only in production
-- (ADR 0038, ADR 0070).
CREATE TABLE public.lookup_resolutions (
    lookup_id uuid NOT NULL,
    analysis_run_id uuid,
    reason text,
    unit_id text,
    span_start bigint,
    span_end bigint,
    sentence_ordinal bigint,
    token_ordinal bigint,
    resolved_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT lookup_resolutions_pkey PRIMARY KEY (lookup_id),
    CONSTRAINT lookup_resolutions_lookup_fkey FOREIGN KEY (lookup_id) REFERENCES public.lookups(id) ON DELETE CASCADE,
    CONSTRAINT lookup_resolutions_run_fkey FOREIGN KEY (analysis_run_id) REFERENCES public.analysis_runs(id) ON DELETE CASCADE,
    CONSTRAINT lookup_resolutions_reason_check CHECK (reason IS NULL OR reason IN ('no_link', 'no_text', 'no_analysis', 'not_found', 'ambiguous')),
    CONSTRAINT lookup_resolutions_shape_check CHECK (
        CASE
            WHEN reason IS NULL THEN
                analysis_run_id IS NOT NULL AND unit_id IS NOT NULL AND span_start IS NOT NULL AND span_end IS NOT NULL
                AND sentence_ordinal IS NOT NULL AND token_ordinal IS NOT NULL
                AND span_start >= 0 AND span_end > span_start AND sentence_ordinal >= 0 AND token_ordinal >= 0
            WHEN reason IN ('not_found', 'ambiguous') THEN
                analysis_run_id IS NOT NULL AND unit_id IS NULL AND span_start IS NULL AND span_end IS NULL
                AND sentence_ordinal IS NULL AND token_ordinal IS NULL
            ELSE
                analysis_run_id IS NULL AND unit_id IS NULL AND span_start IS NULL AND span_end IS NULL
                AND sentence_ordinal IS NULL AND token_ordinal IS NULL
        END)
);
CREATE INDEX lookup_resolutions_run_idx ON public.lookup_resolutions (analysis_run_id);
