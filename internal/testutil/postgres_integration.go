//go:build integration

package testutil

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

// integrationLockKey is the first key of every template lock. The second key
// is a hash of the template's name, so each template has its own lock and
// builds of different templates run concurrently. Locks are taken in the
// server's maintenance database, never in a test database.
const integrationLockKey = 90420009

var serverURL struct {
	sync.Mutex
	url string
	// containerOwned reports whether url is this harness's own Testcontainers
	// container (started or reused), not an external server or the localhost
	// fallback. Only an owned container dies with the run, which is what
	// disposable-container mode relies on.
	containerOwned bool
}

// Postgres returns a private database for t, cloned from a template database
// that migrate built once per migration set. Tests therefore neither share
// state nor wait for one another, and package processes run concurrently.
//
// The template is identified by migrate's function name, so migrate must be a
// named function. An anonymous function (a closure) fails the test: pass it to
// PostgresAt with a key that states the schema it builds.
//
// It starts (or reuses) a named PostgreSQL container unless an external test
// server was explicitly configured. If Testcontainers cannot reach Docker, it
// preserves the legacy localhost fallback. An external server's role needs the
// CREATEDB privilege. migrate must install every schema the test needs,
// including River's schema.
func Postgres(t *testing.T, ctx context.Context, migrate func(string) error) (string, *pgxpool.Pool) {
	t.Helper()
	key, err := namedMigrateKey(migrate)
	require.NoError(t, err)
	return postgresWithKey(t, ctx, key, migrate)
}

// PostgresAt is Postgres for a migrate function that is not a named function,
// such as a closure that stops the schema at one migration. key states the
// schema state migrate builds, for example "application before migration
// 000125". Tests that pass the same key share one template, so the key must
// determine the schema completely: never reuse one for different migrate
// behaviour, and never let migrate depend on a variable the key does not
// name. The template's identity also covers the embedded migrations and the
// migration library versions, so key need not name those.
func PostgresAt(t *testing.T, ctx context.Context, key string, migrate func(string) error) (string, *pgxpool.Pool) {
	t.Helper()
	explicit, err := explicitMigrateKey(key)
	require.NoError(t, err)
	return postgresWithKey(t, ctx, explicit, migrate)
}

// explicitKeyPrefix marks a caller-stated key in a template's identity, as
// opposed to a named migrate function.
const explicitKeyPrefix = "key:"

// explicitMigrateKey returns the template key for a caller-stated key, and an
// error, telling the caller how to fix the call, for an empty one.
func explicitMigrateKey(key string) (string, error) {
	if strings.TrimSpace(key) == "" {
		return "", errors.New("testutil.PostgresAt needs a non-empty key that states the schema state, " +
			`for example "application before migration 000125"`)
	}
	return explicitKeyPrefix + key, nil
}

// closureName matches the runtime name of an anonymous function, such as
// "pkg.TestFoo.func1", "pkg.TestFoo.func1.2", or, for a function literal in a
// range-over-function loop, "pkg.TestFoo-range1".
var closureName = regexp.MustCompile(`\.func\d+(\.|$)|-range\d+`)

// namedMigrateKey returns the template key for a named migrate function and an
// error, telling the caller how to fix the call, for an anonymous one.
func namedMigrateKey(migrate func(string) error) (string, error) {
	name := runtime.FuncForPC(reflect.ValueOf(migrate).Pointer()).Name()
	if closureName.MatchString(name) {
		return "", fmt.Errorf("testutil.Postgres was given an anonymous migrate function (%s), "+
			"which cannot identify its template; call testutil.PostgresAt with a key that states "+
			`the schema state it builds, for example "application before migration 000125"`, name)
	}
	return "func:" + name, nil
}

