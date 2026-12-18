-- Record which producer Markup convention a snapshot's v2 extraction matched
-- (ADR 0200 §4). Both columns are nullable and existing rows stay empty, which
-- means the base convention; no backfill rewrites them. The snapshot row is
-- already immutable through source_material_unit_snapshots_immutable, and the
-- v2 extraction-identity uniqueness constraint stays unchanged: the matched
-- convention is not part of that extraction identity.

ALTER TABLE public.source_material_unit_snapshots
    ADD COLUMN matched_convention_identity text,
    ADD COLUMN matched_convention_version integer;

ALTER TABLE public.source_material_unit_snapshots
    ADD CONSTRAINT source_material_unit_snapshots_matched_convention_check
    CHECK (
        matched_convention_identity IS NULL
        OR matched_convention_identity = ''
        OR matched_convention_identity ~ '[^[:space:]]'
    );
