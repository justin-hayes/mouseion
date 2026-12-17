//go:build integration

package testutil

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DatabaseWork is the PostgreSQL work a measured call did in the test's own
// database. Work is shared blocks hit plus shared blocks read plus temporary
// blocks read and written, so a block served from cache and a block read from
// disk count alike, and a sort or hash that spills to disk counts too.
type DatabaseWork struct {
	// Total is the sum of every counted statement's Work.
	Total int64
	// Statements holds the counted statements, heaviest first.
	Statements []StatementWork
}

// StatementWork is one normalized statement's contribution to a measurement.
type StatementWork struct {
	QueryID int64
	Query   string
	// Name is the generated query's name: the `-- name:` marker PostgreSQL
	// kept, or the generated query the text matches; empty for hand-written SQL.
	Name              string
	Calls             int64
	SharedBlocksHit   int64
	SharedBlocksRead  int64
	TempBlocksRead    int64
	TempBlocksWritten int64
}

// Work is the statement's counted blocks.
func (s StatementWork) Work() int64 {
	return s.SharedBlocksHit + s.SharedBlocksRead + s.TempBlocksRead + s.TempBlocksWritten
}

// MeasureDatabaseWork resets pg_stat_statements for pool's database, runs call,
// and returns the work its statements did. It fails t when the measurement is
// unavailable, naming the server settings and extension the test database
// needs.
//
// pg_stat_statements counts statements per database, so parallel tests in
// other test databases never contribute. River's own polling and queue
// maintenance is excluded by riverOwnsStatement. A measurement covers the whole
// database, so a test measures one call at a time and quiesces background work
// (such as a job it enqueues) before measuring.
//
// The database is vacuumed and analyzed before every measurement. Otherwise
// the plan and the pages a call scans depend on whether autovacuum has reached
// a table yet, which on a busy test server is a matter of timing: one Today
// render measured about 9,000 blocks before autovacuum analyzed its tables
// and 4,500 after. The vacuum freezes, so a page pinned by a checkpoint is
// waited for rather than left unvacuumed. The measurement also checks that the
// vacuum removed every dead row, and vacuums again until none remain, because
// a session holding an older snapshot stops the vacuum removing rows and the
// tables keep scanning their full length; if dead rows still remain after the
// bounded wait, the measurement fails with the tables and sessions rather than
// measuring. A measurement that pg_stat_statements evicted statements
// during fails rather than under-count.
func MeasureDatabaseWork(t *testing.T, ctx context.Context, pool *pgxpool.Pool, call func()) DatabaseWork {
	t.Helper()
	work, err := measureDatabaseWork(ctx, pool, call)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return work
}

// databaseWorkAttempts is how many times MeasureDatabaseWorkWithin measures a
// call before it settles for the lightest measurement.
const databaseWorkAttempts = 3

// MeasureDatabaseWorkWithin measures call like MeasureDatabaseWork, up to three
// times, and returns the first measurement within budget, or the lightest when
// none is. Hold the result to the same budget with RequireWithin.
//
// One measurement of a small call occasionally spikes on a loaded test server:
// an answer that measures 43-49 blocks once measured 206, 158 of them from a
// single-row INSERT (#3435). The best of a few measurements tolerates such a
// spike, as the wall-clock budget tests do, while a regression stays over
// budget every time and still fails with the lightest measurement's report.
//
// Repeating is only sound when every attempt does comparable work, so use it
// for reads, or for a write whose prepare sets up a fresh, equivalent request
// (such as answering the next card). A call whose first run does work a repeat
// would skip, such as a page that enqueues its jobs once, must keep
// MeasureDatabaseWork. prepare, which may be nil, runs before each attempt,
// outside the measurement.
func MeasureDatabaseWorkWithin(t *testing.T, ctx context.Context, pool *pgxpool.Pool, budget int64, prepare, call func()) DatabaseWork {
	t.Helper()
	work, err := measureWithin(budget, func() (DatabaseWork, error) {
		if prepare != nil {
			prepare()
		}
		return measureDatabaseWork(ctx, pool, call)
	})
	if err != nil {
		t.Fatalf("%v", err)
	}
	return work
}

