//go:build integration

package testutil

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// migrateDatabaseWork installs the table the work tests probe (an indexed
// column and an unindexed one that forces a sequential scan), plus the River
// tables a representative poll and maintenance statement touch. It stands in
// for an application migration because testutil must not import the
// persistence fixtures.
func migrateDatabaseWork(databaseURL string) (err error) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close(context.Background())) }()
	_, err = conn.Exec(ctx, `
		CREATE TABLE work_probe(id bigint PRIMARY KEY, body text NOT NULL);
		INSERT INTO work_probe SELECT n, 'body ' || n FROM generate_series(1, 100000) AS n;
		CREATE TABLE river_job(id bigint PRIMARY KEY, state text NOT NULL);
		CREATE TABLE river_leader(id text PRIMARY KEY, leader_id text NOT NULL);
		INSERT INTO river_job VALUES (1, 'available');
		INSERT INTO river_leader VALUES ('default', 'test')`)
	return err
}

func TestDatabaseWorkMeasuresStatements(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, pool := Postgres(t, ctx, migrateDatabaseWork)

	t.Run("an indexed point lookup costs far less than a sequential scan", func(t *testing.T) {
		var body string
		point := MeasureDatabaseWork(t, ctx, pool, func() {
			require.NoError(t, pool.QueryRow(ctx, `SELECT body FROM work_probe WHERE id = 1`).Scan(&body))
		})
		var count int64
		scan := MeasureDatabaseWork(t, ctx, pool, func() {
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM work_probe WHERE body <> ''`).Scan(&count))
		})
		require.EqualValues(t, 100000, count)
		require.NotZero(t, point.Total, "the point lookup is counted")
		require.NotZero(t, scan.Total, "the scan is counted")
		assert.Less(t, point.Total*10, scan.Total,
			"point lookup touched %d blocks, sequential scan %d", point.Total, scan.Total)
	})

	t.Run("work in another test database is not counted", func(t *testing.T) {
		_, other := Postgres(t, ctx, migrateDatabaseWork)
		work := MeasureDatabaseWork(t, ctx, pool, func() {
			var count int64
			require.NoError(t, other.QueryRow(ctx, `SELECT count(*) FROM work_probe WHERE body <> ''`).Scan(&count))
			require.EqualValues(t, 100000, count)
		})
		assert.Zero(t, work.Total, "another database's statements do not belong to this database's work")
	})

	t.Run("River's polling is excluded", func(t *testing.T) {
		poll := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: JobGetAvailable :many\nSELECT id FROM river_job WHERE state = $1 FOR UPDATE SKIP LOCKED", "available")
			require.NoError(t, err)
		})
		require.Zero(t, poll.Total, "JobGetAvailable is River's poll")
	})

	t.Run("River's leader maintenance is excluded", func(t *testing.T) {
		maintenance := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: LeaderAttemptElect :one\nUPDATE river_leader SET leader_id = $1 WHERE id = 'default'", "test")
			require.NoError(t, err)
		})
		require.Zero(t, maintenance.Total, "LeaderAttemptElect is River's leader maintenance")
	})

	t.Run("a page's job insert stays counted", func(t *testing.T) {
		insert := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: JobInsertFastMany :many\nINSERT INTO river_job(id, state) VALUES ($1, $2)", 2, "available")
			require.NoError(t, err)
		})
		assert.NotZero(t, insert.Total, "enqueuing a job is the measured call's work")
	})
}

func TestDatabaseWorkDoesNotDependOnWhenAutovacuumLastRan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, pool := Postgres(t, ctx, migrateDatabaseWork)
	// Autovacuum is off for the table, so it keeps its dead rows and has no
	// statistics until something vacuums it, as a busy test server leaves a
	// table whose autovacuum has not come round yet.
	_, err := pool.Exec(ctx, `
		CREATE TABLE stale_probe(id bigint PRIMARY KEY, body text NOT NULL) WITH (autovacuum_enabled = false);
		INSERT INTO stale_probe SELECT n, 'body ' || n FROM generate_series(1, 100000) AS n;
		DELETE FROM stale_probe WHERE id > 1000`)
	require.NoError(t, err)
	count := func() {
		var rows int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM stale_probe WHERE body <> ''`).Scan(&rows))
		require.EqualValues(t, 1000, rows)
	}

	stale := MeasureDatabaseWork(t, ctx, pool, count)
	_, err = pool.Exec(ctx, `VACUUM (ANALYZE) stale_probe`)
	require.NoError(t, err)
	vacuumed := MeasureDatabaseWork(t, ctx, pool, count)
	require.Equal(t, vacuumed.Total, stale.Total,
		"the same query touched %d blocks before the table was vacuumed and %d after", stale.Total, vacuumed.Total)
}

func TestDatabaseWorkForgetsDroppedTestDatabases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, pool := Postgres(t, ctx, migrateDatabaseWork)
	var dropped uint32
	t.Run("a test database runs a statement and is dropped", func(t *testing.T) {
		_, other := Postgres(t, ctx, migrateDatabaseWork)
		require.NoError(t, other.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname = current_database()`).Scan(&dropped))
		var count int64
		require.NoError(t, other.QueryRow(ctx, `SELECT count(*) FROM work_probe WHERE id < 10`).Scan(&count))
	})

	MeasureDatabaseWork(t, ctx, pool, func() {})
	var left int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_statements WHERE dbid = $1`, dropped).Scan(&left))
	require.Zero(t, left, "a dropped database's statements no longer take pg_stat_statements entries")
}

func TestDatabaseWorkFailsWhenStatementsWereEvicted(t *testing.T) {
	t.Parallel()
	t.Run("no eviction during the measurement", func(t *testing.T) {
		require.NoError(t, evictionDuringMeasurement(35, 35))
	})
	err := evictionDuringMeasurement(35, 36)
	require.Error(t, err)
	t.Run("names the eviction", func(t *testing.T) {
		require.Contains(t, err.Error(), "evicted")
	})
	t.Run("names the setting to raise", func(t *testing.T) {
		require.Contains(t, err.Error(), "pg_stat_statements.max")
	})
}

func TestDatabaseWorkNamesTheFixWhenTheExtensionIsMissing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// The clone template installs the extension, so test the message in a fresh
	// database created without it. Dropping the extension instead would need
	// ownership an external test role with CREATEDB does not have.
	adminURL := integrationServerURL(t, ctx)
	name := "mouseion_t_" + randomHex(t)
	admin, err := pgx.Connect(ctx, adminURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(context.Background())) })
	_, err = admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(name)+" TEMPLATE template0")
	require.NoError(t, err)
	Cleanup(t, "database without the work extension", func() error {
		return dropDatabase(context.Background(), adminURL, name)
	})
	databaseURL, err := withDatabase(adminURL, name)
	require.NoError(t, err)
	pool, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, pool.Ping(ctx))

	_, err = measureDatabaseWork(ctx, pool, func() {})
	require.Error(t, err)
	t.Run("names how to recreate the reusable container", func(t *testing.T) {
		require.Contains(t, err.Error(), "docker rm -fv mouseion-test-postgres")
	})
	t.Run("names the preload setting", func(t *testing.T) {
		require.Contains(t, err.Error(), "shared_preload_libraries=pg_stat_statements")
	})
	t.Run("names the nested tracking setting", func(t *testing.T) {
		require.Contains(t, err.Error(), "pg_stat_statements.track=all")
	})
	t.Run("names the extension to create", func(t *testing.T) {
		require.Contains(t, err.Error(), "CREATE EXTENSION pg_stat_statements")
	})
}