func postgresWithKey(t *testing.T, ctx context.Context, key string, migrate func(string) error) (string, *pgxpool.Pool) {
	t.Helper()
	adminURL := integrationServerURL(t, ctx)
	name := cloneName()
	databaseURL, err := withDatabase(adminURL, name)
	require.NoError(t, err, "build a clone URL from the integration server URL")
	if err := createDatabase(ctx, adminURL, name, key, migrate); err != nil {
		t.Fatalf("create integration database: %v", err)
	}
	// A finished test hands its clone to the background queue instead of
	// waiting for PostgreSQL 19's forced checkpoint. The queue works only on
	// names this process created. Anything a process exits with still queued is
	// reaped by the age-based cleanup on the next run.
	//
	// A disposable container is removed with the run, so dropping its clones
	// only buys checkpoints for databases about to disappear. The mode is
	// opt-in, and it only applies to the container this harness owns: an
	// external server outlives the run, so its clones must still be dropped.
	// A clone the run keeps also keeps its statements, so its cleanup forgets
	// them instead: pg_stat_statements is bounded, and a measurement late in
	// the run must not see another test's statements evicted.
	forgetClone := disposableTestContainer() && ownsContainer()
	t.Cleanup(func() {
		backgroundDropQueue.enqueue(backgroundDrop{
			adminURL: adminURL, databaseURL: databaseURL, name: name, forgetStatements: forgetClone,
		})
	})

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open integration database: %v", err)
	}
	// Registered after the drop is queued so the pool closes first.
	t.Cleanup(pool.Close)
	if err = pool.Ping(ctx); err != nil {
		t.Fatalf("ping integration database: %v", err)
	}
	return databaseURL, pool
}

// integrationServerURL resolves the server once per process; asking
// Testcontainers for the reused container on every test costs a Docker lookup
// and readiness wait each time.
func integrationServerURL(t *testing.T, ctx context.Context) string {
	t.Helper()
	serverURL.Lock()
	defer serverURL.Unlock()
	if serverURL.url != "" {
		return serverURL.url
	}

	databaseURL, explicit := externalDatabaseURL()
	if !explicit {
		databaseURL = startSharedTestContainer(t, ctx, databaseURL)
	}
	serverURL.url = databaseURL
	return databaseURL
}

// startSharedTestContainer starts or reuses the named Testcontainers server and
// returns its connection URL, falling back to fallback when Testcontainers is
// unavailable. Callers hold serverURL's lock.
func startSharedTestContainer(t *testing.T, ctx context.Context, fallback string) string {
	t.Helper()
	// The named server is shared across package processes; leave it alive
	// for the next process instead of letting Ryuk reap it at process exit.
	// os.Setenv, not t.Setenv: the first caller may be a parallel test, and
	// the setting must outlive it anyway.
	require.NoError(t, os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")) //nolint:usetesting // t.Setenv panics in a parallel test and would end with the test
	// Keep the image major version in step with postgres in compose.yaml, and the
	// reuse name below carries it: reuse matches by name and ignores the image.
	container, err := postgres.Run(ctx, "postgres:19-alpine",
		postgres.WithDatabase("mouseion_test"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres"),
		postgres.BasicWaitStrategies(),
		// Concurrent package processes each hold pools and River clients.
		// pg_stat_statements must be preloaded, and track=all includes
		// statements nested in functions, which database-work tests measure.
		// A generous max keeps every parallel test database's statements
		// from evicting another's; an evicted statement would under-count.
		// The server is disposable, so durability is off: cloning a test
		// database per test writes a great deal of WAL, and the suite ran about twice
		// as slowly in CI on PostgreSQL 19 as on 16.
		testcontainers.WithCmdArgs(
			"-c", "max_connections=300",
			"-c", "fsync=off",
			"-c", "synchronous_commit=off",
			"-c", "full_page_writes=off",
			"-c", "shared_preload_libraries=pg_stat_statements",
			"-c", "pg_stat_statements.track=all",
			"-c", "pg_stat_statements.max=100000",
			"-c", "compute_query_id=on",
		),
		// Parallel queries allocate dynamic shared memory in /dev/shm,
		// which Docker caps at 64 MB by default; the parallel suite's many
		// databases exhausted it ("could not resize shared memory
		// segment", #3435). A 1 GB tmpfs replaces Docker's default mount.
		// A reused container keeps the size it was created with.
		testcontainers.WithTmpfs(map[string]string{"/dev/shm": "rw,nosuid,nodev,size=1g"}),
		testcontainers.WithReuseByName("mouseion-test-postgres-19"),
	)
	if err != nil {
		t.Logf("Testcontainers unavailable; using external PostgreSQL fallback %s: %v", fallback, err)
		return fallback
	}
	databaseURL, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("get PostgreSQL container connection string: %v", err)
	}
	serverURL.containerOwned = true
	return databaseURL
}

// ownsContainer reports whether the resolved server is this harness's own
// Testcontainers container, which dies with the run.
func ownsContainer() bool {
	serverURL.Lock()
	defer serverURL.Unlock()
	return serverURL.containerOwned
}

// createDatabase clones name from the template database for migrate.
func createDatabase(ctx context.Context, adminURL, name, key string, migrate func(string) error) (err error) {
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return fmt.Errorf("open integration server: %w", err)
	}
	defer func() { err = errors.Join(err, admin.Close(context.Background())) }()
	return cloneTemplate(ctx, admin, adminURL, name, templateDatabaseName(key), migrate)
}

