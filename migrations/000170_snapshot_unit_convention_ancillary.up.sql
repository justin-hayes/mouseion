-- Record whether a snapshot unit's Book Markup convention declared it
-- Ancillary text (ADR 0203 §3, ticket #4251). One additive boolean column with
-- a non-null default meaning "not declared": every existing row and every
-- non-convention snapshot reads as not ancillary, with no backfill. The table's
-- immutability trigger stays unchanged; the snapshot schema version does not
-- change.
ALTER TABLE public.source_material_units
    ADD COLUMN convention_ancillary boolean NOT NULL DEFAULT false;
