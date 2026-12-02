//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBookDispositionAndPrimaryGoalDropMigration pins ADR 0153's retirement of
// the stored disposition and Current reading role: migration 123 drops both
// tables, every other learner fact survives, and the down script restores the
// empty tables.
func TestBookDispositionAndPrimaryGoalDropMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationTo(url, 122)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "disposition-drop", false)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Retained Book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	completion, err := store.ImportPreviouslyRead(ctx, owner.ID, book.ID)
	require.NoError(t, err)
	_, err = store.CreateDevice(ctx, owner.ID, "Retained Device", "disposition-drop-device", "disposition-drop-key")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO study_boost(owner_id, language, book_id, created_at) VALUES($1, 'de', $2, now())`, owner.ID, book.ID)
	require.NoError(t, err)

	// The pre-drop schema still has the stored disposition and role rows.
	_, err = pool.Exec(ctx, `INSERT INTO book_dispositions(owner_id, book_id, disposition) VALUES($1, $2, 'to_read')`, owner.ID, book.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO primary_goals(owner_id, language, book_id) VALUES($1, 'de', $2)`, owner.ID, book.ID)
	require.NoError(t, err)

	migrateApplicationMigrationsToLatest(t, databaseURL)

	for _, table := range []string{"book_dispositions", "primary_goals"} {
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
		assert.False(t, present, "%s is dropped", table)
	}

	var completions, memberships, boosts, devices int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&completions))
	assert.Equal(t, 1, completions, "the Previously read completion survives")
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM book_membership WHERE owner_id=$1 AND book_id=$2 AND state='active'`, owner.ID, book.ID).Scan(&memberships))
	assert.Equal(t, 1, memberships, "Reading membership survives")
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_boost WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&boosts))
	assert.Equal(t, 1, boosts, "the Boost survives")
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM devices WHERE owner_id=$1`, owner.ID).Scan(&devices))
	assert.Equal(t, 1, devices, "the Device survives")

	assert.Equal(t, domain.ReadingCompletionPreviouslyRead, completion.Source)

	down, err := migrations.FS.ReadFile("000123_drop_book_dispositions_and_primary_goals.down.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(down))
	require.NoError(t, err)
	for _, table := range []string{"book_dispositions", "primary_goals"} {
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
		assert.True(t, present, "the down script restores %s empty", table)
	}
}