// SQLSTATEs of the clone failures worth retrying.
const (
	sqlstateInvalidCatalogName = "3D000" // the template does not exist
	sqlstateObjectInUse        = "55006" // a session is connected to the template
)

// maxCloneAttempts bounds the retries of a clone that failed for a transient
// reason; each is a rebuild or a short wait.
const maxCloneAttempts = 100

// cloneTemplate clones name from template. A template this process has seen
// complete is cloned without a lock. If the clone fails because the template
// was dropped since (by another run's cleanup), it is rebuilt and the clone
// retried; if another session is connected to the template (a process
// repairing it), the clone waits and retries.
func cloneTemplate(ctx context.Context, admin *pgx.Conn, adminURL, name, template string, migrate func(string) error) error {
	var err error
	for range maxCloneAttempts {
		if _, known := completeTemplates.Load(template); !known {
			if err = ensureTemplateDatabase(ctx, admin, adminURL, template, migrate); err != nil {
				return fmt.Errorf("prepare template database: %w", err)
			}
			// Housekeeping must never fail the test that happens to run it;
			// a database it cannot drop is retried by the next run. It runs
			// once per process and template, not before every clone.
			cleanupOnOwnConnection(ctx, adminURL, defaultCleanup(template))
		}
		_, err = admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(name)+" TEMPLATE "+quoteIdent(template))
		switch pgErrorCode(err) {
		case sqlstateInvalidCatalogName:
			// The template was dropped after this process saw it complete.
			completeTemplates.Delete(template)
		case sqlstateObjectInUse:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		default:
			return err
		}
	}
	return fmt.Errorf("clone template %s: %w", template, err)
}

func pgErrorCode(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.Code
	}
	return ""
}

// cleanupOnOwnConnection runs cleanupDatabases on a separate connection with
// its own time budget, so a slow or failing cleanup cannot leave the clone's
// connection or context in a bad state. Errors are ignored.
func cleanupOnOwnConnection(ctx context.Context, adminURL string, policy cleanupPolicy) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close(context.Background()) }() //nolint:errcheck // best-effort housekeeping
	_ = cleanupDatabases(ctx, conn, policy)                 //nolint:errcheck // a database it cannot drop is retried by the next run
	if ownsContainer() {
		orphanCleanupOnce.Do(func() {
			// A clone a killed process left behind has no open session and an
			// owner that is gone, so it need not wait for the age threshold.
			_ = cleanupOrphanedClones(ctx, conn) //nolint:errcheck // a database it cannot drop is retried by the next run
		})
	}
}

// Name prefixes of the databases this harness creates. Cleanup touches
// nothing else, so it is safe on an external server.
const (
	testDatabasePrefix     = "mouseion_t_"
	templateDatabasePrefix = "mouseion_tmpl_"
)

// cleanupPolicy selects the databases cleanupDatabases drops.
type cleanupPolicy struct {
	testPrefix, templatePrefix string
	// keepTemplate is the template being requested; it is never dropped.
	keepTemplate     string
	testAge, tmplAge time.Duration
}

