//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/require"
)

var restoredIdiom = domain.IdiomItem("de", "mit dem haus")

// idiomWaitingForMaterial puts the Idiom in study on material that was then
// replaced, so it waits for new material. It returns the Idiom's progress.
func idiomWaitingForMaterial(t *testing.T, ctx context.Context, store *PostgresStore, owner string) domain.StudyProgress {
	t.Helper()
	last, created, err := store.ReserveStudyMaterial(ctx, owner, restoredIdiom)
	require.NoError(t, err)
	require.True(t, created)
	word := domain.StudyProgress{StudyItem: restoredIdiom, MaterialID: last}
	require.NoError(t, store.pool.QueryRow(ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, material_id, introduced_at, learned_meaning, due)
VALUES ($1, 'idiom', 'de', $2, '', '', $3, now(), 'at home', now())
RETURNING id::text`, owner, restoredIdiom.CanonicalLemma, last).Scan(&word.ID))
	require.NoError(t, store.SupersedeStudyMaterial(ctx, owner, last))
	return word
}

// currentIdiomMaterial names the Idiom's current material records.
func currentIdiomMaterial(t *testing.T, ctx context.Context, store *PostgresStore, owner string) []string {
	t.Helper()
	current, err := store.ListCurrentStudyMaterial(ctx, owner, "de")
	require.NoError(t, err)
	var ids []string
	for _, material := range current {
		if material.StudyItem == restoredIdiom {
			ids = append(ids, material.ID)
		}
	}
	return ids
}

// TestRestoringStudyMaterialWinsOverAReplacementReservedMeanwhile holds that a
// restore still succeeds when preparation reserves a replacement for the Idiom
// between the restore's two statements (#3143): the restore supersedes that
// replacement too, and its material is the Idiom's only current one.
func TestRestoringStudyMaterialWinsOverAReplacementReservedMeanwhile(t *testing.T) {
	t.Parallel()
	ctx, store, owner := newBrokenIdiomStore(t)
	word := idiomWaitingForMaterial(t, ctx, store, owner)
	// The observer has its own connection, so it never waits for the pool.
	observer, err := pgx.ConnectConfig(ctx, store.pool.Config().ConnConfig.Copy())
	require.NoError(t, err)
	testutil.Cleanup(t, "observer", func() error { return observer.Close(context.Background()) })

	// Preparation reserves a replacement, and has not committed yet when the
	// restore makes the last material current again.
	preparation, err := store.pool.Begin(ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "preparation", func() error { return txcleanup.Rollback(ctx, preparation) })
	var preparer int
	require.NoError(t, preparation.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&preparer))
	_, created, err := store.ReserveStudyMaterialTx(ctx, preparation, owner, restoredIdiom)
	require.NoError(t, err)
	require.True(t, created)

	restored := make(chan error, 1)
	go func() { restored <- store.RestoreStudyMaterial(ctx, owner, word) }()
	testutil.Eventually(t, 10*time.Second, "the restore to wait on the preparation", func() (bool, string) {
		var blocked bool
		err := observer.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, preparer).Scan(&blocked)
		return err == nil && blocked, "no backend waits on the preparation"
	})
	require.NoError(t, preparation.Commit(ctx))

	require.NoError(t, <-restored)
	require.Equal(t, []string{word.MaterialID}, currentIdiomMaterial(t, ctx, store, owner), "the restored material is current and the replacement is not")
}

// TestRestoringStudyMaterialLeavesAnIdiomThatMovedOn holds that a restore read
// before the Idiom's progress moved to other material, as an Undo of a report
// moves it, does not bring the older material back.
func TestRestoringStudyMaterialLeavesAnIdiomThatMovedOn(t *testing.T) {
	t.Parallel()
	ctx, store, owner := newBrokenIdiomStore(t)
	stale := idiomWaitingForMaterial(t, ctx, store, owner)
	replacement, created, err := store.ReserveStudyMaterial(ctx, owner, restoredIdiom)
	require.NoError(t, err)
	require.True(t, created)
	_, err = store.pool.Exec(ctx, `UPDATE study_progress SET material_id = $2 WHERE id = $1`, stale.ID, replacement)
	require.NoError(t, err)

	require.NoError(t, store.RestoreStudyMaterial(ctx, owner, stale))
	require.Equal(t, []string{replacement}, currentIdiomMaterial(t, ctx, store, owner), "the material the Idiom moved to stays current")
}

func TestRestoringStudyMaterialThatCannotBeWrittenFails(t *testing.T) {
	t.Parallel()
	ctx, store, owner := newBrokenIdiomStore(t)
	word := idiomWaitingForMaterial(t, ctx, store, owner)
	_, err := store.pool.Exec(ctx, `DROP TABLE study_material CASCADE`)
	require.NoError(t, err)

	err = store.RestoreStudyMaterial(ctx, owner, word)
	require.ErrorContains(t, err, "supersede replacement material")
}
