//go:build integration

package testutil

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// TestMain drains this package's queued drops before the process exits, so a
// run of testutil's own tests leaves no clone behind. Other packages have no
// process-exit hook without a TestMain of their own, so a clone their last
// tests leave queued is reaped by the age-based cleanup on the next run.
func TestMain(m *testing.M) {
	code := m.Run()
	ctx, cancel := context.WithTimeout(context.Background(), dropDrainTimeout)
	backgroundDropQueue.drain(ctx)
	cancel()
	os.Exit(code)
}

// migrateFreshTemplate stands in for an application migration, so a test can
// build a template database instead of reusing one.
func migrateFreshTemplate(databaseURL string) (err error) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close(context.Background())) }()
	_, err = conn.Exec(ctx, `CREATE TABLE fresh_probe(id bigint PRIMARY KEY)`)
	return err
}

func TestTemplateDatabaseInstallsTheWorkExtension(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	adminURL := integrationServerURL(t, ctx)
	admin, err := pgx.Connect(ctx, adminURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(context.Background())) })
	// A random name builds a new template every run instead of repairing the
	// one a previous run left behind.
	template := "mouseion_tmpl_" + randomHex(t)
	Cleanup(t, "built template database", func() error {
		if _, err := admin.Exec(context.Background(),
			"ALTER DATABASE "+quoteIdent(template)+" WITH is_template false"); err != nil {
			return err
		}
		return dropDatabase(context.Background(), adminURL, template)
	})

	require.NoError(t, ensureTemplateDatabase(ctx, admin, adminURL, template, migrateFreshTemplate))

	databaseURL, err := withDatabase(adminURL, template)
	require.NoError(t, err)
	pool, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	t.Run("the template's migration ran", func(t *testing.T) {
		var exists bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('fresh_probe') IS NOT NULL`).Scan(&exists))
		require.True(t, exists)
	})
	t.Run("the work extension was installed", func(t *testing.T) {
		var installed bool
		require.NoError(t, pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_stat_statements')`).Scan(&installed))
		require.True(t, installed)
	})
}

func TestRepairTemplateReportsAnInstallFailure(t *testing.T) {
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
	Cleanup(t, "database without the work extension", func() error {
		return dropDatabase(context.Background(), adminURL, name)
	})

	limitedURL, err := url.Parse(adminURL)
	require.NoError(t, err)
	limitedURL.User = url.UserPassword(role, "postgres")
	limitedURL.Path = "/" + name

	err = repairTemplateOnce(ctx, limitedURL.String(), name)
	require.ErrorContains(t, err, "create pg_stat_statements in template database")
	require.Contains(t, err.Error(), "CREATE EXTENSION pg_stat_statements")
}

// The cleanup policy's age thresholds stay sub-second, so a test crosses them
// with a short wait instead of a long sleep.
const (
	cleanupThreshold = 250 * time.Millisecond
	cleanupAge       = 500 * time.Millisecond
)

// cleanupFixture is a cleanup policy over a unique pair of name prefixes, so a
// test never touches the databases other parallel tests are using.
type cleanupFixture struct {
	admin  *pgx.Conn
	url    string
	policy cleanupPolicy
}

func newCleanupFixture(t *testing.T) cleanupFixture {
	t.Helper()
	ctx := context.Background()
	adminURL := integrationServerURL(t, ctx)
	admin, err := pgx.Connect(ctx, adminURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(context.Background())) })
	id := randomHex(t)
	return cleanupFixture{admin: admin, url: adminURL, policy: cleanupPolicy{
		testPrefix:     "mouseion_cleanup_t_" + id + "_",
		templatePrefix: "mouseion_cleanup_tmpl_" + id + "_",
		keepTemplate:   "mouseion_cleanup_tmpl_" + id + "_keep",
		testAge:        cleanupThreshold,
		tmplAge:        cleanupThreshold,
	}}
}

