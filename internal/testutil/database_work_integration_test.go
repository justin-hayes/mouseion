//go:build integration

package testutil

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestDatabaseWorkDoesNotDependOnWhenAutovacuumLastRan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// The test creates the table it measures, so any template will do; the
	// small one keeps the measurement's vacuum cheap.
	_, pool := Postgres(t, ctx, migrateFreshTemplate)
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

//nolint:paralleltest // it replaces the package-wide dead-row hook.
func TestDatabaseWorkWaitsForAnOldSnapshotToBeReleased(t *testing.T) {
	ctx := context.Background()
	databaseURL, pool := Postgres(t, ctx, migrateFreshTemplate)
	holder := connect(t, databaseURL)
	t.Cleanup(func() { require.NoError(t, holder.Close(context.Background())) })

	_, err := pool.Exec(ctx, `
		CREATE TABLE stale_probe(id bigint PRIMARY KEY, body text NOT NULL) WITH (autovacuum_enabled = false);
		INSERT INTO stale_probe SELECT n, 'body ' || n FROM generate_series(1, 100000) AS n`)
	require.NoError(t, err)

	// A snapshot older than the delete makes the first vacuum unable to remove
	// the deleted rows.
	snapshot, err := holder.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	require.NoError(t, err)
	var before int64
	require.NoError(t, snapshot.QueryRow(ctx, `SELECT count(*) FROM stale_probe`).Scan(&before))
	require.EqualValues(t, 100000, before)
	_, err = pool.Exec(ctx, `DELETE FROM stale_probe WHERE id > 1000`)
	require.NoError(t, err)

	released := make(chan error, 1)
	var release sync.Once
	databaseWorkAfterDeadRows = func() {
		release.Do(func() { released <- snapshot.Rollback(ctx) })
	}
	t.Cleanup(func() { databaseWorkAfterDeadRows = nil })

	stale := MeasureDatabaseWork(t, ctx, pool, func() {
		var rows int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM stale_probe WHERE body <> ''`).Scan(&rows))
		require.EqualValues(t, 1000, rows)
	})
	require.NoError(t, <-released)

	_, err = pool.Exec(ctx, `VACUUM (ANALYZE) stale_probe`)
	require.NoError(t, err)
	vacuumed := MeasureDatabaseWork(t, ctx, pool, func() {
		var rows int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM stale_probe WHERE body <> ''`).Scan(&rows))
		require.EqualValues(t, 1000, rows)
	})
	require.Equal(t, vacuumed.Total, stale.Total,
		"the same query touched %d blocks while an old snapshot delayed the vacuum and %d after an explicit table vacuum",
		stale.Total, vacuumed.Total)
}

func TestDatabaseWorkReportsAnOldSnapshotThatStopsVacuum(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := Postgres(t, ctx, migrateFreshTemplate)
	holder := connect(t, databaseURL)
	t.Cleanup(func() { require.NoError(t, holder.Close(context.Background())) })

	_, err := pool.Exec(ctx, `
		CREATE TABLE stale_probe(id bigint PRIMARY KEY, body text NOT NULL) WITH (autovacuum_enabled = false);
		INSERT INTO stale_probe SELECT n, 'body ' || n FROM generate_series(1, 1000) AS n`)
	require.NoError(t, err)
	snapshot, err := holder.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, snapshot.Rollback(context.Background())) })
	var before int64
	require.NoError(t, snapshot.QueryRow(ctx, `SELECT count(*) FROM stale_probe`).Scan(&before))
	require.EqualValues(t, 1000, before)
	var holderPID int32
	require.NoError(t, holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holderPID))
	_, err = pool.Exec(ctx, `DELETE FROM stale_probe WHERE id > 100`)
	require.NoError(t, err)

	measured := false
	_, err = measureDatabaseWork(ctx, pool, func() { measured = true })
	require.Error(t, err)
	require.False(t, measured, "the measurement must not run while dead rows remain")
	require.Contains(t, err.Error(), "stale_probe")
	require.Contains(t, err.Error(), fmt.Sprintf("pid=%d", holderPID))
}

