//go:build integration && budget

package testutil

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// migrateDatabaseWorkProbe installs the table the work tests probe (an indexed
// column and an unindexed one that forces a sequential scan), plus the River
// tables a representative poll and maintenance statement touch. It stands in
// for an application migration because testutil must not import the
// persistence fixtures.
func migrateDatabaseWorkProbe(databaseURL string) (err error) {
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
		CREATE TABLE river_leader(id text PRIMARY KEY, leader_id text NOT NULL, elected_at timestamptz, expires_at timestamptz, name text);
		INSERT INTO river_job VALUES (1, 'available');
		INSERT INTO river_leader VALUES ('default', 'test')`)
	return err
}

func TestDatabaseWorkMeasuresStatements(t *testing.T) {
	ctx := context.Background()
	_, pool := Postgres(t, ctx, migrateDatabaseWorkProbe)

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
		_, other := Postgres(t, ctx, migrateDatabaseWorkProbe)
		work := MeasureDatabaseWork(t, ctx, pool, func() {
			var count int64
			require.NoError(t, other.QueryRow(ctx, `SELECT count(*) FROM work_probe WHERE body <> ''`).Scan(&count))
			require.EqualValues(t, 100000, count)
		})
		assert.Zero(t, work.Total, "another database's statements do not belong to this database's work")
	})

	t.Run("River's own job queries are excluded", func(t *testing.T) {
		poll := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: JobCountByState :one\nSELECT count(*)\nFROM /* TEMPLATE: schema */river_job\nWHERE state = $1", "available")
			require.NoError(t, err)
		})
		require.Zero(t, poll.Total, "JobCountByState is River's own query")
	})

	t.Run("River's leader maintenance is excluded", func(t *testing.T) {
		maintenance := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: LeaderGetElectedLeader :one\nSELECT elected_at, expires_at, leader_id, name\nFROM /* TEMPLATE: schema */river_leader")
			require.NoError(t, err)
		})
		require.Zero(t, maintenance.Total, "LeaderGetElectedLeader is River's leader maintenance")
	})

	t.Run("a page's job insert stays counted", func(t *testing.T) {
		insert := MeasureDatabaseWork(t, ctx, pool, func() {
			_, err := pool.Exec(ctx, "-- name: JobInsertFastMany :many\nINSERT INTO river_job(id, state) VALUES ($1, $2)", 2, "available")
			require.NoError(t, err)
		})
		assert.NotZero(t, insert.Total, "enqueuing a job is the measured call's work")
	})
}