// create makes a database, registers its removal, and returns its name.
func (f cleanupFixture) create(t *testing.T, name string, isTemplate bool) string {
	t.Helper()
	ctx := context.Background()
	_, err := f.admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(name))
	require.NoError(t, err)
	if isTemplate {
		_, err = f.admin.Exec(ctx, "ALTER DATABASE "+quoteIdent(name)+" WITH is_template true")
		require.NoError(t, err)
	}
	Cleanup(t, "cleanup fixture database", func() error {
		if _, err := f.admin.Exec(context.Background(),
			"ALTER DATABASE "+quoteIdent(name)+" WITH is_template false"); err != nil {
			return nil //nolint:nilerr // the database is already gone
		}
		return dropDatabase(context.Background(), f.url, name)
	})
	return name
}

func (f cleanupFixture) exists(t *testing.T, name string) bool {
	t.Helper()
	return databaseExists(t, f.admin, name)
}

// databaseExists reports whether the server behind admin has a database by
// that name.
func databaseExists(t *testing.T, admin *pgx.Conn, name string) bool {
	t.Helper()
	var exists bool
	require.NoError(t, admin.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists))
	return exists
}

// age waits until every database created so far is older than the policy's
// sub-second thresholds.
func age() { time.Sleep(cleanupAge) }

func TestCleanupDropsAnAbandonedTestDatabase(t *testing.T) {
	t.Parallel()
	f := newCleanupFixture(t)
	name := f.create(t, f.policy.testPrefix+"abandoned", false)
	age()

	require.NoError(t, cleanupDatabases(context.Background(), f.admin, f.policy))
	require.False(t, f.exists(t, name))
}

func TestCleanupKeepsATestDatabaseWithOpenConnections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanupFixture(t)
	name := f.create(t, f.policy.testPrefix+"busy", false)
	databaseURL, err := withDatabase(f.url, name)
	require.NoError(t, err)
	conn, err := pgx.Connect(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close(context.Background())) })
	age()

	require.NoError(t, cleanupDatabases(ctx, f.admin, f.policy))
	require.True(t, f.exists(t, name))
	require.NoError(t, conn.Ping(ctx))
}

func TestCleanupKeepsADatabaseNewerThanTheThreshold(t *testing.T) {
	t.Parallel()
	f := newCleanupFixture(t)
	f.policy.testAge = time.Hour
	f.policy.tmplAge = time.Hour
	testDB := f.create(t, f.policy.testPrefix+"fresh", false)
	templateDB := f.create(t, f.policy.templatePrefix+"fresh", true)
	age()

	require.NoError(t, cleanupDatabases(context.Background(), f.admin, f.policy))
	t.Run("test database", func(t *testing.T) { require.True(t, f.exists(t, testDB)) })
	t.Run("template", func(t *testing.T) { require.True(t, f.exists(t, templateDB)) })
}

func TestCleanupDropsASupersededTemplateButNotTheRequestedOne(t *testing.T) {
	t.Parallel()
	f := newCleanupFixture(t)
	superseded := f.create(t, f.policy.templatePrefix+"old", true)
	keep := f.create(t, f.policy.keepTemplate, true)
	age()

	require.NoError(t, cleanupDatabases(context.Background(), f.admin, f.policy))
	t.Run("superseded template is dropped", func(t *testing.T) { require.False(t, f.exists(t, superseded)) })
	t.Run("requested template is kept", func(t *testing.T) { require.True(t, f.exists(t, keep)) })
}

func TestCleanupOnlyTouchesTheHarnessPrefixes(t *testing.T) {
	t.Parallel()
	f := newCleanupFixture(t)
	foreign := f.create(t, "mouseion_foreign_"+randomHex(t), false)
	age()

	require.NoError(t, cleanupDatabases(context.Background(), f.admin, f.policy))
	require.True(t, f.exists(t, foreign))
	require.Equal(t, "mouseion_t_", testDatabasePrefix)
	require.Equal(t, "mouseion_tmpl_", templateDatabasePrefix)
}

