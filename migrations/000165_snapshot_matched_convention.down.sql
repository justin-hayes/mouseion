-- Reverse 000165_snapshot_matched_convention. Dropping the matched convention
-- columns discards which producer Markup convention each snapshot's extraction
-- matched; the snapshots, units and recorded structure rows stay in place. As
-- with every down migration here, this is not assumed safe for destructive
-- production rollback; recovery is retry and forward fixes.

ALTER TABLE public.source_material_unit_snapshots
    DROP CONSTRAINT IF EXISTS source_material_unit_snapshots_matched_convention_check;

ALTER TABLE public.source_material_unit_snapshots
    DROP COLUMN IF EXISTS matched_convention_version;

ALTER TABLE public.source_material_unit_snapshots
    DROP COLUMN IF EXISTS matched_convention_identity;
