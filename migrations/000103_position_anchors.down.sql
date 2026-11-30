-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback: it discards
-- every position anchor, which the resolve job writes again.
DROP TABLE public.reading_position_anchors;
