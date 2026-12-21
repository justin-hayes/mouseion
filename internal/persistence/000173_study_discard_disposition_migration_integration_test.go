//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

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