func defaultCleanup(keepTemplate string) cleanupPolicy {
	return cleanupPolicy{
		testPrefix:     testDatabasePrefix,
		templatePrefix: templateDatabasePrefix,
		keepTemplate:   keepTemplate,
		testAge:        6 * time.Hour,
		tmplAge:        24 * time.Hour,
	}
}

// cleanupDatabases drops abandoned test databases (no open connection, older
// than policy.testAge) and superseded templates (older than policy.tmplAge).
// A database's age is the modification time of its PG_VERSION file, written
// when it is created. Nothing is forced: a database that is in use makes its
// drop fail and is skipped. The caller holds the template lock.
func cleanupDatabases(ctx context.Context, admin *pgx.Conn, policy cleanupPolicy) error {
	rows, err := admin.Query(ctx, `
SELECT d.datname, d.datistemplate
FROM pg_database d
WHERE d.datname <> $3
  AND (
    (starts_with(d.datname, $1)
      AND NOT EXISTS (SELECT 1 FROM pg_stat_activity a WHERE a.datname = d.datname)
      AND (pg_stat_file('base/' || d.oid || '/PG_VERSION', true)).modification < now() - make_interval(secs => $4))
    OR
    (starts_with(d.datname, $2)
      AND (pg_stat_file('base/' || d.oid || '/PG_VERSION', true)).modification < now() - make_interval(secs => $5))
  )`, policy.testPrefix, policy.templatePrefix, policy.keepTemplate,
		policy.testAge.Seconds(), policy.tmplAge.Seconds())
	if err != nil {
		return fmt.Errorf("list abandoned databases: %w", err)
	}
	type candidate struct {
		name       string
		isTemplate bool
	}
	candidates, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (candidate, error) {
		var c candidate
		return c, row.Scan(&c.name, &c.isTemplate)
	})
	if err != nil {
		return fmt.Errorf("list abandoned databases: %w", err)
	}
	var errs []error
	for _, c := range candidates {
		if err = dropCandidate(ctx, admin, policy, c.name, c.isTemplate); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// dropCandidate drops one abandoned database. A template is dropped only
// while its lock is free, so it is never dropped while being built; a
// template that is being cloned has open sessions, which fail the drop.
func dropCandidate(ctx context.Context, admin *pgx.Conn, policy cleanupPolicy, name string, isTemplate bool) (err error) {
	if strings.HasPrefix(name, policy.templatePrefix) {
		var unlock func() error
		var locked bool
		unlock, locked, err = tryLockTemplate(ctx, admin, name)
		if err != nil || !locked {
			return err
		}
		defer func() { err = errors.Join(err, unlock()) }()
		// The listing is stale: another run may have dropped this template and
		// published a fresh one under the name while this waited. Judge the
		// database that exists now.
		err = admin.QueryRow(ctx, `
SELECT d.datistemplate FROM pg_database d
WHERE d.datname = $1
  AND (pg_stat_file('base/' || d.oid || '/PG_VERSION', true)).modification < now() - make_interval(secs => $2)`,
			name, policy.tmplAge.Seconds()).Scan(&isTemplate)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	if isTemplate {
		// A template cannot be dropped until it stops being one.
		if _, err = admin.Exec(ctx, "ALTER DATABASE "+quoteIdent(name)+" WITH is_template false"); err != nil {
			return err
		}
	}
	if _, err = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(name)); err != nil {
		if isTemplate {
			// Still in use: restore it as a completed template.
			_, restoreErr := admin.Exec(ctx, "ALTER DATABASE "+quoteIdent(name)+" WITH is_template true")
			err = errors.Join(err, restoreErr)
		}
		return err
	}
	return nil
}

// lockTemplate takes template's lock on admin's session and returns the
// function that releases it.
func lockTemplate(ctx context.Context, admin *pgx.Conn, template string) (func() error, error) {
	if _, err := admin.Exec(ctx, `SELECT pg_advisory_lock($1::int, hashtext($2))`, integrationLockKey, template); err != nil {
		return nil, fmt.Errorf("lock template build: %w", err)
	}
	return unlockTemplate(admin, template), nil
}

// tryLockTemplate is lockTemplate without the wait; locked is false when
// another session holds the lock.
func tryLockTemplate(ctx context.Context, admin *pgx.Conn, template string) (unlock func() error, locked bool, err error) {
	err = admin.QueryRow(ctx, `SELECT pg_try_advisory_lock($1::int, hashtext($2))`, integrationLockKey, template).Scan(&locked)
	if err != nil || !locked {
		return nil, false, err
	}
	return unlockTemplate(admin, template), true, nil
}

func unlockTemplate(admin *pgx.Conn, template string) func() error {
	return func() error {
		_, err := admin.Exec(context.Background(), `SELECT pg_advisory_unlock($1::int, hashtext($2))`, integrationLockKey, template)
		return err
	}
}

// ensureTemplateDatabase builds template under its own lock, so builds of
// different templates run concurrently and a template wanted by several
// processes is built once.
func ensureTemplateDatabase(ctx context.Context, admin *pgx.Conn, adminURL, template string, migrate func(string) error) (err error) {
	unlock, err := lockTemplate(ctx, admin, template)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	if _, known := completeTemplates.Load(template); known {
		// Another test in this process finished it while this one waited.
		return nil
	}
	return buildTemplateDatabase(ctx, admin, adminURL, template, migrate)
}

// buildTemplateDatabase builds template with migrate unless a completed build
// exists; is_template marks completion, so an interrupted build is rebuilt. A
// completed template is repaired once per process too, because a template
// built before the database-work extension existed would keep cloning without
// it. The caller holds the template's lock.
func buildTemplateDatabase(ctx context.Context, admin *pgx.Conn, adminURL, template string, migrate func(string) error) (err error) {
	var complete bool
	err = admin.QueryRow(ctx, `SELECT datistemplate FROM pg_database WHERE datname=$1`, template).Scan(&complete)
	if err == nil && complete {
		return repairTemplateOnce(ctx, adminURL, template)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(template)+" WITH (FORCE)"); err != nil {
		return err
	}
	// Build under a scratch name and rename once complete, so the template's
	// own name never exists half built: a process with a stale entry in
	// completeTemplates clones without a lock and must never find a partial
	// database there.
	building := template + "_b" + randomSuffix()
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(building)); err != nil {
		return err
	}
	buildingURL, err := withDatabase(adminURL, building)
	if err != nil {
		return err
	}
	if err = migrate(buildingURL); err != nil {
		return fmt.Errorf("migrate template database: %w", err)
	}
	if installErr := installDatabaseWorkExtension(ctx, buildingURL); installErr != nil {
		return installErr
	}
	if _, err = admin.Exec(ctx, "ALTER DATABASE "+quoteIdent(building)+" WITH is_template true"); err != nil {
		return err
	}
	if _, err = admin.Exec(ctx, "ALTER DATABASE "+quoteIdent(building)+" RENAME TO "+quoteIdent(template)); err != nil {
		return fmt.Errorf("complete template database: %w", err)
	}
	completeTemplates.Store(template, true)
	return nil
}

