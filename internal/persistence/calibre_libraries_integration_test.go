//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCalibreLibrariesStoreEnforcesUniqueUsernameOwnerScopeAndCascade(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	hash := testutil.PasswordHash("password-123")
	alice, err := store.CreateUserWithPassword(ctx, "alice", hash)
	require.NoError(t, err)
	bob, err := store.CreateUserWithPassword(ctx, "bob", hash)
	require.NoError(t, err)

	library, err := store.CreateCalibreLibrary(ctx, alice.ID, "Shelf", "shelf-k3f9", "keyhash")
	require.NoError(t, err)
	assert.Equal(t, "Shelf", library.Name)
	assert.Nil(t, library.LastPushAt)
	assert.Nil(t, library.RevokedAt)

	_, err = store.CreateCalibreLibrary(ctx, bob.ID, "Other", "shelf-k3f9", "keyhash")
	require.ErrorIs(t, err, auth.ErrCalibreUsernameTaken)

	_, err = store.CreateDevice(ctx, bob.ID, "Palma", "palma-k3f9", "keyhash")
	require.NoError(t, err)
	_, err = store.CalibreLibraryByUsername(ctx, "palma-k3f9")
	require.ErrorIs(t, err, auth.ErrCalibreLibraryNotFound, "a Device username is not a Calibre library")

	aliceLibraries, err := store.ListCalibreLibraries(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, aliceLibraries, 1)
	assert.Equal(t, library.ID, aliceLibraries[0].ID)
	bobLibraries, err := store.ListCalibreLibraries(ctx, bob.ID)
	require.NoError(t, err)
	assert.Empty(t, bobLibraries)

	record, err := store.CalibreLibraryByUsername(ctx, "shelf-k3f9")
	require.NoError(t, err)
	assert.Equal(t, alice.ID, record.OwnerID)
	assert.Equal(t, "keyhash", record.KeyHash)
	_, err = store.CalibreLibraryByUsername(ctx, "nobody-abcd")
	require.ErrorIs(t, err, auth.ErrCalibreLibraryNotFound)

	_, err = store.Pool().Exec(ctx, `INSERT INTO calibre_libraries (owner_id, name, username, key_hash) VALUES ($1, 'x', 'x-aaaa', '')`, alice.ID)
	require.Error(t, err, "an empty key hash is refused")

	_, err = store.Pool().Exec(ctx, `DELETE FROM users WHERE id = $1`, alice.ID)
	require.NoError(t, err)
	var count int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM calibre_libraries`).Scan(&count))
	assert.Zero(t, count, "deleting the account removes its Calibre libraries")
}

func TestCalibreLibrariesStoreReportsDatabaseFailuresAsErrors(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	_, err = store.CreateCalibreLibrary(ctx, "00000000-0000-0000-0000-000000000000", "Shelf", "shelf-k3f9", "keyhash")
	require.Error(t, err, "a Calibre library for an unknown owner is refused")
	require.NotErrorIs(t, err, auth.ErrCalibreUsernameTaken)
	_, err = store.ListCalibreLibraries(ctx, "not-a-uuid")
	require.Error(t, err)

	canceled, stop := context.WithCancel(ctx)
	stop()
	_, err = store.CalibreLibraryByUsername(canceled, "shelf-k3f9")
	require.Error(t, err)
	require.NotErrorIs(t, err, auth.ErrCalibreLibraryNotFound, "an outage is not an unknown library")
}
