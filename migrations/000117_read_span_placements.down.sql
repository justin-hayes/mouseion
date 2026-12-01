-- Dropping the placements discards every result of placing a Read span, so the
-- down migration is not assumed safe for destructive production rollback. The
-- Read spans themselves stay.
DROP VIEW IF EXISTS public.read_spans_to_place;
DROP TABLE IF EXISTS public.read_span_placements;