// completeTemplates holds the templates this process has seen complete and
// checked for the database-work extension. Later clones of one take no lock,
// and the check is not repeated: nothing removes the extension from a
// template. A clone that finds the template dropped removes its entry.
var completeTemplates sync.Map

// repairTemplateOnce installs the database-work extension in a completed
// template the first time this process clones it. The caller holds the
// template's lock.
func repairTemplateOnce(ctx context.Context, adminURL, template string) error {
	if _, repaired := completeTemplates.Load(template); repaired {
		return nil
	}
	templateURL, err := withDatabase(adminURL, template)
	if err != nil {
		return err
	}
	if err := installDatabaseWorkExtension(ctx, templateURL); err != nil {
		return err
	}
	completeTemplates.Store(template, true)
	return nil
}

// installDatabaseWorkExtension creates pg_stat_statements in the template
// database if it is missing. It is test infrastructure, not application schema,
// so it is deliberately outside migrate: every test database is cloned from the
// template and inherits the extension.
func installDatabaseWorkExtension(ctx context.Context, templateURL string) (err error) {
	conn, err := pgx.Connect(ctx, templateURL)
	if err != nil {
		return fmt.Errorf("open template database: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close(context.Background())) }()
	if _, err = conn.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_stat_statements"); err != nil {
		return fmt.Errorf("create pg_stat_statements in template database: %w\n%s", err, pgStatStatementsHint)
	}
	return nil
}

// templateDatabaseName identifies the schema a template holds: the caller's
// key, the embedded migrations, and the migration library versions (River's
// schema comes from its module version).
func templateDatabaseName(key string) string {
	return templateDatabaseNameForBuild(key, testBinaryDigest())
}

// templateDatabaseNameForBuild is templateDatabaseName for a stated build. An
// explicit key (PostgresAt) may name a fixture that test code seeds, and no
// migration records the seeding, so the template also covers the running test
// binary's build: changed test code gets a fresh template instead of a stale
// fixture, and an unchanged build keeps the same name across runs. A named
// migrate function (Postgres) builds application schema only, which the
// migrations below define, so its template is shared across packages and
// builds.
func templateDatabaseNameForBuild(key, build string) string {
	h := sha256.New()
	h.Write([]byte(key + "\n"))
	if strings.HasPrefix(key, explicitKeyPrefix) {
		h.Write([]byte("build:" + build + "\n"))
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if strings.HasPrefix(dep.Path, "github.com/riverqueue/") || strings.HasPrefix(dep.Path, "github.com/golang-migrate/") {
				h.Write([]byte(dep.Path + " " + dep.Version + "\n"))
			}
		}
	}
	err := fs.WalkDir(migrations.FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(migrations.FS, path)
		header := fmt.Sprintf("%s %d\n", path, len(content))
		h.Write([]byte(header))
		h.Write(content)
		return err
	})
	if err != nil {
		panic(fmt.Sprintf("hash embedded migrations: %v", err))
	}
	return templateDatabasePrefix + hex.EncodeToString(h.Sum(nil))[:16]
}

