//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const dropStudyPrimerTablesMigration = 162

// TestDropStudyPrimerTablesMigrationDropsTablesAndRetiredJobs seeds the Primer
// tables, Most common's Not-yet storage, Already-known events including a
// source='priming' row, and River jobs of the retired Primer preparation kind in
// every state next to an unrelated kind; it then runs migration 162 and proves
// the tables are gone, the surviving storage and events are intact, and every
// job of the retired kind is gone while other kinds stay. It also rehearses the
// development down migration and runs the drop again.
func TestDropStudyPrimerTablesMigrationDropsTablesAndRetiredJobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAtWithRiver(t, ctx, dropStudyPrimerTablesMigration-1)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "drop-study-primer-tables-owner")
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Second)
	var batchID string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, span, offered_at, answered_at, updated_at)
VALUES ($1, 'de', CURRENT_DATE, 'taken', 6000, $2, $2, $2)
RETURNING id::text`, owner.ID, now).Scan(&batchID))
	_, err = pool.Exec(ctx, `
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, material_id, "position",
                               first_answer, first_answered_at, revealed_at, checked_at)
VALUES ($1, $2, 'de', 'haus', 'NOUN', '', NULL, 0, 'already-known', $3, $3, $3)`, owner.ID, batchID, now)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
INSERT INTO study_screening_not_yet (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, answered_at)
VALUES ($1, 'word', 'de', 'wiese', 'NOUN', '', $2)`, owner.ID, now)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                                       source, answered_at, study_day)
VALUES ($1, 'word', 'de', 'baum', 'NOUN', '', 'priming', $2, CURRENT_DATE),
       ($1, 'word', 'de', 'buch', 'NOUN', '', 'screening', $2, CURRENT_DATE)`, owner.ID, now)
	require.NoError(t, err)

	jobStates := []string{"available", "pending", "running", "retryable", "scheduled", "completed", "cancelled", "discarded"}
	insertJob := func(kind, state string) {
		finalized := "NULL"
		if state == "completed" || state == "cancelled" || state == "discarded" {
			finalized = "now()"
		}
		_, err := pool.Exec(ctx, `INSERT INTO river_job(kind, state, args, max_attempts, queue, finalized_at) VALUES ($1, $2::river_job_state, '{}', 3, 'study', `+finalized+`)`, kind, state)
		require.NoError(t, err)
	}
	for _, state := range jobStates {
		insertJob("study_prepare_primer_material", state)
		insertJob("epub_acquisition", state)
	}

	moveApplicationMigrationsTo(t, databaseURL, dropStudyPrimerTablesMigration)

	t.Run("Primer tables are gone", func(t *testing.T) {
		for _, table := range []string{"study_primer_card", "study_primer_batch"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			assert.False(t, present, "%s survived migration 162", table)
		}
	})

	t.Run("Most common's Not-yet storage survives", func(t *testing.T) {
		var rowCount int
		var lemma string
		var answeredAt time.Time
		require.NoError(t, pool.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE canonical_lemma = 'wiese'), COALESCE(max(canonical_lemma) FILTER (WHERE canonical_lemma = 'wiese'), ''), COALESCE(max(answered_at) FILTER (WHERE canonical_lemma = 'wiese'), 'epoch'::timestamptz)
  FROM study_screening_not_yet WHERE owner_id = $1 AND language = 'de'`, owner.ID).Scan(&rowCount, &lemma, &answeredAt))
		assert.Equal(t, 1, rowCount)
		assert.Equal(t, "wiese", lemma)
		assert.WithinDuration(t, now, answeredAt, time.Second)
	})

	t.Run("Already-known events survive with the priming source allowed", func(t *testing.T) {
		var priming, screening int
		require.NoError(t, pool.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE source = 'priming'), count(*) FILTER (WHERE source = 'screening')
  FROM study_already_known_event WHERE owner_id = $1`, owner.ID).Scan(&priming, &screening))
		assert.Equal(t, 1, priming)
		assert.Equal(t, 1, screening)

		_, err := pool.Exec(ctx, `
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                                       source, answered_at, study_day)
VALUES ($1, 'word', 'de', 'tisch', 'NOUN', '', 'priming', $2, CURRENT_DATE)`, owner.ID, now)
		require.NoError(t, err, "the source check constraint still allows priming")
		require.NoError(t, pool.QueryRow(ctx, `
SELECT count(*) FROM study_already_known_event WHERE owner_id = $1 AND source = 'priming'`, owner.ID).Scan(&priming))
		assert.Equal(t, 2, priming)
	})

	t.Run("other Study tables survive", func(t *testing.T) {
		for _, table := range []string{
			"study_progress", "study_material", "study_review_log", "study_already_known_event",
			"study_screening_not_yet", "study_discard", "study_day_plan",
		} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			assert.True(t, present, "%s was dropped with the Primer tables", table)
		}
	})

	t.Run("no River job of the retired kind remains and other kinds stay", func(t *testing.T) {
		var retired, unrelated int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'study_prepare_primer_material'`).Scan(&retired))
		assert.Zero(t, retired, "a job of the retired kind survived")
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'epub_acquisition'`).Scan(&unrelated))
		assert.Equal(t, len(jobStates), unrelated, "another kind must stay untouched")
	})

	t.Run("the down migration recreates empty tables and up drops them again", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, dropStudyPrimerTablesMigration-1)
		for _, table := range []string{"study_primer_batch", "study_primer_card"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			assert.True(t, present, "%s missing after the down migration", table)
			var count int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count))
			assert.Zero(t, count, "%s must be empty after the down migration", table)
		}
		var nullable string
		require.NoError(t, pool.QueryRow(ctx, `
