//go:build integration

package persistence

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRestoringStudyMaterialWinsOverAReplacementReservedMeanwhile holds that a
// restore still succeeds when preparation reserves a replacement for the Idiom
// between the restore's two statements (#3143): the restore supersedes that
// replacement too, and its material is the Idiom's only current one.
func TestRestoringStudyMaterialWinsOverAReplacementReservedMeanwhile(t *testing.T) {
	t.Parallel()
	ctx, store, owner := newBrokenIdiomStore(t)
	item := domain.IdiomItem("de", "mit dem haus")
	last, created, err := store.ReserveStudyMaterial(ctx, owner, item)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.SupersedeStudyMaterial(ctx, owner, last))

	// Preparation reserves a replacement, and has not committed yet when the
	// restore makes the last material current again.
	preparation, err := store.pool.Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "preparation", func() error { return txcleanup.Rollback(ctx, preparation) })
	_, created, err = store.ReserveStudyMaterialTx(ctx, preparation, owner, item)
	require.NoError(t, err)
	require.True(t, created)

	restored := make(chan error, 1)
	go func() {
		restored <- store.RestoreStudyMaterial(ctx, owner, domain.StudyProgress{MaterialID: last, StudyItem: item})
	}()
	testutil.Eventually(t, 10*time.Second, "the restore to wait on the replacement", func() (bool, string) {
		var waiting int
		err := store.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		return err == nil && waiting > 0, "no backend is waiting on a lock"
	})
	require.NoError(t, preparation.Commit(ctx))

	require.NoError(t, <-restored)
	current, err := store.ListCurrentStudyMaterial(ctx, owner, "de")
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, last, current[0].ID, "the restored material is current and the replacement is not")
}
