//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCurrentSnapshotConventionReadsSchemaVersionAndMatchedConvention(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)
	owner, err := store.CreateUser(ctx, "current-snapshot-convention")
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "current-snapshot-convention-other")
	require.NoError(t, err)

	t.Run("a source with no current snapshot is unavailable", func(t *testing.T) {
		noSnapshot, err := store.PutSourceMaterial(ctx, domain.SourceMaterial{
			OwnerID: owner.ID, Language: "de", SourceIdentifier: "no-current-snapshot",
			Title: "No Snapshot", MediaType: "application/epub+zip", ContentHash: "no-current-snapshot", FullText: "Text.",
		})
		require.NoError(t, err)
		_, err = store.CurrentSnapshotConvention(ctx, owner.ID, noSnapshot.ID)
		require.ErrorIs(t, err, domain.ErrExtractedUnitsUnavailable)
	})

	t.Run("another owner does not read the snapshot", func(t *testing.T) {
		source := putStructureSource(t, ctx, store, owner.ID, "wrong-owner-convention")
		_, err := store.CurrentSnapshotConvention(ctx, other.ID, source.ID)
		require.ErrorIs(t, err, domain.ErrExtractedUnitsUnavailable)
	})

	t.Run("a v1 snapshot reads its identity, schema version and the base convention", func(t *testing.T) {
		source := putStructureSource(t, ctx, store, owner.ID, "v1-convention")
		snapshotID := currentSnapshotID(t, ctx, pool, owner.ID, source.ID)
		convention, err := store.CurrentSnapshotConvention(ctx, owner.ID, source.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.SnapshotConvention{SnapshotID: snapshotID, SchemaVersion: domain.ExtractedUnitsSchemaVersionV1}, convention)
	})

	t.Run("a v2 snapshot reads base when no convention matched", func(t *testing.T) {
		source := putStructureSource(t, ctx, store, owner.ID, "v2-base-convention")
		units := structureUnitsFixture()
		snapshotID := insertStructureSnapshot(t, ctx, pool, owner.ID, source.ID, source.ContentRevisionID, domain.StructureConventionSet, units.Units)
		_, err := pool.Exec(ctx, `UPDATE source_materials SET current_snapshot_id=$3 WHERE owner_id=$1 AND id=$2`, owner.ID, source.ID, snapshotID)
		require.NoError(t, err)

		convention, err := store.CurrentSnapshotConvention(ctx, owner.ID, source.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.SnapshotConvention{SnapshotID: snapshotID, SchemaVersion: domain.ExtractedUnitsSchemaVersionV2}, convention)
	})

	t.Run("a v2 snapshot reads its matched convention", func(t *testing.T) {
		source := putStructureSource(t, ctx, store, owner.ID, "v2-matched-convention")
		units := structureUnitsFixture()
		matched := domain.MatchedConvention{Identity: "reclam", Version: 1}
		snapshotID := insertStructureSnapshotWithMatched(t, ctx, pool, owner.ID, source.ID, source.ContentRevisionID, domain.StructureConventionSet, matched, units.Units)
		_, err := pool.Exec(ctx, `UPDATE source_materials SET current_snapshot_id=$3 WHERE owner_id=$1 AND id=$2`, owner.ID, source.ID, snapshotID)
		require.NoError(t, err)

		convention, err := store.CurrentSnapshotConvention(ctx, owner.ID, source.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.SnapshotConvention{SnapshotID: snapshotID, SchemaVersion: domain.ExtractedUnitsSchemaVersionV2, MatchedConvention: matched}, convention)
	})

	t.Run("a database failure is returned", func(t *testing.T) {
		failedURL, _ := testutil.Postgres(t, ctx, Migrate)
		failedStore := openIntegrationStore(t, ctx, failedURL)
		failedOwner, err := failedStore.CreateUser(ctx, "current-snapshot-convention-failure")
		require.NoError(t, err)
		source := putStructureSource(t, ctx, failedStore, failedOwner.ID, "failed-convention")
		_, err = failedStore.Pool().Exec(ctx, `DROP TABLE source_material_unit_snapshots CASCADE`)
		require.NoError(t, err)
		_, err = failedStore.CurrentSnapshotConvention(ctx, failedOwner.ID, source.ID)
		require.Error(t, err)
		assert.NotErrorIs(t, err, domain.ErrExtractedUnitsUnavailable)
	})
}
