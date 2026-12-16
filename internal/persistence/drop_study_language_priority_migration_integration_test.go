//go:build integration

package persistence

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dropStudyLanguagePriorityMigration drops the retired Study priority column
// (ADR 0194 §5, ticket #4121).
const dropStudyLanguagePriorityMigration uint = 161

// TestDropStudyLanguagePriorityMigration holds the retirement of the column:
// the migration drops the nullable priority_position column and its check
// constraint while the setting row survives, and the down script re-adds the
// nullable column and constraint without restoring any stored positions.
func TestDropStudyLanguagePriorityMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAt(t, ctx, dropStudyLanguagePriorityMigration-1)
	owner := insertMigrationUser(t, ctx, pool, "drop-study-language-priority-owner")

	columnNullable := func(name string) (string, bool) {
		t.Helper()
		var nullable string
		err := pool.QueryRow(ctx, `
			SELECT is_nullable FROM information_schema.columns
			 WHERE table_schema='public' AND table_name='study_language_setting' AND column_name=$1`, name).Scan(&nullable)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false
		}
		require.NoError(t, err)
		return nullable, true
	}
	constraintExists := func(name string) bool {
		t.Helper()
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_constraint
				 WHERE conrelid = 'public.study_language_setting'::regclass AND conname = $1
			)`, name).Scan(&present))
		return present
	}

	t.Run("the column and constraint exist before the migration", func(t *testing.T) {
		nullable, present := columnNullable("priority_position")
		require.True(t, present, "priority_position exists before the migration")
		assert.Equal(t, "YES", nullable)
		assert.True(t, constraintExists("study_language_setting_priority_position_check"))
	})

	_, err := pool.Exec(ctx, `
		INSERT INTO study_language_setting (owner_id, language, status, priority_position)
		VALUES ($1, 'de', 'paused', 2)`, owner)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO study_language_setting (owner_id, language, status, priority_position)
		VALUES ($1, 'it', 'acquiring', 0)`, owner)
	require.ErrorContains(t, err, "study_language_setting_priority_position_check")

	moveApplicationMigrationsTo(t, databaseURL, dropStudyLanguagePriorityMigration)

	t.Run("the column and constraint are dropped", func(t *testing.T) {
		_, present := columnNullable("priority_position")
		assert.False(t, present, "priority_position survived the drop migration")
		assert.False(t, constraintExists("study_language_setting_priority_position_check"))
	})

	t.Run("the setting row survives", func(t *testing.T) {
		var status string
		var newWordsPerDay *int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT status, new_words_per_day FROM study_language_setting
			 WHERE owner_id=$1 AND language='de'`, owner).Scan(&status, &newWordsPerDay))
		assert.Equal(t, "paused", status)
		assert.Nil(t, newWordsPerDay)
	})

	t.Run("the down migration re-adds the nullable column and constraint without the positions", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, dropStudyLanguagePriorityMigration-1)
		nullable, present := columnNullable("priority_position")
		require.True(t, present, "the down migration recreates priority_position")
		assert.Equal(t, "YES", nullable)
		assert.True(t, constraintExists("study_language_setting_priority_position_check"))

		var priority *int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT priority_position FROM study_language_setting
			 WHERE owner_id=$1 AND language='de'`, owner).Scan(&priority))
		assert.Nil(t, priority, "the stored positions are not restored")

		_, err := pool.Exec(ctx, `
			UPDATE study_language_setting SET priority_position = 0
			 WHERE owner_id=$1 AND language='de'`, owner)
		require.ErrorContains(t, err, "study_language_setting_priority_position_check")
		_, err = pool.Exec(ctx, `
			UPDATE study_language_setting SET priority_position = 2
			 WHERE owner_id=$1 AND language='de'`, owner)
		require.NoError(t, err)
	})
}
