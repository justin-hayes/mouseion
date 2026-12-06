-- Development convenience only, not a supported production rollback (ADR 0038,
-- ADR 0070). The ranges are derived data for a generated file and can be made
-- again only by generating a new file, which the application never does in
-- place.
DROP TABLE public.library_file_text_ranges;
