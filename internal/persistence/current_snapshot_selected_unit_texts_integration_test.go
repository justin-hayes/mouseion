//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCurrentSnapshotSelectedUnitTextsReadsOnlySelectedTextsInOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)
	owner, err := store.CreateUser(ctx, "current-selected-texts")
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "current-selected-texts-other")
	require.NoError(t, err)

	source := putStructureSource(t, ctx, store, owner.ID, "selected-texts")
	units := structureUnitsFixture()
	snapshotID := insertStructureSnapshot(t, ctx, pool, owner.ID, source.ID, source.ContentRevisionID, domain.StructureConventionSet, units.Units)
	_, err = pool.Exec(ctx, `UPDATE source_materials SET current_snapshot_id=$3 WHERE owner_id=$1 AND id=$2`, owner.ID, source.ID, snapshotID)
	require.NoError(t, err)

	t.Run("selected units in unit order", func(t *testing.T) {
		texts, err := store.CurrentSnapshotSelectedUnitTexts(ctx, owner.ID, source.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"Erster Satz.", "Zweiter Satz."}, texts)
	})

	t.Run("unselected units are left out", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		require.NoError(t, err)
		testutil.Cleanup(t, "transaction", func() error { return txcleanup.Rollback(ctx, tx) })
		_, err = tx.Exec(ctx, `ALTER TABLE source_material_units DISABLE TRIGGER source_material_units_immutable`)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `UPDATE source_material_units SET selected=false WHERE owner_id=$1 AND source_material_id=$2 AND unit_id=$3`,
			owner.ID, source.ID, domain.EPUBUnitID(0, "one"))
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `ALTER TABLE source_material_units ENABLE TRIGGER source_material_units_immutable`)
		require.NoError(t, err)
		require.NoError(t, tx.Commit(ctx))

		texts, err := store.CurrentSnapshotSelectedUnitTexts(ctx, owner.ID, source.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"Zweiter Satz."}, texts)
	})

	t.Run("another owner reads no texts", func(t *testing.T) {
		texts, err := store.CurrentSnapshotSelectedUnitTexts(ctx, other.ID, source.ID)
		require.NoError(t, err)
		assert.Empty(t, texts)
	})

	t.Run("a source without a current snapshot reads no texts", func(t *testing.T) {
		noSnapshot, err := store.PutSourceMaterial(ctx, domain.SourceMaterial{
			OwnerID: owner.ID, Language: "de", SourceIdentifier: "selected-texts-no-snapshot",
			Title: "No Snapshot", MediaType: "application/epub+zip", ContentHash: "selected-texts-no-snapshot", FullText: "Text.",
		})
		require.NoError(t, err)
		texts, err := store.CurrentSnapshotSelectedUnitTexts(ctx, owner.ID, noSnapshot.ID)
		require.NoError(t, err)
		assert.Empty(t, texts)
	})

	t.Run("a database failure is returned", func(t *testing.T) {
		failedURL, _ := testutil.Postgres(t, ctx, Migrate)
		failedStore := openIntegrationStore(t, ctx, failedURL)
		failedOwner, err := failedStore.CreateUser(ctx, "selected-texts-failure")
		require.NoError(t, err)
		failedSource := putStructureSource(t, ctx, failedStore, failedOwner.ID, "selected-texts-failure")
		_, err = failedStore.Pool().Exec(ctx, `DROP TABLE source_material_units CASCADE`)
		require.NoError(t, err)
		_, err = failedStore.CurrentSnapshotSelectedUnitTexts(ctx, failedOwner.ID, failedSource.ID)
		require.Error(t, err)
	})
}
