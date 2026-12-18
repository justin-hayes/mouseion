-- Reverse 000170_snapshot_unit_convention_ancillary. Dropping the column
-- discards which units a recognised Markup convention declared Ancillary text;
-- the snapshot unit rows stay in place. As with every down migration here, this
-- is not assumed safe for destructive production rollback; recovery is retry
-- and forward fixes.
ALTER TABLE public.source_material_units
    DROP COLUMN IF EXISTS convention_ancillary;