var (
	testBinaryDigestOnce  sync.Once
	testBinaryDigestValue string
)

// testBinaryDigest hashes the running test binary once. Go builds are
// reproducible, so unchanged test code keeps the same digest and its templates
// are reused across runs; changed test code gets a fresh template instead of a
// fixture seeded by old code. A binary that cannot be read contributes
// nothing, leaving the key and migrations to identify the template.
func testBinaryDigest() string {
	testBinaryDigestOnce.Do(func() {
		path, _ := os.Executable() //nolint:errcheck // an unavailable path hashes to nothing, the same as an unreadable binary
		testBinaryDigestValue = digestTestBinaryAt(path)
	})
	return testBinaryDigestValue
}

// digestTestBinaryAt hashes the binary at path. It returns "" when the file
// cannot be read, so a binary the harness cannot hash contributes nothing.
func digestTestBinaryAt(path string) string {
	file, err := os.Open(path) //nolint:gosec // the running test binary's own path
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }() //nolint:errcheck // read-only, and a close error changes nothing
	return digestReader(file)
}

// digestReader hashes r and returns the first 16 hex characters of the digest,
// or "" when reading it fails.
func digestReader(r io.Reader) string {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

var (
	bootIDOnce  sync.Once
	bootIDValue string
)

// bootID is an 8-hex-character identity of this machine's current boot, or
// empty where the platform has none. A clone records it with its owner's
// process, so a clone from another boot (or another host) is known to have no
// live owner.
func bootID() string {
	bootIDOnce.Do(func() { bootIDValue = bootIDFromFile(bootIDFile) })
	return bootIDValue
}

// bootIDFile is where the kernel reports the current boot's identity. A
// platform without it reports none, and a clone from that platform is known to
// have no live owner here.
const bootIDFile = "/proc/sys/kernel/random/boot_id"

// bootIDFromFile reads the boot identity from path, or returns "" when the
// platform has none.
func bootIDFromFile(path string) string {
	id, err := os.ReadFile(path) //nolint:gosec // the kernel's boot identity, or a test's stand-in path
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(id)
	return hex.EncodeToString(sum[:])[:8]
}

// cloneName is a test database clone's name. It encodes the creating process
// and boot so a later run can tell that a killed run's clone has no owner;
// the random suffix keeps names unique within a run.
func cloneName() string {
	return fmt.Sprintf("%s%d_%s_%s", testDatabasePrefix, os.Getpid(), bootID(), randomSuffix())
}

// cloneOwner reads the process and boot a clone name records. It reports false
// for a name without them, such as one an earlier harness made, which only the
// age-based cleanup may drop.
func cloneOwner(name string) (pid int, boot string, ok bool) {
	rest, found := strings.CutPrefix(name, testDatabasePrefix)
	if !found {
		return 0, "", false
	}
	parts := strings.Split(rest, "_")
	if len(parts) != 3 {
		return 0, "", false
	}
	pid, err := strconv.Atoi(parts[0])
	if err != nil || pid <= 0 {
		return 0, "", false
	}
	if len(parts[1]) != 8 || len(parts[2]) != 16 {
		return 0, "", false
	}
	if _, err := hex.DecodeString(parts[1] + parts[2]); err != nil {
		return 0, "", false
	}
	return pid, parts[1], true
}

// cloneOwnerAlive reports whether the process that made a clone may still be
// running it: the clone is from this boot and its process exists. A pid reused
// by another process keeps the clone until the age-based cleanup, which is the
// safe direction.
func cloneOwnerAlive(pid int, boot string) bool {
	if boot != bootID() {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// cleanupOrphanedClones drops clones whose creating process is gone and that no
// session uses, so a killed run does not wait for the age threshold to release
// its databases. It never drops a clone whose process may still be running.
func cleanupOrphanedClones(ctx context.Context, admin *pgx.Conn) error {
	var names []string
	err := admin.QueryRow(ctx, `
SELECT COALESCE(array_agg(d.datname), '{}')
FROM pg_database d
WHERE starts_with(d.datname, $1)
  AND NOT EXISTS (SELECT 1 FROM pg_stat_activity a WHERE a.datname = d.datname)`,
		testDatabasePrefix).Scan(&names)
	if err != nil {
		return fmt.Errorf("list orphaned clones: %w", err)
	}
	return dropOrphanedClones(ctx, admin, names)
}

// dropOrphanedClones drops each listed clone whose creating process is gone and
// whose name the harness can attribute. A clone that cannot be dropped is
// reported and the next run retries it.
func dropOrphanedClones(ctx context.Context, admin *pgx.Conn, names []string) error {
	var errs []error
	for _, name := range names {
		pid, boot, ok := cloneOwner(name)
		if !ok || cloneOwnerAlive(pid, boot) {
			continue
		}
		if err := dropOrphanedClone(ctx, admin, name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// dropOrphanedClone drops one clone whose process is gone. It can fail, for
// example when a session connects between the listing and the drop.
func dropOrphanedClone(ctx context.Context, admin *pgx.Conn, name string) error {
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(name)); err != nil {
		return fmt.Errorf("drop orphaned clone %s: %w", name, err)
	}
	return nil
}

// orphanCleanupOnce runs orphaned-clone cleanup once per process, alongside the
// first template's age-based cleanup.
var orphanCleanupOnce sync.Once

func dropDatabase(ctx context.Context, adminURL, name string) (err error) {
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, admin.Close(context.Background())) }()
	_, err = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(name)+" WITH (FORCE)")
	return err
}

// forgetCloneStatements removes a finished clone's pg_stat_statements entries
// without dropping it, so a disposable container that keeps about a run's
// clones does not cross the statement limit and evict a later measurement's
// entries. The reset is scoped to the clone's database and takes no
// checkpoint. It runs against the clone, whose template installs the
// extension; an external server need not have it in the maintenance database.
func forgetCloneStatements(ctx context.Context, databaseURL string) (err error) {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close(context.Background())) }()
	_, err = conn.Exec(ctx, `
SELECT pg_stat_statements_reset(0, d.oid, 0)
FROM pg_database d
WHERE d.datname = current_database()`)
	return err
}