// measureWithin calls measure up to databaseWorkAttempts times and returns the first
// measurement within budget, or the lightest. A failed measurement ends it.
func measureWithin(budget int64, measure func() (DatabaseWork, error)) (DatabaseWork, error) {
	var lightest DatabaseWork
	for attempt := range databaseWorkAttempts {
		work, err := measure()
		if err != nil {
			return DatabaseWork{}, err
		}
		if work.Total <= budget {
			return work, nil
		}
		if attempt == 0 || work.Total < lightest.Total {
			lightest = work
		}
	}
	return lightest, nil
}

// RequireWithin fails t when the measured work exceeds budget. The failure
// names the call, the work measured, the budget, and the heaviest statements,
// so a regression can be found without reproducing it.
func (w DatabaseWork) RequireWithin(t *testing.T, call string, budget int64) {
	t.Helper()
	t.Logf("%s: %d blocks (budget %d)", call, w.Total, budget)
	if w.Total <= budget {
		return
	}
	t.Fatal(w.overBudgetReport(call, budget))
}

// overBudgetReport describes an over-budget measurement: the call, the work
// measured, the budget, and the heaviest statements, so a regression can be
// found without reproducing it.
func (w DatabaseWork) overBudgetReport(call string, budget int64) string {
	var report strings.Builder
	fmt.Fprintf(&report, "%s touched %d database blocks, over its budget of %d", call, w.Total, budget)
	const heaviest = 10
	if len(w.Statements) > 0 {
		report.WriteString("; heaviest statements:")
		for index, statement := range w.Statements {
			if index == heaviest {
				break
			}
			fmt.Fprintf(&report, "\n  %d blocks in %d calls: %s", statement.Work(), statement.Calls, oneLine(statement.Query))
		}
	}
	return report.String()
}

// measureDatabaseWork is MeasureDatabaseWork with an error instead of t, so a
// test can exercise the unavailable-extension path.
func measureDatabaseWork(ctx context.Context, pool *pgxpool.Pool, call func()) (DatabaseWork, error) {
	if err := checkNestedTracking(ctx, pool); err != nil {
		return DatabaseWork{}, err
	}
	if err := vacuumUntilNoDeadRows(ctx, pool); err != nil {
		return DatabaseWork{}, err
	}
	// A finished test's statements are forgotten: its clone is dropped, or in
	// disposable-container mode its entries are reset. That keeps the live
	// databases' statements under pg_stat_statements.max, so none is evicted
	// mid-measurement. Only the database IDs are needed, so the query texts
	// are not read.
	if _, err := pool.Exec(ctx, `
		SELECT pg_stat_statements_reset(0, dropped.dbid, 0)
		  FROM (SELECT DISTINCT dbid FROM pg_stat_statements(false)
		         WHERE dbid NOT IN (SELECT oid FROM pg_database)) AS dropped`); err != nil {
		return DatabaseWork{}, fmt.Errorf("measure database work: forget dropped databases' statements: %w\n%s", err, pgStatStatementsHint)
	}
	evictedBefore, err := evictions(ctx, pool)
	if err != nil {
		return DatabaseWork{}, err
	}
	const currentDatabase = `(SELECT oid FROM pg_database WHERE datname = current_database())`
	if _, err = pool.Exec(ctx, `SELECT pg_stat_statements_reset(0, `+currentDatabase+`, 0)`); err != nil {
		return DatabaseWork{}, fmt.Errorf("measure database work: reset pg_stat_statements: %w\n%s", err, pgStatStatementsHint)
	}
	call()
	work, err := readDatabaseWork(ctx, pool, currentDatabase)
	if err != nil {
		return DatabaseWork{}, err
	}
	evictedAfter, err := evictions(ctx, pool)
	if err != nil {
		return DatabaseWork{}, err
	}
	return work, evictionDuringMeasurement(evictedBefore, evictedAfter)
}

