//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// snapshotMatchedConventionMigration records each snapshot's matched producer
// Markup convention (ADR 0200 §4, ticket #4203).
const snapshotMatchedConventionMigration uint = 167

func TestSnapshotMatchedConventionMigrationKeepsExistingSnapshotsBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, snapshotMatchedConventionMigration)

	t.Run("the matched convention columns are not there before the migration", func(t *testing.T) {
		for _, column := range []string{"matched_convention_identity", "matched_convention_version"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='source_material_unit_snapshots' AND column_name=$1)`, column).Scan(&present))
			assert.False(t, present, column)
		}
	})

	owner := insertMigrationUser(t, ctx, pool, "snapshot-matched-convention-owner")
	var sourceID, revisionID, snapshotID string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO source_materials (owner_id, language, source_identifier, title, media_type, content_hash, content, full_text)
VALUES ($1, 'de', 'matched-convention-migration-source', 'Migration', 'application/epub+zip', 'legacy:matched-migration', ''::bytea, 'Erster Satz.')
RETURNING id::text`, owner).Scan(&sourceID))
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO source_content_revisions (owner_id, source_material_id, digest_version, content_digest, content, full_text)
VALUES ($1, $2, 0, 'legacy:matched-migration', ''::bytea, 'Erster Satz.')
RETURNING revision_id::text`, owner, sourceID).Scan(&revisionID))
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

	moveApplicationMigrationsTo(t, databaseURL, snapshotMatchedConventionMigration)

	t.Run("the columns exist as nullable", func(t *testing.T) {
		for _, column := range []string{"matched_convention_identity", "matched_convention_version"} {
			var nullable string
			require.NoError(t, pool.QueryRow(ctx, `
SELECT is_nullable FROM information_schema.columns
WHERE table_schema='public' AND table_name='source_material_unit_snapshots' AND column_name=$1`, column).Scan(&nullable))
			assert.Equal(t, "YES", nullable, column)
		}
	})

	t.Run("existing snapshots read back with an empty matched convention", func(t *testing.T) {
		var identity, version *string
		require.NoError(t, pool.QueryRow(ctx, `
SELECT matched_convention_identity, matched_convention_version::text
FROM source_material_unit_snapshots
WHERE owner_id=$1 AND source_material_id=$2 AND snapshot_id=$3`, owner, sourceID, snapshotID).Scan(&identity, &version))
		assert.Nil(t, identity)
		assert.Nil(t, version)

		addConventionAncillaryUnitColumn(t, ctx, pool)
		store := openIntegrationStore(t, ctx, databaseURL)
		current, err := store.GetCurrentExtractedSnapshot(ctx, owner, sourceID)
		require.NoError(t, err)
		assert.True(t, current.Structure.Recorded)
		assert.Equal(t, domain.StructureConventionSet, current.Structure.ConventionSet)
		assert.Equal(t, domain.MatchedConvention{}, current.Structure.MatchedConvention)

		byID, err := store.GetExtractedSnapshotByID(ctx, owner, sourceID, snapshotID)
		require.NoError(t, err)
		assert.Equal(t, domain.MatchedConvention{}, byID.Structure.MatchedConvention)

		structure, err := store.LoadSnapshotStructure(ctx, owner, sourceID, snapshotID)
		require.NoError(t, err)
		assert.Equal(t, domain.MatchedConvention{}, structure.MatchedConvention)
	})

	t.Run("the check accepts empty or non-whitespace identities and rejects whitespace-only ones", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
INSERT INTO source_material_unit_snapshots(owner_id, source_material_id, content_revision_id, schema_version, structure_convention_set,
                                           matched_convention_identity, matched_convention_version)
VALUES ($1, $2, $3, 2, 'epub-structure/empty-identity', '', 0)`, owner, sourceID, revisionID)
		require.NoError(t, err, "an empty identity is the base convention")

		for _, blank := range []string{"   ", "\t", "\n"} {
			_, err = pool.Exec(ctx, `
INSERT INTO source_material_unit_snapshots(owner_id, source_material_id, content_revision_id, schema_version, structure_convention_set,
                                           matched_convention_identity, matched_convention_version)
VALUES ($1, $2, $3, 2, 'epub-structure/blank-identity', $4, 1)`, owner, sourceID, revisionID, blank)
			require.ErrorContains(t, err, "source_material_unit_snapshots_matched_convention_check", "%q", blank)
		}
	})

	t.Run("the matched convention columns are immutable", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
UPDATE source_material_unit_snapshots
SET matched_convention_identity='changed', matched_convention_version=1
WHERE owner_id=$1 AND source_material_id=$2 AND snapshot_id=$3`, owner, sourceID, snapshotID)
		require.ErrorContains(t, err, "immutable")
	})

	t.Run("the down migration drops the columns and constraint", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, snapshotMatchedConventionMigration-1)
		for _, column := range []string{"matched_convention_identity", "matched_convention_version"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='source_material_unit_snapshots' AND column_name=$1)`, column).Scan(&present))
			assert.False(t, present, column)
		}
		var constraint bool
		require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conrelid = 'public.source_material_unit_snapshots'::regclass
      AND conname = 'source_material_unit_snapshots_matched_convention_check')`).Scan(&constraint))
		assert.False(t, constraint)
	})
}
