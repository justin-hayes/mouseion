//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDropStudyCutoverTablesKeepsReadingHistoryAndDecisions holds #2746's kept
// data: the structural drop removes the retired vocabulary, deck, snapshot and
// Lemma-review-flag tables, while Reading history, Lemma corrections,
// Occurrence exclusions, the Study tables and the Current reading role survive.
func TestDropStudyCutoverTablesKeepsReadingHistoryAndDecisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)

	// Seed at the migration immediately before the drop so the rows can name
	// the snapshot the drop removes.
	moveApplicationMigrationsTo(t, databaseURL, 121)
	owner, err := store.CreateUser(ctx, "drop-cutover-tables-owner", false)
	require.NoError(t, err)
	language := "it"
	book, source, run, corpus := insertMigrationAnalysisFixture(t, ctx, pool, store, owner.ID, language, "drop-cutover")

	var revisionID, contentSnapshotID string
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT current_content_revision_id::text, current_snapshot_id::text
		FROM source_materials WHERE owner_id=$1 AND id=$2`, owner.ID, source).Scan(&revisionID, &contentSnapshotID))
	snapshotID := uuid.NewString()
	_, err = pool.Exec(ctx, `
		INSERT INTO primary_goal_snapshots(id, owner_id, language, book_id, source_material_id, analysis_run_id,
			content_revision_id, content_snapshot_id, corpus_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		snapshotID, owner.ID, language, book, source, run, revisionID, contentSnapshotID, corpus)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO primary_goals(owner_id, language, book_id, snapshot_id)
		VALUES ($1,$2,$3,$4)`, owner.ID, language, book, snapshotID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO reading_history(owner_id, language, book_id, completed_at, goal_snapshot_id,
			snapshot_vocabulary_count, eligible_vocabulary_count, graduated_vocabulary_count, already_known_vocabulary_count)
		VALUES ($1,$2,$3,now(),$4,3,2,1,1)`, owner.ID, language, book, snapshotID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO occurrence_lemma_corrections(
			owner_id, book_id, corpus_id, analysis_run_id, source_document_id,
			start_offset, end_offset, canonical_lemma, normalization_profile, normalization_version, excluded)
		VALUES ($1,$2,$3,$4,'unit',0,4,'wort','identity','1',false),
		       ($1,$2,$3,$4,'unit',5,9,NULL,NULL,NULL,true)`,
		owner.ID, book, corpus, run)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO book_dispositions(owner_id, book_id, disposition, revision)
		VALUES ($1,$2,'to_read',1)`, owner.ID, book)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, 122)
	// Rehearse the development down migration with a completion that names a
	// snapshot the down cannot restore, then run the drop again.
	moveApplicationMigrationsTo(t, databaseURL, 121)
	moveApplicationMigrationsTo(t, databaseURL, 122)

	t.Run("retired tables are gone", func(t *testing.T) {
		for _, table := range []string{
			"known_vocabulary", "generated_vocabulary", "decks", "cards",
			"deck_preparations", "deck_preparation_runs", "deck_preparation_manifests",
			"deck_preparation_manifest_items", "deck_preparation_translation_outcomes",
			"deck_preparation_batch_chunks", "deck_preparation_batch_chunk_items",
			"deck_preparation_vocabulary", "primary_goal_snapshots",
			"primary_goal_snapshot_vocabulary", "occurrence_lemma_review_flags",
		} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			assert.False(t, present, "%s survived the Study cutover drop", table)
		}
		var snapshotColumn int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema='public' AND table_name='primary_goals' AND column_name='snapshot_id'`).Scan(&snapshotColumn))
		assert.Zero(t, snapshotColumn, "primary_goals.snapshot_id survived the Study cutover drop")
	})

	t.Run("Reading history survives with its snapshot provenance", func(t *testing.T) {
		var completions, snapshotCount, eligibleCount, graduatedCount, knownCount int
		var completedSnapshot string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*), COALESCE(max(goal_snapshot_id::text), ''), max(snapshot_vocabulary_count),
			       max(eligible_vocabulary_count), max(graduated_vocabulary_count), max(already_known_vocabulary_count)
			FROM reading_history WHERE owner_id=$1 AND book_id=$2`,
			owner.ID, book).Scan(&completions, &completedSnapshot, &snapshotCount, &eligibleCount, &graduatedCount, &knownCount))
		assert.Equal(t, 1, completions)
		assert.Equal(t, snapshotID, completedSnapshot)
		assert.Equal(t, 3, snapshotCount)
		assert.Equal(t, 2, eligibleCount)
		assert.Equal(t, 1, graduatedCount)
		assert.Equal(t, 1, knownCount)
	})

	t.Run("the Current reading role and its Book survive", func(t *testing.T) {
		var readings int
		var currentBook string
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), max(book_id::text) FROM primary_goals WHERE owner_id=$1 AND language=$2`, owner.ID, language).Scan(&readings, &currentBook))
		assert.Equal(t, 1, readings)
		assert.Equal(t, book, currentBook)
	})

	t.Run("Lemma corrections and Occurrence exclusions survive", func(t *testing.T) {
		var corrections, exclusions int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE NOT excluded), count(*) FILTER (WHERE excluded)
			FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2`, owner.ID, book).Scan(&corrections, &exclusions))
		assert.Equal(t, 1, corrections)
		assert.Equal(t, 1, exclusions)
	})

	t.Run("the Book disposition survives", func(t *testing.T) {
		var disposition string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT disposition FROM book_dispositions WHERE owner_id=$1 AND book_id=$2`, owner.ID, book).Scan(&disposition))
		assert.Equal(t, "to_read", disposition)
	})

	t.Run("Study tables survive", func(t *testing.T) {
		for _, table := range []string{"study_progress", "study_material", "study_review_log", "study_already_known_event"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			assert.True(t, present, "%s was dropped with the Study cutover tables", table)
		}
	})
}