func TestDatabaseWorkReportsVacuumFailures(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("a closed pool cannot be acquired", func(t *testing.T) {
		pool, err := pgxpool.New(ctx, integrationServerURL(t, ctx))
		require.NoError(t, err)
		pool.Close()
		err = vacuumUntilNoDeadRows(ctx, pool)
		require.ErrorContains(t, err, "acquire a connection to vacuum the test database")
	})
	t.Run("a canceled context fails before vacuuming", func(t *testing.T) {
		_, pool := Postgres(t, ctx, migrateFreshTemplate)
		conn, err := pool.Acquire(ctx)
		require.NoError(t, err)
		defer conn.Release()
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err = vacuumPass(canceled, conn)
		require.ErrorContains(t, err, "flush pending statistics before vacuuming")
	})
	t.Run("vacuum inside a transaction fails", func(t *testing.T) {
		_, pool := Postgres(t, ctx, migrateFreshTemplate)
		conn, err := pool.Acquire(ctx)
		require.NoError(t, err)
		defer conn.Release()
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		_, err = vacuumPass(ctx, conn)
		require.ErrorContains(t, err, "vacuum and analyze the test database")
		require.NoError(t, tx.Rollback(ctx))
	})
	t.Run("a canceled wait fails", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		err := waitForNextVacuum(canceled, time.Second)
		require.ErrorContains(t, err, "wait for the test database's dead rows to be removed")
	})
	t.Run("reading dead rows names the query", func(t *testing.T) {
		pool, err := pgxpool.New(ctx, integrationServerURL(t, ctx))
		require.NoError(t, err)
		pool.Close()
		_, err = tablesWithDeadRows(ctx, pool)
		require.ErrorContains(t, err, "read tables with dead rows")
	})
	t.Run("failing to list sessions still names the dead tables", func(t *testing.T) {
		pool, err := pgxpool.New(ctx, integrationServerURL(t, ctx))
		require.NoError(t, err)
		pool.Close()
		err = deadRowsRemainingError(ctx, pool, []tableWithDeadRows{{name: "stale_probe", dead: 3}})
		require.ErrorContains(t, err, "stale_probe")
		require.ErrorContains(t, err, "read pg_stat_activity")
	})
}

func TestDatabaseWorkForgetsDroppedTestDatabases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, pool := Postgres(t, ctx, migrateFreshTemplate)
	adminURL := integrationServerURL(t, ctx)
	admin := connect(t, adminURL)

	// A database that runs a statement and is then dropped stands in for a
	// finished test's clone, whose statements outlive it in pg_stat_statements.
	name := testDatabasePrefix + randomHex(t)
	_, err := admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(name))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, dropDatabase(context.Background(), adminURL, name))
	})
	databaseURL, err := withDatabase(adminURL, name)
	require.NoError(t, err)
	dropped, err := pgx.Connect(ctx, databaseURL)
	require.NoError(t, err)
	var dbid uint32
	require.NoError(t, dropped.QueryRow(ctx,
		`SELECT oid FROM pg_database WHERE datname = current_database()`).Scan(&dbid))
	var recorded int64
	require.NoError(t, dropped.QueryRow(ctx, `SELECT count(*) FROM pg_namespace`).Scan(&recorded))
	require.NoError(t, dropped.Close(ctx))
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_stat_statements WHERE dbid = $1`, dbid).Scan(&recorded))
	require.NotZero(t, recorded, "the database's statements were recorded")
	require.NoError(t, dropDatabase(ctx, adminURL, name))

	MeasureDatabaseWork(t, ctx, pool, func() {})
	var left int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_statements WHERE dbid = $1`, dbid).Scan(&left))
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
		require.Contains(t, err.Error(), "docker rm -fv mouseion-test-postgres-19")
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
	t.Run("reading the eviction counter names the fix", func(t *testing.T) {
		_, err := evictions(ctx, pool)
		require.ErrorContains(t, err, "read pg_stat_statements_info")
		require.Contains(t, err.Error(), "docker rm -fv mouseion-test-postgres-19")
	})
	t.Run("reading statements names the fix", func(t *testing.T) {
		_, err := readDatabaseWork(ctx, pool, `(SELECT oid FROM pg_database WHERE datname = current_database())`)
		require.ErrorContains(t, err, "read pg_stat_statements")
		require.Contains(t, err.Error(), "CREATE EXTENSION pg_stat_statements")
	})
}