func TestACleanedUpTemplateIsRebuiltTransparently(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanupFixture(t)
	template := f.policy.templatePrefix + "rebuilt"
	f.policy.keepTemplate = "" // nothing is requested, so the template is superseded
	require.NoError(t, ensureTemplateDatabase(ctx, f.admin, f.url, template, migrateFreshTemplate))
	Cleanup(t, "rebuilt template", func() error {
		if _, err := f.admin.Exec(context.Background(),
			"ALTER DATABASE "+quoteIdent(template)+" WITH is_template false"); err != nil {
			return nil //nolint:nilerr // the database is already gone
		}
		return dropDatabase(context.Background(), f.url, template)
	})
	age()
	require.NoError(t, cleanupDatabases(ctx, f.admin, f.policy))
	require.False(t, f.exists(t, template))

	completeTemplates.Delete(template) // as cloneTemplate does when a clone finds it gone
	require.NoError(t, ensureTemplateDatabase(ctx, f.admin, f.url, template, migrateFreshTemplate))
	require.True(t, f.exists(t, template))
}

// templateFixture is a template name unique to one test, with its removal
// registered, for tests of how templates are built and cloned.
func templateFixture(t *testing.T) (adminURL, template string) {
	t.Helper()
	adminURL = integrationServerURL(t, context.Background())
	template = templateDatabasePrefix + "fx_" + randomHex(t)
	Cleanup(t, "template fixture", func() error { return dropTemplate(adminURL, template) })
	return adminURL, template
}

// dropTemplate removes template and its entry in completeTemplates.
func dropTemplate(adminURL, template string) (err error) {
	completeTemplates.Delete(template)
	admin, err := pgx.Connect(context.Background(), adminURL)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, admin.Close(context.Background())) }()
	if _, err = admin.Exec(context.Background(),
		"ALTER DATABASE "+quoteIdent(template)+" WITH is_template false"); err != nil {
		return nil // never built, or already gone
	}
	_, err = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+quoteIdent(template)+" WITH (FORCE)")
	return err
}

func connect(t *testing.T, databaseURL string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close(context.Background())) })
	return conn
}

// databaseName returns the database a testutil URL points at.
func databaseName(t *testing.T, databaseURL string) string {
	t.Helper()
	u, err := url.Parse(databaseURL)
	require.NoError(t, err)
	return strings.TrimPrefix(u.Path, "/")
}

func TestAFinishedTestLeavesNoCloneBehind(t *testing.T) {
	// The drop this test asserts happens only when the container is not
	// disposable; CI sets the variable for the whole run. The variable is
	// process-wide, so the test cannot run in parallel.
	t.Setenv(disposableTestContainerEnv, "")
	ctx := context.Background()
	admin := connect(t, integrationServerURL(t, ctx))
	var clone string
	t.Run("a test uses a clone and finishes", func(t *testing.T) {
		databaseURL, pool := Postgres(t, ctx, migrateFreshTemplate)
		clone = databaseName(t, databaseURL)
		_, err := pool.Exec(ctx, `CREATE TABLE finished_probe(id bigint)`)
		require.NoError(t, err)
	})

	// The finished test only queued its drop. TestMain performs this drain at
	// process exit; a run that exits with drops queued leaves them to the
	// age-based cleanup.
	drainCtx, cancel := context.WithTimeout(ctx, dropDrainTimeout)
	defer cancel()
	backgroundDropQueue.drain(drainCtx)
	require.False(t, databaseExists(t, admin, clone), "a finished test's clone is dropped once the queue drains")
}

// withContainerOwnership states whether the harness owns the container for a
// test that changes the process-wide resolution, and restores it afterwards.
func withContainerOwnership(t *testing.T, owned bool) {
	t.Helper()
	serverURL.Lock()
	previous := serverURL.containerOwned
	serverURL.containerOwned = owned
	serverURL.Unlock()
	t.Cleanup(func() {
		serverURL.Lock()
		serverURL.containerOwned = previous
		serverURL.Unlock()
	})
}