// dropWorkers bounds how many finished tests' clones are dropped at once.
// PostgreSQL 19 forces a checkpoint on every drop (about 120 ms), and a run
// drops about 1,500 clones, so dropping them inside each test's cleanup made
// every test pay for one. Drops run alongside later tests instead, and
// concurrent drops coalesce their checkpoints. The bound keeps the queue from
// overwhelming the server.
const dropWorkers = 12

// dropTimeout bounds one background drop. A connection to the server may hang;
// a clone that is not dropped in time is left to the age-based cleanup.
const dropTimeout = time.Minute

// dropDrainTimeout bounds one drain: a package's TestMain drains at process
// exit, and tests drain to observe a finished clone's drop.
const dropDrainTimeout = 2 * time.Minute

// backgroundDrop is a clone this process has finished with. forgetStatements
// instead of a drop keeps the clone for a disposable container but removes its
// pg_stat_statements entries, so they cannot evict a later measurement's.
type backgroundDrop struct {
	adminURL, databaseURL, name string
	forgetStatements            bool
}

// backgroundDrops queues the clones this process created for the workers that
// drop them or forget their statements. It holds only names postgresWithKey
// made, so it never drops another process's database, and draining it waits
// only for this process's queue: it never looks at the server.
//
// It is a queue rather than a bounded channel so enqueuing from a test's
// cleanup never blocks; a long run's drops cannot back up behind the workers
// and stall later tests.
type backgroundDrops struct {
	mu      sync.Mutex
	idle    *sync.Cond // signalled when pending changes or a worker finishes
	pending []backgroundDrop
	running int
}

