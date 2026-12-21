//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyDiscardDispositionMigrationBackfillsExistingDiscards pins ADR 0206
// §11's migration: a discard row that predates 173 reads as a Discard whose
// disposition time is its recorded time, and the down migration drops the new
// columns and table.
func TestStudyDiscardDispositionMigrationBackfillsExistingDiscards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, 173)
	owner := insertMigrationUser(t, ctx, pool, "discard-disposition-migration-owner")
	discardedAt := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	_, err := pool.Exec(ctx, `
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, discarded_at)
VALUES ($1, 'word', 'de', 'haus', 'NOUN', $2)`, owner, discardedAt)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, 173)

	var disposition string
	var dispositionAt, recordedAt time.Time
	require.NoError(t, pool.QueryRow(ctx, `
SELECT disposition, disposition_at, recorded_at FROM study_discard
WHERE owner_id = $1 AND canonical_lemma = 'haus'`, owner).Scan(&disposition, &dispositionAt, &recordedAt))
	assert.Equal(t, "discarded", disposition)
	assert.True(t, dispositionAt.Equal(recordedAt), "disposition_at is backfilled from recorded_at")

	t.Run("the down migration drops the new columns and table", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, 172)
		var hasColumn, hasTable bool
		require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = 'public' AND table_name = 'study_discard' AND column_name = 'disposition')`).Scan(&hasColumn))
		assert.False(t, hasColumn)
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_known_mark_event') IS NOT NULL`).Scan(&hasTable))
		assert.False(t, hasTable)
	})
}

// TestStudyDiscardDispositionMigrationDownHandlesAMarkedKnownPlanTombstone
// pins the development downgrade policy for data the feature creates: a real
// mark's Marked known row is removed and its Daily plan tombstone becomes the
// closest earlier reason, 'discarded', so the restored removal-reason check
// accepts it; the 000174 down runs cleanly first.
func TestStudyDiscardDispositionMigrationDownHandlesAMarkedKnownPlanTombstone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL := integrationDatabase(t, ctx)
	store := openIntegrationStore(t, ctx, databaseURL)
	pool := store.Pool()
	owner, err := store.CreateUser(ctx, "mark-tombstone-down-owner")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	studyDay := domain.StudyDay(now)
	var planID string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_day_plan (owner_id, language, study_day)
VALUES ($1, 'de', $2)
RETURNING id::text`, owner.ID, studyDay).Scan(&planID))
	var itemID string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_day_plan_item (owner_id, plan_id, position, kind, canonical_lemma, upos)
VALUES ($1, $2, 0, 'new-word', 'haus', 'NOUN')
RETURNING id::text`, owner.ID, planID).Scan(&itemID))
	word := domain.WordItem("de", "haus", "NOUN", "")
	marked, err := store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{word}, domain.StudyKnownMarkRow, now)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)

	var reason string
	require.NoError(t, pool.QueryRow(ctx, `SELECT removed_reason FROM study_day_plan_item WHERE owner_id=$1 AND id=$2`, owner.ID, itemID).Scan(&reason))
	require.Equal(t, string(domain.StudyDayPlanRemovedMarkedKnown), reason)

	moveApplicationMigrationsTo(t, databaseURL, 172)

	var hasColumn, hasTable bool
	require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = 'public' AND table_name = 'study_discard' AND column_name = 'disposition')`).Scan(&hasColumn))
	assert.False(t, hasColumn, "000173 down dropped its columns after 000174 down")
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.study_known_mark_event') IS NOT NULL`).Scan(&hasTable))
	assert.False(t, hasTable)

	var discarded int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_discard WHERE owner_id=$1`, owner.ID).Scan(&discarded))
	assert.Zero(t, discarded, "a Marked known row is removed when its disposition column goes")

	require.NoError(t, pool.QueryRow(ctx, `SELECT removed_reason FROM study_day_plan_item WHERE owner_id=$1 AND id=$2`, owner.ID, itemID).Scan(&reason))
	assert.Equal(t, string(domain.StudyDayPlanRemovedDiscarded), reason, "the mark tombstone keeps its removal with the closest earlier reason")
	_, err = pool.Exec(ctx, `UPDATE study_day_plan_item SET removed_reason = 'marked_known' WHERE owner_id=$1 AND id=$2`, owner.ID, itemID)
	assert.Error(t, err, "the restored check rejects marked_known again")
}
