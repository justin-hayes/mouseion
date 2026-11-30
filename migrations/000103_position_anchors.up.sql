-- Position anchors (#2928): where in the analysed text a Device's progress_sync
-- Position report falls. A River job writes one per report, naming the unit the
-- report's xpointer is in and, when the xpointer's path matches the text, the
-- code-point offset in the unit text and the ordinal of the analysed sentence
-- there. The anchor belongs to its report and goes with it:
-- thinning, unlinking and a statistics replacement delete reports, and the
-- cascade deletes the anchors. It is also tied to the analysis run it was
-- resolved against, so a re-analysis leaves it stale rather than wrong.
--
-- The offset and the sentence are both set, or both absent for unit precision
-- (the chapter only). exact, unwrapped and element say how closely the xpointer's
-- path matched the text; unit is the fallback when it could not be placed.
--
-- Additive structural DDL only: a new table, no change to an existing one and no
-- data backfill; the job fills it. Forward-only in production (ADR 0038,
-- ADR 0070).
CREATE TABLE public.reading_position_anchors (
    report_id bigint NOT NULL,
    owner_id uuid NOT NULL,
    analysis_run_id uuid NOT NULL,
    corpus_id uuid NOT NULL,
    unit_id text NOT NULL,
    unit_offset bigint,
    sentence_ordinal bigint,
    precision text NOT NULL,
    resolved_at timestamptz NOT NULL,
    CONSTRAINT reading_position_anchors_pkey PRIMARY KEY (report_id),
    CONSTRAINT reading_position_anchors_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT reading_position_anchors_report_fkey FOREIGN KEY (report_id) REFERENCES public.reading_position_reports(id) ON DELETE CASCADE,
    CONSTRAINT reading_position_anchors_unit_check CHECK (unit_id <> ''),
    CONSTRAINT reading_position_anchors_precision_check CHECK (precision IN ('exact', 'unwrapped', 'element', 'unit')),
    CONSTRAINT reading_position_anchors_sentence_check CHECK (
        (precision = 'unit' AND unit_offset IS NULL AND sentence_ordinal IS NULL)
        OR (precision <> 'unit' AND unit_offset IS NOT NULL AND sentence_ordinal IS NOT NULL AND unit_offset >= 0 AND sentence_ordinal >= 0)
    )
);
CREATE INDEX reading_position_anchors_run_idx ON public.reading_position_anchors (owner_id, analysis_run_id);
