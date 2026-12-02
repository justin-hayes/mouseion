//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCurrentReadingPersistence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)

	alice, err := store.CreateUser(ctx, "goal-alice", false)
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "goal-bob", false)
	require.NoError(t, err)
	carol, err := store.CreateUser(ctx, "goal-carol", false)
	require.NoError(t, err)

	aliceBook, _ := createReadingFixture(t, ctx, store, alice.ID, "goal-active")
	assert.Empty(t, currentReadingRoleBook(t, ctx, store, carol.ID, "de"), "owner without a reading")
	// Model a persisted language-scoped row directly against the baseline.
	_, err = pool.Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, alice.ID, aliceBook.ID)
	require.NoError(t, err)
	assert.Equal(t, aliceBook.ID, currentReadingRoleBook(t, ctx, store, alice.ID, "de"))
	projected, err := store.GetCurrentReading(ctx, alice.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, projected.BookID, "the projection ignores a stored role")

	italianBook, italianSource := createReadingFixtureInLanguage(t, ctx, store, alice.ID, "it", "goal-italian")
	makeAnalyzedToReadBook(t, ctx, store, italianBook, italianSource)
	_, err = pool.Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'it',$2)`, alice.ID, italianBook.ID)
	require.NoError(t, err)
	require.NoError(t, store.EndCurrentReading(ctx, alice.ID, "it"), "end the parallel Italian reading")
	assert.Equal(t, aliceBook.ID, currentReadingRoleBook(t, ctx, store, alice.ID, "de"), "the German role survives the Italian End")

	t.Run("another owner's reading is not found", func(t *testing.T) {
		require.ErrorIs(t, store.EndCurrentReading(ctx, bob.ID, "de"), ErrNotFound)
		_, err := store.FinishCurrentReading(ctx, bob.ID, "de")
		require.ErrorIs(t, err, ErrNotFound)
		assert.Equal(t, aliceBook.ID, currentReadingRoleBook(t, ctx, store, alice.ID, "de"), "another owner's End never touches the reading")
	})
}

func TestEndCurrentReadingNeedsNoCommitmentAndRecordsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "end-no-commitment", false)
	require.NoError(t, err)
	book, source := createReadingFixture(t, ctx, store, owner.ID, "end-book")
	makeAnalyzedToReadBook(t, ctx, store, book, source)

	require.ErrorIs(t, store.EndCurrentReading(ctx, owner.ID, "de"), ErrNotFound, "nothing to end")
	_, err = store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, owner.ID, book.ID)
	require.NoError(t, err)
	require.NoError(t, store.EndCurrentReading(ctx, owner.ID, "de"))
	assert.Empty(t, currentReadingRoleBook(t, ctx, store, owner.ID, "de"))
	assert.Equal(t, domain.BookDispositionToRead, mustBookDisposition(t, store, owner.ID, book.ID), "End keeps the Book To Read")
	var completions int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1`, owner.ID).Scan(&completions))
	assert.Zero(t, completions, "End records no completion")
	require.ErrorIs(t, store.EndCurrentReading(ctx, owner.ID, "de"), ErrNotFound, "a second End has nothing to end")
	require.ErrorIs(t, store.EndCurrentReading(ctx, "not-a-uuid", "de"), ErrNotFound, "malformed owner")
}

func TestFinishCurrentReadingAppendsACompletionEachTime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "finish-appends", false)
	require.NoError(t, err)
	book, source := createReadingFixture(t, ctx, store, owner.ID, "finish-book")
	makeAnalyzedToReadBook(t, ctx, store, book, source)

	_, err = store.FinishCurrentReading(ctx, owner.ID, "de")
	require.ErrorIs(t, err, ErrNotFound, "nothing to finish")
	for round := 1; round <= 2; round++ {
		require.NoError(t, store.SetBookDisposition(ctx, owner.ID, book.ID, domain.BookDispositionToRead))
		_, err = store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, owner.ID, book.ID)
		require.NoError(t, err)
		result, err := store.FinishCurrentReading(ctx, owner.ID, "de")
		require.NoError(t, err)
		assert.Equal(t, book.ID, result.Completion.BookID)
		assert.Equal(t, "de", result.Completion.Language)
		assert.Empty(t, currentReadingRoleBook(t, ctx, store, owner.ID, "de"), "Finish clears the role")
		assert.Equal(t, domain.BookDispositionInbox, mustBookDisposition(t, store, owner.ID, book.ID), "Finish clears To Read")
		var completions, withSnapshot int
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*), count(goal_snapshot_id) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&completions, &withSnapshot))
		assert.Equal(t, round, completions, "every Finish appends one completion")
		assert.Zero(t, withSnapshot, "a completion names no snapshot")
	}
	_, err = store.FinishCurrentReading(ctx, "not-a-uuid", "de")
	require.ErrorIs(t, err, ErrNotFound, "malformed owner")
}