var backgroundDropQueue = startBackgroundDrops(dropWorkers)

func startBackgroundDrops(workers int) *backgroundDrops {
	q := &backgroundDrops{}
	q.idle = sync.NewCond(&q.mu)
	for range workers {
		go q.work()
	}
	return q
}

func (q *backgroundDrops) enqueue(job backgroundDrop) {
	q.mu.Lock()
	q.pending = append(q.pending, job)
	q.idle.Broadcast()
	q.mu.Unlock()
}

func (q *backgroundDrops) work() {
	for {
		q.mu.Lock()
		for len(q.pending) == 0 {
			q.idle.Wait()
		}
		job := q.pending[0]
		q.pending = q.pending[1:]
		q.running++
		q.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), dropTimeout)
		if job.forgetStatements {
			// A clone whose statements stay is reaped by the container.
			_ = forgetCloneStatements(ctx, job.databaseURL) //nolint:errcheck // a later measurement is still correct, only less likely to be evicted
		} else {
			// A clone that cannot be dropped stays until the age-based cleanup.
			_ = dropDatabase(ctx, job.adminURL, job.name) //nolint:errcheck // reaped by the age-based cleanup
		}
		cancel()

		q.mu.Lock()
		q.running--
		q.idle.Broadcast()
		q.mu.Unlock()
	}
}

// drain waits until this process's queue is empty, so every clone queued so
// far, and any queued by another test while it waits, has been dropped; ctx
// bounds the wait. A package's TestMain calls it at process exit, and tests
// call it to observe a finished clone's drop. It never looks at the server, so
// it cannot drain another process's clones.
func (q *backgroundDrops) drain(ctx context.Context) {
	stop := context.AfterFunc(ctx, q.wake)
	defer stop()
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.pending) > 0 || q.running > 0 {
		if ctx.Err() != nil {
			return
		}
		q.idle.Wait()
	}
}

// wake ends a drain's wait so it can observe a cancelled context.
func (q *backgroundDrops) wake() {
	q.mu.Lock()
	q.idle.Broadcast()
	q.mu.Unlock()
}

func withDatabase(rawURL, name string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

func quoteIdent(name string) string { return pgx.Identifier{name}.Sanitize() }

func randomHex(t *testing.T) string {
	t.Helper()
	return randomSuffix()
}

func randomSuffix() string {
	// rand.Read never returns an error (Go 1.24+); it crashes the program instead.
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