const (
	// databaseWorkVacuumWait bounds how long a measurement keeps vacuuming when
	// another session holds back removal of dead rows.
	databaseWorkVacuumWait = 3 * time.Second
	// databaseWorkVacuumRetry is the wait between vacuum passes while dead rows
	// remain.
	databaseWorkVacuumRetry = 100 * time.Millisecond
)

// databaseWorkAfterDeadRows, when non-nil, runs after a vacuum pass leaves dead
// rows and before the measurement waits to vacuum again. A test sets it to
// release a snapshot while the measurement is waiting.
var databaseWorkAfterDeadRows func()

// vacuumUntilNoDeadRows vacuums and analyzes the test database until a pass
// leaves no table with dead rows, or databaseWorkVacuumWait runs out.
//
// FREEZE makes the vacuum aggressive, so it waits for a page another process
// has pinned (the checkpointer writing it, on a busy test server) instead of
// skipping it. A skipped page keeps its dead rows, which stop the table being
// truncated past it, so the same query would scan more pages whenever the
// vacuum happened to meet a checkpoint. A session holding an older snapshot
// similarly keeps deleted rows from being removed: after a vacuum,
// pg_stat_user_tables.n_dead_tup counts the dead rows the vacuum could not
// remove.
func vacuumUntilNoDeadRows(ctx context.Context, pool *pgxpool.Pool) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("measure database work: acquire a connection to vacuum the test database: %w", err)
	}
	defer conn.Release()
	deadline := time.Now().Add(databaseWorkVacuumWait)
	for {
		dead, err := vacuumPass(ctx, conn)
		if err != nil {
			return err
		}
		if len(dead) == 0 {
			return nil
		}
		if databaseWorkAfterDeadRows != nil {
			databaseWorkAfterDeadRows()
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return deadRowsRemainingError(ctx, conn, dead)
		}
		if err := waitForNextVacuum(ctx, min(databaseWorkVacuumRetry, remaining)); err != nil {
			return err
		}
	}
}

