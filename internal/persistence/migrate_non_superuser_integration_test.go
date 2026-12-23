//go:build integration

package persistence

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestMigrateOnEmptyDatabaseAsNonSuperuserOwner proves the embedded migrations
// need no superuser: the login owns the database and is the only role that
// applies them. The database is a fresh template0 clone owned by a NOSUPERUSER
// role, not by the superuser the shared test harness connects as.
func TestMigrateOnEmptyDatabaseAsNonSuperuserOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	adminURL, _ := testutil.PostgresAt(t, ctx, "empty database for non-superuser migration", func(string) error { return nil })
	admin, err := pgx.Connect(ctx, adminURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(context.Background())) })

	suffix := randomHexSuffix(t)
	ownerRole := "mouseion_owner_" + suffix
	dbName := "mouseion_t_owner_" + suffix
	_, err = admin.Exec(ctx, "CREATE ROLE "+pgx.Identifier{ownerRole}.Sanitize()+" LOGIN NOSUPERUSER PASSWORD 'postgres'")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, dropErr := admin.Exec(context.Background(), "DROP ROLE IF EXISTS "+pgx.Identifier{ownerRole}.Sanitize())
		require.NoError(t, dropErr)
	})
	_, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{dbName}.Sanitize()+" OWNER "+pgx.Identifier{ownerRole}.Sanitize()+" TEMPLATE template0")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, dropErr := admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{dbName}.Sanitize()+" WITH (FORCE)")
		require.NoError(t, dropErr)
	})

	var isSuper bool
	require.NoError(t, admin.QueryRow(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = $1`, ownerRole).Scan(&isSuper))
	require.False(t, isSuper, "test login must not be a superuser")
	var owner string
	require.NoError(t, admin.QueryRow(ctx, `SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1`, dbName).Scan(&owner))
	require.Equal(t, ownerRole, owner, "test database must belong to the non-superuser login")

	ownerURL, err := url.Parse(adminURL)
	require.NoError(t, err)
	ownerURL.User = url.UserPassword(ownerRole, "postgres")
	ownerURL.Path = "/" + dbName

	require.NoError(t, Migrate(ownerURL.String()))

	pool, err := pgxpool.New(ctx, ownerURL.String())
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	var version int
	var dirty bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty))
	require.False(t, dirty)
	require.Positive(t, version)
	var riverReady bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('public.river_job') IS NOT NULL`).Scan(&riverReady))
	require.True(t, riverReady)
}

func randomHexSuffix(t *testing.T) string {
	t.Helper()
	var b [8]byte
	_, err := rand.Read(b[:])
	require.NoError(t, err)
	return hex.EncodeToString(b[:])
}
