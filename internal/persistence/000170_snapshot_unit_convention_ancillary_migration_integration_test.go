//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// snapshotUnitConventionAncillaryMigration adds the snapshot unit's
// convention-declared Ancillary text flag (ADR 0203 §3, ticket #4251).
const snapshotUnitConventionAncillaryMigration uint = 170

func TestSnapshotUnitConventionAncillaryMigrationAddsDefaultFalseAndReverses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, snapshotUnitConventionAncillaryMigration)

	t.Run("the column is not there before the migration", func(t *testing.T) {
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='source_material_units' AND column_name='convention_ancillary')`).Scan(&present))
		assert.False(t, present, "convention_ancillary")
	})

	owner := insertMigrationUser(t, ctx, pool, "convention-ancillary-migration-owner")
	var sourceID, revisionID, snapshotID string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO source_materials (owner_id, language, source_identifier, title, media_type, content_hash, content_object_key, full_text)
VALUES ($1, 'de', 'convention-ancillary-migration-source', 'Migration', 'application/epub+zip', 'legacy:convention-ancillary-migration', $2, 'Erster Satz.')
RETURNING id::text`, owner, sourceContentKey("a")).Scan(&sourceID))
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO source_content_revisions (owner_id, source_material_id, digest_version, content_digest, content_object_key, full_text)
VALUES ($1, $2, 0, 'legacy:convention-ancillary-migration', $3, 'Erster Satz.')
RETURNING revision_id::text`, owner, sourceID, sourceContentKey("b")).Scan(&revisionID))
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO source_material_unit_snapshots(owner_id, source_material_id, content_revision_id, schema_version, structure_convention_set)
VALUES ($1, $2, $3, $4, $5)
RETURNING snapshot_id::text`, owner, sourceID, revisionID, domain.ExtractedUnitsSchemaVersionV2, domain.StructureConventionSet).Scan(&snapshotID))

	first := "Erster Satz."
	_, err := pool.Exec(ctx, `
INSERT INTO source_material_units(owner_id, source_material_id, snapshot_id, unit_id, unit_order, spine_index, title, title_source, text,
                                  start_offset, end_offset, package_path, manifest_id, source_href, resolved_href, media_type,
                                  properties, linear, navigation_labels, landmark_types)
VALUES ($1, $2, $3, $4, 0, 0, '', 'heading', $5, 0, $6, '', 'one', '', '', 'application/xhtml+xml',
        '[]'::jsonb, true, '[]'::jsonb, '[]'::jsonb)`,
		owner, sourceID, snapshotID, domain.EPUBUnitID(0, "one"), first, len([]rune(first)))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
UPDATE source_materials SET current_content_revision_id=$3, current_snapshot_id=$4
WHERE owner_id=$1 AND id=$2`, owner, sourceID, revisionID, snapshotID)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, snapshotUnitConventionAncillaryMigration)

	t.Run("the column is not-null with default false", func(t *testing.T) {
		var nullable, defaultValue string
		require.NoError(t, pool.QueryRow(ctx, `
SELECT is_nullable, column_default FROM information_schema.columns
WHERE table_schema='public' AND table_name='source_material_units' AND column_name='convention_ancillary'`).Scan(&nullable, &defaultValue))
		assert.Equal(t, "NO", nullable)
		assert.Contains(t, defaultValue, "false")
	})

	t.Run("an existing row reads false and a row inserted without it reads false", func(t *testing.T) {
		var existing bool
		require.NoError(t, pool.QueryRow(ctx, `
SELECT convention_ancillary FROM source_material_units
WHERE owner_id=$1 AND source_material_id=$2 AND snapshot_id=$3 AND unit_id=$4`,
			owner, sourceID, snapshotID, domain.EPUBUnitID(0, "one")).Scan(&existing))
		assert.False(t, existing)

		second := "Zweiter Satz."
		secondStart := uint64(len([]rune(first))) + 2
		_, err := pool.Exec(ctx, `
INSERT INTO source_material_units(owner_id, source_material_id, snapshot_id, unit_id, unit_order, spine_index, title, title_source, text,
                                  start_offset, end_offset, package_path, manifest_id, source_href, resolved_href, media_type,
                                  properties, linear, navigation_labels, landmark_types)
VALUES ($1, $2, $3, $4, 1, 1, '', 'heading', $5, $6, $7, '', 'two', '', '', 'application/xhtml+xml',
        '[]'::jsonb, true, '[]'::jsonb, '[]'::jsonb)`,
			owner, sourceID, snapshotID, domain.EPUBUnitID(1, "two"), second, secondStart, secondStart+uint64(len([]rune(second))))
		require.NoError(t, err)

		var inserted bool
		require.NoError(t, pool.QueryRow(ctx, `
SELECT convention_ancillary FROM source_material_units
WHERE owner_id=$1 AND source_material_id=$2 AND snapshot_id=$3 AND unit_id=$4`,
			owner, sourceID, snapshotID, domain.EPUBUnitID(1, "two")).Scan(&inserted))
		assert.False(t, inserted)
	})

	t.Run("the unit table stays immutable", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
UPDATE source_material_units SET convention_ancillary=true
WHERE owner_id=$1 AND source_material_id=$2 AND snapshot_id=$3 AND unit_id=$4`,
			owner, sourceID, snapshotID, domain.EPUBUnitID(0, "one"))
		require.ErrorContains(t, err, "immutable")
	})

	t.Run("the down migration drops the column and keeps the unit rows", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, snapshotUnitConventionAncillaryMigration-1)
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='source_material_units' AND column_name='convention_ancillary')`).Scan(&present))
		assert.False(t, present, "convention_ancillary")

		var units int
		require.NoError(t, pool.QueryRow(ctx, `
SELECT count(*) FROM source_material_units
WHERE owner_id=$1 AND source_material_id=$2 AND snapshot_id=$3`, owner, sourceID, snapshotID).Scan(&units))
		assert.Equal(t, 2, units)
	})
}