// vacuumPass vacuums and analyzes the test database once, and returns the
// tables that still have dead rows.
func vacuumPass(ctx context.Context, conn *pgxpool.Conn) ([]tableWithDeadRows, error) {
	// Flush this backend's pending table statistics before vacuuming, so the
	// dead-row counts the vacuum reports are not mixed with earlier DML's
	// pending live and dead estimates. Then flush after vacuuming so the check
	// reads the counts this pass left.
	if _, err := conn.Exec(ctx, `SELECT pg_stat_force_next_flush()`); err != nil {
		return nil, fmt.Errorf("measure database work: flush pending statistics before vacuuming: %w", err)
	}
	// INDEX_CLEANUP ON removes the dead item identifiers too. Without it,
	// VACUUM's AUTO can skip index cleanup, and ANALYZE then still reports the
	// removed rows as dead, so the dead-row check would never settle.
	if _, err := conn.Exec(ctx, `VACUUM (FREEZE, ANALYZE, INDEX_CLEANUP ON)`); err != nil {
		return nil, fmt.Errorf("measure database work: vacuum and analyze the test database: %w", err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_stat_force_next_flush()`); err != nil {
		return nil, fmt.Errorf("measure database work: flush the vacuum's statistics: %w", err)
	}
	return tablesWithDeadRows(ctx, conn)
}

// waitForNextVacuum waits before another vacuum pass, or returns early when
// ctx ends.
func waitForNextVacuum(ctx context.Context, wait time.Duration) error {
	select {
	case <-ctx.Done():
		return fmt.Errorf("measure database work: wait for the test database's dead rows to be removed: %w", ctx.Err())
	case <-time.After(wait):
		return nil
	}
}

// tableWithDeadRows is a user table with the dead rows a vacuum could not
// remove.
type tableWithDeadRows struct {
	name string
	dead int64
}

// rowQuerier reads rows on a pool or one of its connections.
type rowQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// tablesWithDeadRows lists the current database's user tables that still have
// dead rows after a vacuum, by name.
func tablesWithDeadRows(ctx context.Context, query rowQuerier) ([]tableWithDeadRows, error) {
	rows, err := query.Query(ctx, `
		SELECT relid::regclass::text, n_dead_tup
		  FROM pg_stat_user_tables
		 WHERE n_dead_tup > 0
		 ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("measure database work: read tables with dead rows: %w", err)
	}
	defer rows.Close()
	var dead []tableWithDeadRows
	for rows.Next() {
		var table tableWithDeadRows
		if err = rows.Scan(&table.name, &table.dead); err != nil {
			return nil, fmt.Errorf("measure database work: read table with dead rows: %w", err)
		}
		dead = append(dead, table)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("measure database work: read tables with dead rows: %w", err)
	}
	return dead, nil
}

// databaseWorkQueryLimit truncates a session's query in the diagnostic report.
const databaseWorkQueryLimit = 120

// sessionActivity is one session in the diagnostic report for a measurement
// that could not vacuum away the database's dead rows.
type sessionActivity struct {
	pid         int32
	backendType string
	state       string
	backendXmin string
	xactStart   string
	query       string
}

// deadRowsRemainingError reports the tables whose dead rows a measurement
// could not vacuum away, and the sessions that may hold back their removal, so
// the next occurrence identifies the session responsible.
func deadRowsRemainingError(ctx context.Context, query rowQuerier, dead []tableWithDeadRows) error {
	var report strings.Builder
	fmt.Fprintf(&report, "measure database work: %d table(s) still have dead rows after vacuuming for %s:",
		len(dead), databaseWorkVacuumWait)
	for _, table := range dead {
		fmt.Fprintf(&report, "\n  %s: %d dead rows", table.name, table.dead)
	}
	sessions, err := databaseSessions(ctx, query)
	if err != nil {
		return fmt.Errorf("%s\n%w", report.String(), err)
	}
	report.WriteString("\nsessions in the test database and sessions with no database holding a backend_xmin:")
	if len(sessions) == 0 {
		report.WriteString("\n  none")
	}
	for _, session := range sessions {
		fmt.Fprintf(&report, "\n  pid=%d backend_type=%s state=%s backend_xmin=%s xact_start=%s query=%q",
			session.pid, session.backendType, session.state, session.backendXmin,
			session.xactStart, oneLine(session.query))
	}
	return errors.New(report.String())
}

// databaseSessions lists the current database's sessions and any session with
// no database that holds a backend_xmin, ordered by pid.
func databaseSessions(ctx context.Context, query rowQuerier) ([]sessionActivity, error) {
	rows, err := query.Query(ctx, `
		SELECT pid, backend_type, COALESCE(state, ''), COALESCE(backend_xmin::text, ''),
		       COALESCE(xact_start::text, ''), left(COALESCE(query, ''), $1)
		  FROM pg_stat_activity
		 WHERE datid = (SELECT oid FROM pg_database WHERE datname = current_database())
		    OR (datid IS NULL AND backend_xmin IS NOT NULL)
		 ORDER BY pid`, databaseWorkQueryLimit)
	if err != nil {
		return nil, fmt.Errorf("measure database work: read pg_stat_activity: %w", err)
	}
	defer rows.Close()
	var sessions []sessionActivity
	for rows.Next() {
		var session sessionActivity
		if err = rows.Scan(&session.pid, &session.backendType, &session.state,
			&session.backendXmin, &session.xactStart, &session.query); err != nil {
			return nil, fmt.Errorf("measure database work: read pg_stat_activity row: %w", err)
		}
		sessions = append(sessions, session)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("measure database work: read pg_stat_activity: %w", err)
	}
	return sessions, nil
}

// evictions is how many times pg_stat_statements has evicted its least-used
// entries, server-wide, since its statistics were last reset.
func evictions(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	var dealloc int64
	if err := pool.QueryRow(ctx, `SELECT dealloc FROM pg_stat_statements_info`).Scan(&dealloc); err != nil {
		return 0, fmt.Errorf("measure database work: read pg_stat_statements_info: %w\n%s", err, pgStatStatementsHint)
	}
	return dealloc, nil
}

// evictionDuringMeasurement fails a measurement during which pg_stat_statements
// evicted entries: an evicted statement loses the work it counted, so the
// measurement would silently under-count.
func evictionDuringMeasurement(before, after int64) error {
	if after == before {
		return nil
	}
	return fmt.Errorf("measure database work: pg_stat_statements evicted statements %d time(s) during the measurement, "+
		"so it would under-count; raise pg_stat_statements.max on the test server (the reusable container sets it; "+
		"recreate it with docker rm -fv mouseion-test-postgres-19 if it predates that)", after-before)
}

// readDatabaseWork reads the counted statements of the database
// currentDatabase selects.
func readDatabaseWork(ctx context.Context, pool *pgxpool.Pool, currentDatabase string) (DatabaseWork, error) {
	rows, err := pool.Query(ctx, `
		SELECT queryid, COALESCE(query, ''), calls,
		       shared_blks_hit, shared_blks_read, temp_blks_read, temp_blks_written
		  FROM pg_stat_statements
		 WHERE dbid = `+currentDatabase)
	if err != nil {
		return DatabaseWork{}, fmt.Errorf("measure database work: read pg_stat_statements: %w\n%s", err, pgStatStatementsHint)
	}
	defer rows.Close()
	var work DatabaseWork
	for rows.Next() {
		var statement StatementWork
		if err = rows.Scan(&statement.QueryID, &statement.Query, &statement.Calls,
			&statement.SharedBlocksHit, &statement.SharedBlocksRead,
			&statement.TempBlocksRead, &statement.TempBlocksWritten); err != nil {
			return DatabaseWork{}, fmt.Errorf("measure database work: read pg_stat_statements row: %w", err)
		}
		statement.Name = statementName(statement.Query)
		if measurementStatement(statement.Query) || riverOwnsName(statement.Name) {
			continue
		}
		work.Total += statement.Work()
		work.Statements = append(work.Statements, statement)
	}
	if err = rows.Err(); err != nil {
		return DatabaseWork{}, fmt.Errorf("measure database work: read pg_stat_statements: %w", err)
	}
	sortStatements(work.Statements)
	return work, nil
}

// sortStatements orders statements heaviest first, and statements of equal
// work by query, so a report is deterministic.
func sortStatements(statements []StatementWork) {
	slices.SortStableFunc(statements, func(left, right StatementWork) int {
		if order := cmp.Compare(right.Work(), left.Work()); order != 0 {
			return order
		}
		return strings.Compare(left.Query, right.Query)
	})
}

// pgStatStatementsHint is the fix for a test server where the measurement is
// unavailable. The reusable container is recreated without its data volume,
// because a volume holds template databases built before the extension
// existed. An external server needs the module preloaded with nested tracking
// and the extension created in every test database.
const pgStatStatementsHint = `database work measurement needs the pg_stat_statements extension:
  - reusable Testcontainers server: recreate it with docker rm -fv mouseion-test-postgres-19
  - external test database: start PostgreSQL with shared_preload_libraries=pg_stat_statements
    and pg_stat_statements.track=all (compute_query_id must be auto or on; PG 16's default auto
    enables it), then run CREATE EXTENSION pg_stat_statements in every test database as a
    superuser; pg_stat_statements_reset also needs superuser or a grant of the function`

// checkNestedTracking fails before measuring when the server does not track
// statements nested in functions, because that would silently under-count, or
// when query IDs are off, because the view would then have no query to count.
// The tracking setting is also proof the module is preloaded: PostgreSQL only
// defines it when pg_stat_statements is in shared_preload_libraries.
func checkNestedTracking(ctx context.Context, pool *pgxpool.Pool) error {
	var tracking, computeQueryID string
	if err := pool.QueryRow(ctx, `
		SELECT current_setting('pg_stat_statements.track'), current_setting('compute_query_id')
	`).Scan(&tracking, &computeQueryID); err != nil {
		return fmt.Errorf("measure database work: pg_stat_statements is not preloaded: %w\n%s", err, pgStatStatementsHint)
	}
	return requireStatementSettings(tracking, computeQueryID)
}

// requireStatementSettings checks the server settings a measurement needs.
func requireStatementSettings(tracking, computeQueryID string) error {
	if tracking != "all" {
		return fmt.Errorf("measure database work: pg_stat_statements.track is %q, want all to count nested statements\n%s", tracking, pgStatStatementsHint)
	}
	if computeQueryID != "on" && computeQueryID != "auto" {
		return fmt.Errorf("measure database work: compute_query_id is %q, want auto or on so pg_stat_statements has a query to count\n%s", computeQueryID, pgStatStatementsHint)
	}
	return nil
}

// measurementStatement reports whether a statement belongs to the measurement
// itself rather than to the measured call: the reset that starts it and the
// read that ends it.
func measurementStatement(query string) bool {
	return strings.Contains(query, "pg_stat_statements")
}

// riverQueryMarker introduces the query name sqlc generates for River's own
// statements (riverdriver/riverpgxv5/internal/dbsqlc), so it identifies what
// River issued regardless of which River table it touches.
const riverQueryMarker = "-- name: "

// riverQueryPrefixes are the leading words of the query names River's
// PostgreSQL driver generates. Application queries never carry them; the
// application reads River tables through its own queries, which stay counted.
var riverQueryPrefixes = []string{
	"Job", "Leader", "Queue", "RiverMigration", "Notification",
	"PG", "Schema", "Table", "Column", "Index",
}

// riverJobInsertNames are River's generated job-insert statements. The
// application enqueues through them, so a page's job insert is the measured
// call's work, not River's queue maintenance, and it stays counted.
var riverJobInsertNames = map[string]bool{
	"JobInsertFastMany":            true,
	"JobInsertFastManyNoReturning": true,
	"JobInsertFull":                true,
	"JobInsertFullMany":            true,
}

// riverOwnsStatement reports whether a statement is River's own polling or
// queue maintenance, which pg_stat_statements counts but a page's work must
// not. River's generated statements carry a `-- name: <Name>` marker; a
// statement without one was issued by the application, even when it reads a
// River table. Job inserts are the exception: the application enqueues with
// them, so they are counted. River's own inserts on a retry or schedule keep
// their marker and are counted too, but a measured call settles its jobs
// before measuring, so they do not run then.
func riverOwnsStatement(query string) bool {
	return riverOwnsName(markerName(query))
}

// markerName is the query name in a statement's `-- name:` marker, or empty
// when it has none.
func markerName(query string) string {
	_, name, found := strings.Cut(query, riverQueryMarker)
	if !found {
		return ""
	}
	if end := strings.IndexAny(name, " \t\r\n"); end >= 0 {
		name = name[:end]
	}
	return name
}

// riverOwnsName reports whether a generated query name is River's own.
func riverOwnsName(name string) bool {
	if name == "" {
		return false
	}
	if riverJobInsertNames[name] {
		return false
	}
	for _, prefix := range riverQueryPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// oneLine flattens a statement for a one-line report.
func oneLine(query string) string {
	return strings.Join(strings.Fields(query), " ")
}