func TestDatabaseWorkNamesTheResetGrantWhenTheRoleCannotReset(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	adminURL := integrationServerURL(t, ctx)
	name := "mouseion_t_" + randomHex(t)
	role := "mouseion_work_" + randomHex(t)
	admin, err := pgx.Connect(ctx, adminURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(context.Background())) })
	t.Cleanup(func() {
		_, err := admin.Exec(context.Background(), "DROP ROLE "+quoteIdent(role))
		require.NoError(t, err)
	})
	_, err = admin.Exec(ctx, "CREATE ROLE "+quoteIdent(role)+" LOGIN PASSWORD 'postgres'")
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(name)+" TEMPLATE template0")
	require.NoError(t, err)
	Cleanup(t, "database without reset privilege", func() error {
		return dropDatabase(context.Background(), adminURL, name)
	})

	freshURL, err := withDatabase(adminURL, name)
	require.NoError(t, err)
	freshConn, err := pgx.Connect(ctx, freshURL)
	require.NoError(t, err)
	_, err = freshConn.Exec(ctx, "CREATE EXTENSION pg_stat_statements")
	require.NoError(t, err)
	// Forget statements of databases other tests dropped, so the measurement
	// reaches the reset this role lacks the privilege for.
	_, err = freshConn.Exec(ctx, `
		SELECT pg_stat_statements_reset(0, dropped.dbid, 0)
		  FROM (SELECT DISTINCT dbid FROM pg_stat_statements(false)
		         WHERE dbid NOT IN (SELECT oid FROM pg_database)) AS dropped`)
	require.NoError(t, err)
	require.NoError(t, freshConn.Close(context.Background()))

	limitedURL, err := url.Parse(freshURL)
	require.NoError(t, err)
	limitedURL.User = url.UserPassword(role, "postgres")
	pool, err := pgxpool.New(ctx, limitedURL.String())
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, pool.Ping(ctx))

	_, err = measureDatabaseWork(ctx, pool, func() {})
	require.ErrorContains(t, err, "permission denied")
	t.Run("names the grant the role needs", func(t *testing.T) {
		require.Contains(t, err.Error(), "pg_stat_statements_reset also needs superuser or a grant")
	})
	t.Run("names how to recreate the reusable container", func(t *testing.T) {
		require.Contains(t, err.Error(), "docker rm -fv mouseion-test-postgres-19")
	})
}

func TestDatabaseWorkReportsAnUnavailableMeasurement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, integrationServerURL(t, ctx))
	require.NoError(t, err)
	pool.Close()

	_, err = measureDatabaseWork(ctx, pool, func() {})
	require.ErrorContains(t, err, "pg_stat_statements is not preloaded")
	require.Contains(t, err.Error(), "shared_preload_libraries=pg_stat_statements")
}

func TestDatabaseWorkChecksStatementSettings(t *testing.T) {
	t.Parallel()
	t.Run("nested tracking must be all", func(t *testing.T) {
		err := requireStatementSettings("none", "on")
		require.ErrorContains(t, err, `pg_stat_statements.track is "none"`)
		require.Contains(t, err.Error(), "CREATE EXTENSION pg_stat_statements")
	})
	t.Run("query IDs may be on", func(t *testing.T) {
		require.NoError(t, requireStatementSettings("all", "on"))
	})
	t.Run("query IDs may be auto", func(t *testing.T) {
		require.NoError(t, requireStatementSettings("all", "auto"))
	})
	t.Run("query IDs must be auto or on", func(t *testing.T) {
		err := requireStatementSettings("all", "off")
		require.ErrorContains(t, err, `compute_query_id is "off"`)
		require.Contains(t, err.Error(), "compute_query_id must be auto or on")
	})
}

func TestDatabaseWorkReportsOverBudgetStatements(t *testing.T) {
	t.Parallel()
	statements := make([]StatementWork, 12)
	for index := range statements {
		statements[index] = StatementWork{
			Query:           fmt.Sprintf("query %02d\n\twith a line break", index),
			Calls:           int64(index + 1),
			SharedBlocksHit: int64(100 - index),
		}
	}
	work := DatabaseWork{Total: 500, Statements: statements}
	report := work.overBudgetReport("the page", 400)

	t.Run("a measurement within budget passes", func(t *testing.T) {
		work.RequireWithin(t, "the page", 600)
	})
	t.Run("names the call, work, and budget", func(t *testing.T) {
		require.Contains(t, report, "the page touched 500 database blocks, over its budget of 400")
	})
	t.Run("includes the heaviest ten statements", func(t *testing.T) {
		for index := range 10 {
			require.Contains(t, report, fmt.Sprintf("query %02d with a line break", index))
		}
		require.NotContains(t, report, "query 10")
	})
	t.Run("flattens each statement to one line", func(t *testing.T) {
		require.NotContains(t, report, "\t")
	})
}