// drainBackgroundDrops waits for this process's queued drops to finish.
func drainBackgroundDrops(t *testing.T, ctx context.Context) {
	t.Helper()
	drainCtx, cancel := context.WithTimeout(ctx, dropDrainTimeout)
	defer cancel()
	backgroundDropQueue.drain(drainCtx)
}

// TestDisposableModeLeavesClonesOnlyForItsContainer holds that the opt-in
// skips drops only for a container the harness owns: the clone a test finishes
// with survives the queue draining for the harness's own container, while an
// external server outlives the run, so its clones must still be dropped.
func TestDisposableModeLeavesClonesOnlyForItsContainer(t *testing.T) {
	// The variable and the server ownership are process-wide, so this test
	// cannot run in parallel with the tests it would affect.
	t.Setenv(disposableTestContainerEnv, "1")
	ctx := context.Background()
	adminURL := integrationServerURL(t, ctx)
	admin := connect(t, adminURL)
	for _, tc := range []struct {
		name        string
		owned       bool
		wantRemains bool
	}{
		{name: "the harness's container keeps the clone", owned: true, wantRemains: true},
		{name: "an external server drops the clone", owned: false, wantRemains: false},
	} {
		var name string
		t.Run(tc.name, func(t *testing.T) {
			withContainerOwnership(t, tc.owned)
			t.Run("a test uses a clone and finishes", func(t *testing.T) {
				databaseURL, _ := Postgres(t, ctx, migrateFreshTemplate)
				name = databaseName(t, databaseURL)
			})
		})
		drainBackgroundDrops(t, ctx)
		require.Equal(t, tc.wantRemains, databaseExists(t, admin, name), tc.name)
		Cleanup(t, "disposable-mode clone", func() error {
			return dropDatabase(context.Background(), adminURL, name)
		})
	}
}

// TestDisposableModeForgetsAFinishedClonesStatements holds that a run which
// keeps its clones removes each finished clone's pg_stat_statements entries,
// so the run's statements stay under the limit and a late measurement is not
// evicted.
func TestDisposableModeForgetsAFinishedClonesStatements(t *testing.T) {
	// The variable and the server ownership are process-wide, so this test
	// cannot run in parallel with the tests it would affect.
	t.Setenv(disposableTestContainerEnv, "1")
	ctx := context.Background()
	adminURL := integrationServerURL(t, ctx)
	withContainerOwnership(t, true)

	var databaseURL, name, marker string
	var dbid uint32
	t.Run("a test uses a clone and finishes", func(t *testing.T) {
		var pool *pgxpool.Pool
		databaseURL, pool = Postgres(t, ctx, migrateFreshTemplate)
		name = databaseName(t, databaseURL)
		marker = "eviction_probe_" + randomHex(t)
		_, err := pool.Exec(ctx, "CREATE TABLE "+quoteIdent(marker)+"(id bigint)")
		require.NoError(t, err)
		// The table's name makes the statement text unique, so the test can
		// find the clone's entry.
		var rows int
		require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+quoteIdent(marker)).Scan(&rows))
		require.NoError(t, pool.QueryRow(ctx,
			`SELECT oid FROM pg_database WHERE datname=current_database()`).Scan(&dbid))
		var recorded int
		require.NoError(t, pool.QueryRow(ctx,
			`SELECT count(*) FROM pg_stat_statements WHERE dbid=$1 AND query LIKE '%' || $2 || '%'`,
			dbid, marker).Scan(&recorded))
		require.NotZero(t, recorded, "the clone's statements were recorded")
	})
	Cleanup(t, "clone kept by disposable-container mode", func() error {
		return dropDatabase(context.Background(), adminURL, name)
	})

	drainBackgroundDrops(t, ctx)

	// The clone stays, but a statement it recorded no longer has an entry.
	after := connect(t, databaseURL)
	var left int
	require.NoError(t, after.QueryRow(ctx,
		`SELECT count(*) FROM pg_stat_statements WHERE dbid=$1 AND query LIKE '%' || $2 || '%'`,
		dbid, marker).Scan(&left))
	require.Zero(t, left, "a finished clone's statements are forgotten")
}