SELECT is_nullable FROM information_schema.columns
 WHERE table_schema = 'public' AND table_name = 'study_primer_card' AND column_name = 'material_id'`).Scan(&nullable))
		assert.Equal(t, "YES", nullable)
		var spanColumns, cardColumns int
		require.NoError(t, pool.QueryRow(ctx, `
SELECT count(*) FROM information_schema.columns
 WHERE table_schema = 'public' AND table_name = 'study_primer_batch' AND column_name = 'span'`).Scan(&spanColumns))
		assert.Equal(t, 1, spanColumns)
		require.NoError(t, pool.QueryRow(ctx, `
SELECT count(*) FROM information_schema.columns
 WHERE table_schema = 'public' AND table_name = 'study_primer_card' AND column_name IN ('revealed_at', 'checked_at')`).Scan(&cardColumns))
		assert.Equal(t, 2, cardColumns)
		for _, index := range []string{"study_primer_batch_day_idx", "study_primer_card_identity_idx", "study_primer_card_position_idx"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+index).Scan(&present))
			assert.True(t, present, "%s missing after the down migration", index)
		}

		var retired, unrelated, screening int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'study_prepare_primer_material'`).Scan(&retired))
		assert.Zero(t, retired, "the down migration does not restore retired jobs")
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'epub_acquisition'`).Scan(&unrelated))
		assert.Equal(t, len(jobStates), unrelated)
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_screening_not_yet WHERE owner_id = $1`, owner.ID).Scan(&screening))
		assert.Equal(t, 1, screening)

		moveApplicationMigrationsTo(t, databaseURL, dropStudyPrimerTablesMigration)
		for _, table := range []string{"study_primer_card", "study_primer_batch"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			assert.False(t, present, "%s survived the second drop", table)
		}
	})
}

// TestDropStudyPrimerTablesMigrationSucceedsBeforeRiverSchemaExists covers a
// fresh install, where application migrations run before River creates its
// tables.
func TestDropStudyPrimerTablesMigrationSucceedsBeforeRiverSchemaExists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, dropStudyPrimerTablesMigration)
	var riverPresent bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.river_job') IS NOT NULL`).Scan(&riverPresent))
	require.False(t, riverPresent, "a fresh install has no River schema yet")
	moveApplicationMigrationsTo(t, databaseURL, dropStudyPrimerTablesMigration)
	for _, table := range []string{"study_primer_card", "study_primer_batch"} {
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
		assert.False(t, present, "%s survived migration 162 before River exists", table)
	}
}
