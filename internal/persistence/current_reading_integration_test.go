//go:build integration

package persistence

import (
	"context"
	"testing"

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
}
