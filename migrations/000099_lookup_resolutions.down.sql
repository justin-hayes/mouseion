-- Not assumed safe for production rollback (ADR 0038). This drops only the
-- resolutions, which the resolve job derives again from the Lookups and the
-- Books' text; it keeps every Lookup.
DROP VIEW public.lookups_to_resolve;
DROP TABLE public.lookup_resolutions;
