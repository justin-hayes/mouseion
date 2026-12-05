//go:build integration

package testutil

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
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

	t.Run("River's polling and maintenance is excluded", func(t *testing.T) {
		poll := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: JobGetAvailable :many\nSELECT id FROM river_job WHERE state = $1 FOR UPDATE SKIP LOCKED", "available")
			require.NoError(t, err)
		})
		assert.Zero(t, poll.Total, "JobGetAvailable is River's poll")

		maintenance := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: LeaderAttemptElect :one\nUPDATE river_leader SET leader_id = $1 WHERE id = 'default'", "test")
			require.NoError(t, err)
		})
		assert.Zero(t, maintenance.Total, "LeaderAttemptElect is River's leader maintenance")
	})

	t.Run("a page's job insert stays counted", func(t *testing.T) {
		insert := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: JobInsertFastMany :many\nINSERT INTO river_job(id, state) VALUES ($1, $2)", 2, "available")
			require.NoError(t, err)
		})
		assert.NotZero(t, insert.Total, "enqueuing a job is the measured call's work")
	})
}

func TestDatabaseWorkNamesTheFixWhenTheExtensionIsMissing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, pool := Postgres(t, ctx, migrateDatabaseWork)
	_, err := pool.Exec(ctx, `DROP EXTENSION pg_stat_statements`)
	require.NoError(t, err)

	_, err = measureDatabaseWork(ctx, pool, func() {})
	require.Error(t, err)
	for _, want := range []string{
		"docker rm -fv mouseion-test-postgres",
		"shared_preload_libraries=pg_stat_statements",
		"pg_stat_statements.track=all",
		"CREATE EXTENSION pg_stat_statements",
	} {
		assert.Contains(t, err.Error(), want)
	}
}
