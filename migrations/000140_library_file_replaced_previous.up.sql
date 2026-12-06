-- The replace-on-Device notice for a generated classical Library file (spec
-- #3392, ticket #3413).
--
-- A generated file is replaced only after the learner confirms an Analysis
-- update that changes its bytes. Book detail then tells the learner the Device
-- will offer the replacement. `replaced_previous` marks a current generated row
-- that replaced an earlier generated file, so the notice survives a restart;
-- the generated-file write sets it and Book detail reads it.
--
-- A pushed row never carries the marker: a push supersedes a file in its own
-- way and shows no classical Device notice. Additive and non-destructive;
-- existing rows default to false.
--
-- Forward-only in production (ADR 0038, ADR 0070). The down migration is a
-- development convenience, not a supported production rollback.
ALTER TABLE public.library_files
    ADD COLUMN replaced_previous boolean NOT NULL DEFAULT false;

ALTER TABLE public.library_files
    ADD CONSTRAINT library_files_replaced_previous_check
        CHECK ((NOT replaced_previous) OR provenance = 'generated'::text);