// measurements returns a measure function that yields totals in order and
// counts how often it was called.
func measurements(totals ...int64) (measure func() (DatabaseWork, error), calls *int) {
	calls = new(int)
	return func() (DatabaseWork, error) {
		total := totals[*calls]
		*calls++
		return DatabaseWork{Total: total, Statements: []StatementWork{{Query: fmt.Sprintf("measurement %d", *calls), SharedBlocksHit: total}}}, nil
	}, calls
}

func TestDatabaseWorkWithinToleratesAOneOffSpike(t *testing.T) {
	t.Parallel()
	t.Run("a spike, then a measurement within budget, passes", func(t *testing.T) {
		measure, calls := measurements(206, 47, 45)
		work, err := measureWithin(150, measure)
		require.NoError(t, err)
		t.Run("the measurement within budget is kept", func(t *testing.T) {
			require.Equal(t, int64(47), work.Total)
		})
		t.Run("measuring stops at the first measurement within budget", func(t *testing.T) {
			require.Equal(t, 2, *calls)
		})
		t.Run("the kept measurement passes its budget", func(t *testing.T) {
			work.RequireWithin(t, "answering a study card", 150)
		})
	})
	t.Run("a first measurement within budget", func(t *testing.T) {
		measure, calls := measurements(45, 300, 300)
		work, err := measureWithin(150, measure)
		require.NoError(t, err)
		t.Run("is kept", func(t *testing.T) {
			require.Equal(t, int64(45), work.Total)
		})
		t.Run("is measured once", func(t *testing.T) {
			require.Equal(t, 1, *calls)
		})
	})
	t.Run("work consistently over budget", func(t *testing.T) {
		measure, calls := measurements(320, 260, 300)
		work, err := measureWithin(150, measure)
		require.NoError(t, err)
		report := work.overBudgetReport("the page", 150)
		t.Run("is measured three times", func(t *testing.T) {
			require.Equal(t, 3, *calls)
		})
		t.Run("keeps the lightest measurement", func(t *testing.T) {
			require.Equal(t, int64(260), work.Total)
		})
		t.Run("reports the lightest measurement's statements", func(t *testing.T) {
			require.Contains(t, report, "the page touched 260 database blocks, over its budget of 150")
			require.Contains(t, report, "260 blocks in 0 calls: measurement 2")
		})
	})
	t.Run("a failed measurement", func(t *testing.T) {
		calls := 0
		_, err := measureWithin(150, func() (DatabaseWork, error) {
			calls++
			return DatabaseWork{}, errors.New("pg_stat_statements evicted statements")
		})
		t.Run("fails the measurement", func(t *testing.T) {
			require.ErrorContains(t, err, "evicted")
		})
		t.Run("is not repeated", func(t *testing.T) {
			require.Equal(t, 1, calls)
		})
	})
}

func TestDatabaseWorkSortsStatementsHeaviestFirst(t *testing.T) {
	t.Parallel()
	statements := []StatementWork{
		{Query: "b", SharedBlocksHit: 1},
		{Query: "a", SharedBlocksHit: 2},
		{Query: "c", SharedBlocksRead: 1},
	}
	sortStatements(statements)
	require.Equal(t, []string{"a", "b", "c"}, []string{statements[0].Query, statements[1].Query, statements[2].Query})
}

func TestRiverOwnsStatement(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		query string
		want  bool
	}{
		{"a statement without a marker belongs to the application", "SELECT 1", false},
		{"River's poll belongs to River", "-- name: JobGetAvailable :many\nSELECT 1", true},
		{"a page's job insert stays counted", "-- name: JobInsertFastMany :many\nINSERT INTO river_job DEFAULT VALUES", false},
		{"a marker at the end of the statement is still read", "-- name: QueuePause", true},
		{"a generated query outside River's prefixes stays counted", "-- name: SomethingElse :one\nSELECT 1", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			require.Equal(t, testCase.want, riverOwnsStatement(testCase.query))
		})
	}
}

func TestStatementNamesCoverRiverQueriesWithBackticks(t *testing.T) {
	t.Parallel()
	statementNamesOnce.Do(loadStatementNames)
	require.Contains(t, mapValues(statementNames), "LeaderAttemptElect", "a query with a spliced backtick is indexed whole")
}

func mapValues(m map[string]string) []string {
	values := make([]string, 0, len(m))
	for _, v := range m {
		values = append(values, v)
	}
	return values
}

func TestStatementShapeFoldsConstantLists(t *testing.T) {
	t.Parallel()
	require.Equal(t,
		statementShape("SELECT 1 FROM river_job WHERE state IN ('retryable', 'scheduled')"),
		statementShape("SELECT 1 FROM river_job WHERE state IN ($1 /*, ... */)"))
}
