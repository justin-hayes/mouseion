//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	dropStudyPrimerTablesMigration  = 162
	discardStudyPrimerJobsMigration = 163
	dropStudyPrimerJobKind          = "study_prepare_primer_material"
	dropStudyPrimerUnrelatedKind    = "epub_acquisition"
)

// studyPrimerRelationExists reports whether a public table or index exists.
func studyPrimerRelationExists(t *testing.T, ctx context.Context, pool *pgxpool.Pool, relation string) bool {
	t.Helper()
	var present bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+relation).Scan(&present))
	return present
}

// studyPrimerJobCount counts River jobs of one kind in every state.
func studyPrimerJobCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, kind string) int {
	t.Helper()
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1`, kind).Scan(&count))
	return count
}

// TestDropStudyPrimerTablesMigrationDropsTablesAndRetiredJobs seeds the Primer
// tables, Most common's Not-yet storage, Already-known events including a
// source='priming' row, and River jobs of the retired Primer preparation kind in
// every state next to an unrelated kind; it then runs migration 162, proves the
// tables are gone while the jobs wait for 163, runs 163 and proves every job of
// the retired kind is gone while the surviving storage, events and other kinds
// stay. It also rehearses both development down migrations and runs both up
// migrations again.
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
		insertJob(dropStudyPrimerJobKind, state)
		insertJob(dropStudyPrimerUnrelatedKind, state)
	}

	require.True(t, studyPrimerRelationExists(t, ctx, pool, "study_primer_card"))
	require.True(t, studyPrimerRelationExists(t, ctx, pool, "study_primer_batch"))
	require.Equal(t, len(jobStates), studyPrimerJobCount(t, ctx, pool, dropStudyPrimerJobKind))

	moveApplicationMigrationsTo(t, databaseURL, dropStudyPrimerTablesMigration)

	t.Run("migration 162 drops the tables and leaves jobs for 163", func(t *testing.T) {
		for _, table := range []string{"study_primer_card", "study_primer_batch"} {
			assert.False(t, studyPrimerRelationExists(t, ctx, pool, table), "%s survived migration 162", table)
		}
		assert.Equal(t, len(jobStates), studyPrimerJobCount(t, ctx, pool, dropStudyPrimerJobKind), "the structural migration must not delete jobs")
	})

	moveApplicationMigrationsTo(t, databaseURL, discardStudyPrimerJobsMigration)

	t.Run("Primer tables are gone", func(t *testing.T) {
		for _, table := range []string{"study_primer_card", "study_primer_batch"} {
			assert.False(t, studyPrimerRelationExists(t, ctx, pool, table), "%s survived migrations 162-163", table)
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
			assert.True(t, studyPrimerRelationExists(t, ctx, pool, table), "%s was dropped with the Primer tables", table)
		}
	})

	t.Run("no River job of the retired kind remains and other kinds stay", func(t *testing.T) {
		assert.Zero(t, studyPrimerJobCount(t, ctx, pool, dropStudyPrimerJobKind), "a job of the retired kind survived in some state")
		assert.Equal(t, len(jobStates), studyPrimerJobCount(t, ctx, pool, dropStudyPrimerUnrelatedKind), "another kind must stay untouched")
	})

	t.Run("both down migrations are harmless and 162 recreates empty tables", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, dropStudyPrimerTablesMigration)
		for _, table := range []string{"study_primer_card", "study_primer_batch"} {
			assert.False(t, studyPrimerRelationExists(t, ctx, pool, table), "%s must stay gone after only 163's down", table)
		}
		assert.Zero(t, studyPrimerJobCount(t, ctx, pool, dropStudyPrimerJobKind), "163's down restores no jobs")
		assert.Equal(t, len(jobStates), studyPrimerJobCount(t, ctx, pool, dropStudyPrimerUnrelatedKind))

		moveApplicationMigrationsTo(t, databaseURL, dropStudyPrimerTablesMigration-1)
		for _, table := range []string{"study_primer_batch", "study_primer_card"} {
			assert.True(t, studyPrimerRelationExists(t, ctx, pool, table), "%s missing after the down migration", table)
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
			assert.True(t, studyPrimerRelationExists(t, ctx, pool, index), "%s missing after the down migration", index)
		}

		assert.Zero(t, studyPrimerJobCount(t, ctx, pool, dropStudyPrimerJobKind), "the down migrations restore no retired jobs")
		assert.Equal(t, len(jobStates), studyPrimerJobCount(t, ctx, pool, dropStudyPrimerUnrelatedKind))
		var screening int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_screening_not_yet WHERE owner_id = $1`, owner.ID).Scan(&screening))
		assert.Equal(t, 1, screening)

		moveApplicationMigrationsTo(t, databaseURL, discardStudyPrimerJobsMigration)
		for _, table := range []string{"study_primer_card", "study_primer_batch"} {
			assert.False(t, studyPrimerRelationExists(t, ctx, pool, table), "%s survived the second drop", table)
		}
		assert.Zero(t, studyPrimerJobCount(t, ctx, pool, dropStudyPrimerJobKind))
		assert.Equal(t, len(jobStates), studyPrimerJobCount(t, ctx, pool, dropStudyPrimerUnrelatedKind))
	})
}

// TestDropStudyPrimerTablesMigrationSucceedsBeforeRiverSchemaExists covers a
// fresh install, where application migrations run before River creates its
// tables, applying both 162 and 163 without a river_job table.
func TestDropStudyPrimerTablesMigrationSucceedsBeforeRiverSchemaExists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, dropStudyPrimerTablesMigration)
	require.False(t, studyPrimerRelationExists(t, ctx, pool, "river_job"), "a fresh install has no River schema yet")
	moveApplicationMigrationsTo(t, databaseURL, discardStudyPrimerJobsMigration)
	require.False(t, studyPrimerRelationExists(t, ctx, pool, "river_job"), "application migrations create no River schema")
	for _, table := range []string{"study_primer_card", "study_primer_batch"} {
		assert.False(t, studyPrimerRelationExists(t, ctx, pool, table), "%s survived migrations 162-163 before River exists", table)
	}
}
