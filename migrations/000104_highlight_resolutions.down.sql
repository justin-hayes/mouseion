-- Not assumed safe for production rollback (ADR 0038). This drops only the
-- resolutions, which the resolve job derives again from the Highlights and the
-- Books' text; it keeps every Highlight.
DROP VIEW public.highlights_to_resolve;
DROP TABLE public.highlight_sentences;
DROP TABLE public.highlight_resolutions;
