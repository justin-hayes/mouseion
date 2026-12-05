//go:build integration

package persistence

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUsersIsAdminDropMigration pins ticket #3233: migration 135 drops the
// retired users.is_admin column while leaving every learner account intact,
// and the down script restores its original type, default and NOT NULL.
func TestUsersIsAdminDropMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationTo(url, 134)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "retired-admin-owner")
	require.NoError(t, err)

	// The flag is retired, but a database migrated from the baseline may still
	// hold former admins. Seed one directly to prove the account survives.
	var formerAdminID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO users(username, is_admin) VALUES ($1, true)
		RETURNING id::text`, "former-admin",
	).Scan(&formerAdminID))

	column := func(t *testing.T) (dataType, nullable, defaultValue string, present bool) {
		t.Helper()
		err := pool.QueryRow(ctx, `
			SELECT data_type, is_nullable, COALESCE(column_default, '')
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'users' AND column_name = 'is_admin'`,
		).Scan(&dataType, &nullable, &defaultValue)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", "", false
		}
		require.NoError(t, err)
		return dataType, nullable, defaultValue, true
	}

	t.Run("the baseline column exists with its original shape", func(t *testing.T) {
		dataType, nullable, defaultValue, present := column(t)
		require.True(t, present)
		require.Equal(t, "boolean", dataType)
		require.Equal(t, "NO", nullable)
		require.Equal(t, "false", defaultValue)
	})

	migrateApplicationMigrationsToLatest(t, databaseURL)

	t.Run("the column is dropped", func(t *testing.T) {
		_, _, _, present := column(t)
		require.False(t, present)
	})
	t.Run("an ordinary learner account survives", func(t *testing.T) {
		var id, username string
		require.NoError(t, pool.QueryRow(ctx, `SELECT id::text, username FROM users WHERE id = $1`, owner.ID).Scan(&id, &username))
		require.Equal(t, owner.ID, id)
		require.Equal(t, "retired-admin-owner", username)
	})
	t.Run("a former admin becomes an ordinary learner", func(t *testing.T) {
		var username string
		require.NoError(t, pool.QueryRow(ctx, `SELECT username FROM users WHERE id = $1`, formerAdminID).Scan(&username))
		require.Equal(t, "former-admin", username)
	})

	down, err := migrations.FS.ReadFile("000135_drop_users_is_admin.down.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(down))
	require.NoError(t, err)

	t.Run("the down script restores the original shape", func(t *testing.T) {
		dataType, nullable, defaultValue, present := column(t)
		require.True(t, present)
		require.Equal(t, "boolean", dataType)
		require.Equal(t, "NO", nullable)
		require.Equal(t, "false", defaultValue)
	})
	t.Run("restored rows receive the default", func(t *testing.T) {
		var ordinary, formerAdmin bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT is_admin FROM users WHERE id = $1`, owner.ID).Scan(&ordinary))
		require.NoError(t, pool.QueryRow(ctx, `SELECT is_admin FROM users WHERE id = $1`, formerAdminID).Scan(&formerAdmin))
		assert.False(t, ordinary)
		assert.False(t, formerAdmin)
	})
}
