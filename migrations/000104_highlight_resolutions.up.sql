-- Highlight resolutions (#2903, spec #2896, ADR 0143). The result of finding a
-- Highlight in its linked Book's analysed text: unresolved with a reason, or
-- resolved to the span it occupies in one unit of the Book's current analysis.
-- One row per Highlight; a Highlight without a row has not been tried yet. The
-- row lives and dies with its Highlight. A Highlight is a signal only; nothing
-- here changes Study.
--
-- analysis_run_id is the Book's current completed analysis the Highlight was
-- tried against. A resolution whose run is no longer the Book's current analysis
-- is stale and is shown as not tried yet; the resolve job tries it again. It is
-- NULL when the Book had no current analysis (no_text, no_analysis) or when the
-- Highlight's digest was linked to no Book (no_link).
--
-- A resolved row names the corpus and the unit, and the span in the unit's text
-- (rune offsets, the analyzer's, end exclusive). The sentences the span covers
-- are in highlight_sentences.
--
-- Structural DDL only, no data backfill: every existing Highlight is simply not
-- tried yet, and the resolve job writes its rows. Forward-only in production
-- (ADR 0038, ADR 0070).
CREATE TABLE public.highlight_resolutions (
    highlight_id uuid NOT NULL,
    analysis_run_id uuid,
    reason text,
    corpus_id uuid,
    unit_id text,
    span_start bigint,
    span_end bigint,
    resolved_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT highlight_resolutions_pkey PRIMARY KEY (highlight_id),
    CONSTRAINT highlight_resolutions_highlight_fkey FOREIGN KEY (highlight_id) REFERENCES public.highlights(id) ON DELETE CASCADE,
    CONSTRAINT highlight_resolutions_run_fkey FOREIGN KEY (analysis_run_id) REFERENCES public.analysis_runs(id) ON DELETE CASCADE,
    CONSTRAINT highlight_resolutions_reason_check CHECK (reason IS NULL OR reason IN (
        'no_link', 'no_text', 'no_analysis', 'crosses_chapters', 'outside_analysed_text', 'text_edited', 'not_found', 'ambiguous')),
    CONSTRAINT highlight_resolutions_shape_check CHECK (
        CASE
            WHEN reason IS NULL THEN
                analysis_run_id IS NOT NULL AND corpus_id IS NOT NULL AND unit_id IS NOT NULL
                AND span_start IS NOT NULL AND span_end IS NOT NULL AND span_start >= 0 AND span_end > span_start
            WHEN reason IN ('no_link', 'no_text', 'no_analysis') THEN
                analysis_run_id IS NULL AND corpus_id IS NULL AND unit_id IS NULL AND span_start IS NULL AND span_end IS NULL
            ELSE
                analysis_run_id IS NOT NULL AND corpus_id IS NULL AND unit_id IS NULL AND span_start IS NULL AND span_end IS NULL
        END)
);
CREATE INDEX highlight_resolutions_run_idx ON public.highlight_resolutions (analysis_run_id);

-- The sentences each resolved Highlight covers: every sentence of its unit whose
-- offsets overlap its span. Rows go with the resolution (a re-resolution, an
-- edit of the Highlight, an unlink) and with the analysis run. The index answers
-- "is this sentence highlighted for this owner?", for features built on it later.
CREATE TABLE public.highlight_sentences (
    owner_id uuid NOT NULL,
    highlight_id uuid NOT NULL,
    analysis_run_id uuid NOT NULL,
    corpus_id uuid NOT NULL,
    unit_id text NOT NULL,
    sentence_ordinal bigint NOT NULL,
    CONSTRAINT highlight_sentences_pkey PRIMARY KEY (highlight_id, sentence_ordinal),
    CONSTRAINT highlight_sentences_resolution_fkey FOREIGN KEY (highlight_id) REFERENCES public.highlight_resolutions(highlight_id) ON DELETE CASCADE,
    CONSTRAINT highlight_sentences_owner_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT highlight_sentences_run_fkey FOREIGN KEY (analysis_run_id) REFERENCES public.analysis_runs(id) ON DELETE CASCADE,
    CONSTRAINT highlight_sentences_ordinal_check CHECK (sentence_ordinal >= 0)
);
CREATE INDEX highlight_sentences_sentence_idx ON public.highlight_sentences (owner_id, analysis_run_id, corpus_id, unit_id, sentence_ordinal);

-- The Highlights the resolve job still has to try, the one definition of
-- "pending" every queue, sweep and job reads. A Highlight is pending when its
-- digest is linked to a Book and it has no resolution, a resolution made against
-- another analysis than the Book's current one (stale), or a resolution that
-- waited for something that may have arrived since: a link, the Book's text or
-- its analysis (no_link, no_text, no_analysis). current_run_id is the Book's
-- current completed analysis, NULL when it has none.
CREATE VIEW public.highlights_to_resolve AS
SELECT h.owner_id, h.id AS highlight_id, k.book_id, cai.analysis_run_id AS current_run_id, h.received_at
  FROM public.highlights h
  JOIN public.document_links k ON k.owner_id = h.owner_id AND k.document_digest = h.document_digest
  LEFT JOIN public.current_analysis_identity cai ON cai.owner_id = h.owner_id AND cai.book_id = k.book_id
  LEFT JOIN public.highlight_resolutions r ON r.highlight_id = h.id
 WHERE r.highlight_id IS NULL
    OR r.analysis_run_id IS DISTINCT FROM cai.analysis_run_id
    OR r.reason IN ('no_link', 'no_text', 'no_analysis');
