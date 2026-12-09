//go:build integration

package persistence

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

type noticeLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *noticeLog) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *noticeLog) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// TestApplyMigrationsLogsNotices proves a notice a migration raises reaches the
// log with its severity, message and migration version, that migrations raising
// none log nothing, and that a rerun on a migrated database logs nothing.
func TestApplyMigrationsLogsNotices(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.PostgresAt(t, ctx, "empty database, no schema", func(string) error { return nil })
	source := fstest.MapFS{
		"000001_first.up.sql":   {Data: []byte(`CREATE TABLE notice_probe(id int);`)},
		"000001_first.down.sql": {Data: []byte(`DROP TABLE notice_probe;`)},
		"000002_report.up.sql": {Data: []byte(`DO $$ BEGIN RAISE NOTICE 'converted=3 skipped=1'; END $$;
INSERT INTO notice_probe VALUES (1);`)},
		"000002_report.down.sql": {Data: []byte(`DELETE FROM notice_probe;`)},
		"000003_quiet.up.sql":    {Data: []byte(`INSERT INTO notice_probe VALUES (2);`)},
		"000003_quiet.down.sql":  {Data: []byte(`DELETE FROM notice_probe;`)},
	}

	var first noticeLog
	require.NoError(t, applyApplicationMigrations(databaseURL, source, first.logf))

	t.Run("logs the notice with severity, message and migration", func(t *testing.T) {
		require.Equal(t, "migration 000002: NOTICE: converted=3 skipped=1", first.text())
	})
	t.Run("applies every migration", func(t *testing.T) {
		var count, version int
		var dirty bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM notice_probe`).Scan(&count))
		require.Equal(t, 2, count)
		require.NoError(t, pool.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty))
		require.Equal(t, 3, version)
		require.False(t, dirty)
	})
	t.Run("a rerun logs nothing", func(t *testing.T) {
		var second noticeLog
		require.NoError(t, applyApplicationMigrations(databaseURL, source, second.logf))
		require.Empty(t, second.text())
	})
}

// TestApplyMigrationsRejectsUnknownVersion proves a database at a version the
// binary does not know still fails startup, as it did before notices were logged.
func TestApplyMigrationsRejectsUnknownVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.PostgresAt(t, ctx, "empty database, no schema", func(string) error { return nil })
	_, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (version bigint not null primary key, dirty boolean not null);
INSERT INTO schema_migrations VALUES (99, false)`)
	require.NoError(t, err)
	source := fstest.MapFS{
		"000001_first.up.sql":   {Data: []byte(`SELECT 1;`)},
		"000001_first.down.sql": {Data: []byte(`SELECT 1;`)},
	}

	var logged noticeLog
	require.Error(t, applyApplicationMigrations(databaseURL, source, logged.logf))
}

// TestApplyMigrationsFailures proves every way the runner can fail still
// returns an error rather than logging and carrying on.
func TestApplyMigrationsFailures(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.PostgresAt(t, ctx, "empty database, no schema", func(string) error { return nil })
	var logged noticeLog

	t.Run("a URL that does not parse", func(t *testing.T) {
		t.Parallel()
		require.Error(t, applyApplicationMigrations("postgres://host:notaport/db", fstest.MapFS{}, logged.logf))
	})
	t.Run("a database that cannot be reached", func(t *testing.T) {
		t.Parallel()
		require.Error(t, applyApplicationMigrations("postgres://postgres@127.0.0.1:1/none?sslmode=disable&connect_timeout=1", fstest.MapFS{}, logged.logf))
	})
	t.Run("a migration that fails leaves the database dirty", func(t *testing.T) {
		t.Parallel()
		source := fstest.MapFS{
			"000001_broken.up.sql":   {Data: []byte(`DO $$ BEGIN RAISE NOTICE 'before the failure'; END $$; SELECT id FROM missing_table;`)},
			"000001_broken.down.sql": {Data: []byte(`SELECT 1;`)},
		}
		var failed noticeLog
		require.Error(t, applyApplicationMigrations(databaseURL, source, failed.logf))
		require.Equal(t, "migration 000001: NOTICE: before the failure", failed.text())
		var dirty bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT dirty FROM schema_migrations`).Scan(&dirty))
		require.True(t, dirty)
	})
}

type unreadableFS struct{}

func (unreadableFS) Open(string) (fs.File, error) { return nil, errors.New("unreadable") }

// TestMigrateReportsFailures proves Migrate returns the runner's errors.
func TestMigrateReportsFailures(t *testing.T) {
	t.Parallel()
	t.Run("a database that cannot be reached", func(t *testing.T) {
		t.Parallel()
		require.Error(t, Migrate("postgres://postgres@127.0.0.1:1/none?sslmode=disable&connect_timeout=1"))
	})
	t.Run("migrations that cannot be read", func(t *testing.T) {
		t.Parallel()
		var logged noticeLog
		require.Error(t, applyApplicationMigrations("postgres://postgres@127.0.0.1:1/none", unreadableFS{}, logged.logf))
	})
}