func TestACloneStaysIsolatedWhileFinishedClonesAreDropped(t *testing.T) {
	// The drops this test asserts happen only when the container is not
	// disposable; CI sets the variable for the whole run. The variable is
	// process-wide, so the test cannot run in parallel.
	t.Setenv(disposableTestContainerEnv, "")
	ctx := context.Background()
	admin := connect(t, integrationServerURL(t, ctx))
	var finished string
	t.Run("an earlier test uses a clone and finishes", func(t *testing.T) {
		databaseURL, pool := Postgres(t, ctx, migrateFreshTemplate)
		finished = databaseName(t, databaseURL)
		_, err := pool.Exec(ctx, `CREATE TABLE earlier_probe(id bigint)`)
		require.NoError(t, err)
	})

	// The earlier clone's drop is queued. A later clone comes from the
	// template, so the pending drop neither removes it nor leaks the earlier
	// clone's table into it.
	laterURL, later := Postgres(t, ctx, migrateFreshTemplate)
	laterName := databaseName(t, laterURL)
	require.NotEqual(t, finished, laterName)
	var inherited bool
	require.NoError(t, later.QueryRow(ctx, `SELECT to_regclass('earlier_probe') IS NOT NULL`).Scan(&inherited))
	require.False(t, inherited, "a later clone does not inherit a finished clone's table")
	_, err := later.Exec(ctx, `CREATE TABLE later_probe(id bigint)`)
	require.NoError(t, err)

	drainCtx, cancel := context.WithTimeout(ctx, dropDrainTimeout)
	defer cancel()
	backgroundDropQueue.drain(drainCtx)
	require.False(t, databaseExists(t, admin, finished), "the finished clone is dropped")
	require.True(t, databaseExists(t, admin, laterName), "the later clone is still there")
	require.NoError(t, later.Ping(ctx))
}

func TestACompleteTemplateIsClonedWithoutALock(t *testing.T) {
	t.Parallel()
	adminURL, template := templateFixture(t)
	admin := connect(t, adminURL)
	require.NoError(t, ensureTemplateDatabase(context.Background(), admin, adminURL, template, migrateFreshTemplate))
	// Another session holds the template's lock, as a build would.
	holder := connect(t, adminURL)
	unlock, err := lockTemplate(context.Background(), holder, template)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, unlock()) })

	name := testDatabasePrefix + randomHex(t)
	Cleanup(t, "clone", func() error { return dropDatabase(context.Background(), adminURL, name) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	require.NoError(t, cloneTemplate(ctx, connect(t, adminURL), adminURL, name, template, migrateFreshTemplate))
}

func TestACloneRebuildsATemplateDroppedMidRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	adminURL, template := templateFixture(t)
	require.NoError(t, ensureTemplateDatabase(ctx, connect(t, adminURL), adminURL, template, migrateFreshTemplate))
	first := testDatabasePrefix + randomHex(t)
	second := testDatabasePrefix + randomHex(t)
	for _, name := range []string{first, second} {
		Cleanup(t, "clone", func() error { return dropDatabase(context.Background(), adminURL, name) })
	}
	require.NoError(t, cloneTemplate(ctx, connect(t, adminURL), adminURL, first, template, migrateFreshTemplate))

	// Another run's cleanup drops the template; this process still believes
	// it complete.
	admin := connect(t, adminURL)
	_, err := admin.Exec(ctx, "ALTER DATABASE "+quoteIdent(template)+" WITH is_template false")
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "DROP DATABASE "+quoteIdent(template))
	require.NoError(t, err)

	require.NoError(t, cloneTemplate(ctx, connect(t, adminURL), adminURL, second, template, migrateFreshTemplate))
	cloneURL, err := withDatabase(adminURL, second)
	require.NoError(t, err)
	var exists bool
	require.NoError(t, connect(t, cloneURL).QueryRow(ctx, `SELECT to_regclass('fresh_probe') IS NOT NULL`).Scan(&exists))
	require.True(t, exists)
}

