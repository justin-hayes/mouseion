//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/constructions"
	"github.com/stretchr/testify/require"
)

// The run-locking read reports the marker version only for a completed
// native_agdt run, and no marker yet is not an error: the worker still builds
// (ADR 0123).
func TestConstructionRebuildVersionReadsTheMarkerUnderLock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, _, run, _, _ := constructionRun(t, ctx, store, "construction-rebuild-version", "native_agdt")

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)

	version, eligible, err := store.ConstructionRebuildVersionTx(ctx, tx, owner.ID, run)
	require.NoError(t, err)
	require.True(t, eligible, "a completed native_agdt run is rebuildable without a marker")
	require.Zero(t, version)

	_, err = tx.Exec(ctx, `INSERT INTO construction_run_markers(owner_id, corpus_id, analysis_run_id, detector_version)
		SELECT owner_id, corpus_id, id, 1 FROM analysis_runs WHERE owner_id=$1 AND id=$2`, owner.ID, run)
	require.NoError(t, err)
	version, eligible, err = store.ConstructionRebuildVersionTx(ctx, tx, owner.ID, run)
	require.NoError(t, err)
	require.True(t, eligible)
	require.Equal(t, 1, version)

	_, err = tx.Exec(ctx, `UPDATE analysis_runs SET syntax_state='absent' WHERE owner_id=$1 AND id=$2`, owner.ID, run)
	require.NoError(t, err)
	_, eligible, err = store.ConstructionRebuildVersionTx(ctx, tx, owner.ID, run)
	require.NoError(t, err)
	require.False(t, eligible, "a run that stores no AGDT syntax is neither locked nor rebuilt")

	_, eligible, err = store.ConstructionRebuildVersionTx(ctx, tx, owner.ID, uuid.NewString())
	require.NoError(t, err)
	require.False(t, eligible, "a run that does not exist has nothing to rebuild")

	require.NoError(t, tx.Rollback(ctx))
}

// Reconciliation lists exactly the completed native_agdt runs whose marker is
// missing or behind, whatever their owner, so startup queues one rebuild each.
func TestListConstructionRebuildTargetsListsStaleRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	currentOwner, _, currentRun, _, _ := constructionRun(t, ctx, store, "construction-current", "native_agdt")
	behindOwner, _, behindRun, _, _ := constructionRun(t, ctx, store, "construction-behind", "native_agdt")
	missingOwner, _, missingRun, _, _ := constructionRun(t, ctx, store, "construction-missing", "native_agdt")
	_, _, absentRun, _, _ := constructionRun(t, ctx, store, "construction-absent", "absent")

	for _, marker := range []struct {
		owner, run string
	}{{currentOwner.ID, currentRun}, {behindOwner.ID, behindRun}} {
		_, err := store.Pool().Exec(ctx, `INSERT INTO construction_run_markers(owner_id, corpus_id, analysis_run_id, detector_version)
			SELECT owner_id, corpus_id, id, 1 FROM analysis_runs WHERE owner_id=$1 AND id=$2`, marker.owner, marker.run)
		require.NoError(t, err)
	}
	_, err := store.Pool().Exec(ctx, `UPDATE construction_run_markers SET detector_version=$1 WHERE analysis_run_id=$2`,
		constructions.AGDTDetectorVersion, currentRun)
	require.NoError(t, err)

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	targets, err := store.ListConstructionRebuildTargetsTx(ctx, tx, constructions.AGDTDetectorVersion)
	require.NoError(t, err)
	require.ElementsMatch(t, []ConstructionRebuildTarget{
		{OwnerID: behindOwner.ID, RunID: behindRun},
		{OwnerID: missingOwner.ID, RunID: missingRun},
	}, targets)
	require.NotContains(t, targets, ConstructionRebuildTarget{OwnerID: currentOwner.ID, RunID: currentRun})
	require.NotContains(t, targets, ConstructionRebuildTarget{RunID: absentRun})
	require.NoError(t, tx.Rollback(ctx))
}

// Both statements report a database failure instead of returning a zero value.
func TestAnalysisConstructionRebuildStoreReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, _, err = store.ConstructionRebuildVersionTx(cancelled, tx, uuid.NewString(), uuid.NewString())
	require.Error(t, err)
	_, err = store.ListConstructionRebuildTargetsTx(cancelled, tx, constructions.AGDTDetectorVersion)
	require.Error(t, err)
	require.NoError(t, tx.Rollback(ctx))
}