func TestRepairTemplateReportsAnInvalidServerURL(t *testing.T) {
	t.Parallel()
	err := repairTemplateOnce(context.Background(), "://bad", "mouseion_bad_"+randomHex(t))
	require.Error(t, err)
}

func TestInstallDatabaseWorkExtensionReportsAnUnreachableDatabase(t *testing.T) {
	t.Parallel()
	err := installDatabaseWorkExtension(context.Background(), "://bad")
	require.ErrorContains(t, err, "open template database")
}

func TestNamedMigrateKeyAcceptsANamedFunction(t *testing.T) {
	t.Parallel()
	key, err := namedMigrateKey(migrateFreshTemplate)
	require.NoError(t, err)
	require.Contains(t, key, "migrateFreshTemplate")
}

func TestNamedMigrateKeyRejectsAnAnonymousFunction(t *testing.T) {
	t.Parallel()
	_, err := namedMigrateKey(func(string) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "testutil.PostgresAt")
	require.Contains(t, err.Error(), "key")
}

func TestNamedMigrateKeyRejectsARangeOverFuncClosure(t *testing.T) {
	t.Parallel()
	var err error
	for range func(yield func(int) bool) { yield(1) } {
		_, err = namedMigrateKey(func(string) error { return nil })
	}
	require.Error(t, err)
}

func TestExplicitMigrateKeyRejectsABlankKey(t *testing.T) {
	t.Parallel()
	_, err := explicitMigrateKey("  ")
	require.ErrorContains(t, err, "non-empty key")
}

func TestExplicitMigrateKeyKeepsAKeyApartFromAFunctionName(t *testing.T) {
	t.Parallel()
	key, err := explicitMigrateKey("application before migration 000125")
	require.NoError(t, err)
	require.Equal(t, "key:application before migration 000125", key)
}

func TestTemplateDatabaseNameFollowsTheKeyNotTheFunction(t *testing.T) {
	t.Parallel()
	first := templateDatabaseName("key:a")
	require.Equal(t, first, templateDatabaseName("key:"+"a"))
	require.NotEqual(t, templateDatabaseName("key:a"), templateDatabaseName("key:b"))
}

// TestTemplateDatabaseNameCoversTheTestBuildForAnExplicitKey holds that a
// fixture template is rebuilt when the test code that seeds it changes, while
// a named migrate function's template stays shared across packages and builds.
func TestTemplateDatabaseNameCoversTheTestBuildForAnExplicitKey(t *testing.T) {
	t.Parallel()
	named := templateDatabaseNameForBuild("func:example.migrate", "build-a")
	require.Equal(t, named, templateDatabaseNameForBuild("func:example.migrate", "build-b"),
		"a named migrate function builds schema from the migrations, so every build shares it")
	fixture := templateDatabaseNameForBuild(explicitKeyPrefix+"scale fixture", "build-a")
	require.NotEqual(t, fixture, templateDatabaseNameForBuild(explicitKeyPrefix+"scale fixture", "build-b"),
		"changed test code must not clone a fixture seeded by the old code")
	require.NotEmpty(t, testBinaryDigest(), "the running test binary identifies an explicit template")
}

func TestCloneNameRecordsItsOwner(t *testing.T) {
	t.Parallel()
	if bootID() == "" {
		t.Skip("this platform has no boot identity")
	}
	pid, boot, ok := cloneOwner(cloneName())
	require.True(t, ok)
	require.Equal(t, os.Getpid(), pid)
	require.Equal(t, bootID(), boot)

	_, _, ok = cloneOwner(testDatabasePrefix + randomHex(t))
	require.False(t, ok, "a clone from an earlier harness records no owner")
}

// deadPID returns a process id beyond the kernel's PID range, so no process
// can own it.
func deadPID(t *testing.T) int {
	t.Helper()
	raw, err := os.ReadFile("/proc/sys/kernel/pid_max")
	require.NoError(t, err, "this test needs /proc/sys/kernel/pid_max")
	pidMax, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	require.NoError(t, err)
	return pidMax
}

// TestCleanupDropsOnlyACloneWhoseProcessIsGone creates the four kinds of clone
// the orphan cleanup must tell apart: one whose process is gone, one whose
// process is gone but a session still uses it, one whose process is this test's,
// and one from an earlier harness that records no owner.
func TestCleanupDropsOnlyACloneWhoseProcessIsGone(t *testing.T) {
	t.Parallel()
	if bootID() == "" {
		t.Skip("this platform has no boot identity")
	}
	ctx := context.Background()
	adminURL := integrationServerURL(t, ctx)
	admin := connect(t, adminURL)
	live := cloneName()
	gone := fmt.Sprintf("%s%d_%s_%s", testDatabasePrefix, deadPID(t), bootID(), randomSuffix())
	busy := fmt.Sprintf("%s%d_%s_%s", testDatabasePrefix, deadPID(t), bootID(), randomSuffix())
	legacy := testDatabasePrefix + randomSuffix()
	for _, name := range []string{live, gone, busy, legacy} {
		_, err := admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(name))
		require.NoError(t, err)
		Cleanup(t, "orphan cleanup fixture", func() error {
			return dropDatabase(context.Background(), adminURL, name)
		})
	}
	busyURL, err := withDatabase(adminURL, busy)
	require.NoError(t, err)
	busyConn, err := pgx.Connect(ctx, busyURL)
	require.NoError(t, err)

	require.NoError(t, cleanupOrphanedClones(ctx, admin))
	t.Run("a gone process's clone is dropped", func(t *testing.T) {
		require.False(t, databaseExists(t, admin, gone))
	})
	t.Run("a live process's clone is kept", func(t *testing.T) {
		require.True(t, databaseExists(t, admin, live))
	})
	t.Run("a clone an earlier harness made is kept", func(t *testing.T) {
		require.True(t, databaseExists(t, admin, legacy))
	})
	t.Run("a clone a session uses is kept", func(t *testing.T) {
		require.True(t, databaseExists(t, admin, busy))
	})

	// Close sends Terminate without waiting for the server backend to exit, so
	// pg_stat_activity can list the session for a moment after it returns.
	require.NoError(t, busyConn.Close(ctx))
	Eventually(t, shutdownTimeout, "the closed session leaves pg_stat_activity", func() (bool, string) {
		var sessions int
		require.NoError(t, admin.QueryRow(ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE datname = $1`, busy).Scan(&sessions))
		return sessions == 0, fmt.Sprintf("%d sessions on %s", sessions, busy)
	})
	require.NoError(t, cleanupOrphanedClones(ctx, admin))
	require.False(t, databaseExists(t, admin, busy),
		"once the session ends, a gone process's clone is dropped")
}

// TestDrainStopsWhenItsContextEnds holds that a drain whose deadline passes
// returns with drops still queued, leaving them to the age-based cleanup,
// instead of waiting forever.
func TestDrainStopsWhenItsContextEnds(t *testing.T) {
	t.Parallel()
	q := &backgroundDrops{}
	q.idle = sync.NewCond(&q.mu)
	q.enqueue(backgroundDrop{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		q.drain(ctx)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a drain ignored its ended context")
	}
}

// failingReader fails instead of yielding bytes, standing in for a read of the
// test binary that fails partway through.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

// TestDigestReaderReturnsNothingWhenTheReadFails holds that a binary whose
// read fails contributes no digest, leaving the key and migrations to identify
// the template.
func TestDigestReaderReturnsNothingWhenTheReadFails(t *testing.T) {
	t.Parallel()
	require.Empty(t, digestReader(failingReader{}))
}

// TestDigestTestBinaryAtReturnsNothingForAnUnreadableFile holds the same for a
// binary that cannot be opened.
func TestDigestTestBinaryAtReturnsNothingForAnUnreadableFile(t *testing.T) {
	t.Parallel()
	require.Empty(t, digestTestBinaryAt(filepath.Join(t.TempDir(), "absent-test-binary")))
}

// TestBootIDFromFileReportsNoBootWithoutTheFile holds that a platform without
// the kernel's boot identity reports none, which cloneOwnerAlive reads as
// "another boot", never as "the same boot".
func TestBootIDFromFileReportsNoBootWithoutTheFile(t *testing.T) {
	t.Parallel()
	require.Empty(t, bootIDFromFile(filepath.Join(t.TempDir(), "absent-boot_id")))
	if bootID() == "" {
		t.Skip("this platform has no boot identity")
	}
	require.Equal(t, bootID(), bootIDFromFile(bootIDFile))
	require.Len(t, bootID(), 8)
}

// TestCloneOwnerRejectsNamesItCannotAttribute holds that a name the harness did
// not mint, or one whose owner and suffix are malformed, is left to the
// age-based cleanup instead of being attributed to a process.
func TestCloneOwnerRejectsNamesItCannotAttribute(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"not_a_clone",
		"other_t_123_01234567_0123456789abcdef",
		testDatabasePrefix + "0_01234567_0123456789abcdef",
		testDatabasePrefix + "-1_01234567_0123456789abcdef",
		testDatabasePrefix + "123_01234567",
		testDatabasePrefix + "123_012345_0123456789abcdef",
		testDatabasePrefix + "123_01234567_0123456789abcde",
		testDatabasePrefix + "123_01234567_0123456789abcdeg",
	} {
		_, _, ok := cloneOwner(name)
		require.False(t, ok, name)
	}
}

// TestCloneOwnerAliveNeedsThisBoot holds that a clone from another boot has no
// live owner here, so a killed run's clone from before a reboot is reaped
// rather than kept until the age-based cleanup.
func TestCloneOwnerAliveNeedsThisBoot(t *testing.T) {
	t.Parallel()
	require.True(t, cloneOwnerAlive(os.Getpid(), bootID()), "the running test's own process owns its clones")
	other := "00000000"
	if bootID() == other {
		other = "11111111"
	}
	require.False(t, cloneOwnerAlive(os.Getpid(), other), "a clone from another boot has no live owner here")
}

// TestCleanupOrphanedClonesReportsAFailedListing holds that a cleanup whose
// listing query fails reports it rather than silently dropping nothing.
func TestCleanupOrphanedClonesReportsAFailedListing(t *testing.T) {
	t.Parallel()
	admin := connect(t, integrationServerURL(t, context.Background()))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorContains(t, cleanupOrphanedClones(ctx, admin), "list orphaned clones")
}

// TestDropOrphanedClonesReportsACloneItCannotDrop holds that a listed clone
// whose owner is gone and that cannot be dropped is reported, so the next run
// retries it, while a name the harness cannot attribute is skipped.
func TestDropOrphanedClonesReportsACloneItCannotDrop(t *testing.T) {
	t.Parallel()
	if bootID() == "" {
		t.Skip("this platform has no boot identity")
	}
	admin := connect(t, integrationServerURL(t, context.Background()))
	gone := fmt.Sprintf("%s%d_%s_%s", testDatabasePrefix, deadPID(t), bootID(), randomSuffix())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := dropOrphanedClones(ctx, admin, []string{"not_a_clone", gone})
	require.ErrorContains(t, err, "drop orphaned clone")
}

// TestForgetCloneStatementsReportsAnUnreachableDatabase holds that forgetting a
// finished clone's statements reports a database it cannot open, so the caller
// can log it; the queue itself continues.
func TestForgetCloneStatementsReportsAnUnreachableDatabase(t *testing.T) {
	t.Parallel()
	require.Error(t, forgetCloneStatements(context.Background(), "://bad"))
}
