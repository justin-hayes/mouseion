// Package persistence provides PostgreSQL repositories with explicit ownership boundaries.
//
// # Layout
//
// persistence.go holds only store setup: PostgresStore, Open, Migrate, Ping,
// Close, Pool, the options and the plumbing every area shares. Everything else
// follows these rules:
//
//   - An area's store methods live in that area's files (books.go, study_*.go,
//     lookups.go, ...), and its queries in the matching sqlc/queries file.
//   - A write that spans areas in one transaction lives with the area that owns
//     the transition: the row it locks first, or the rule it protects.
//   - A read projection across areas lives with the area of the feature it
//     serves.
package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"sync"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/lib/pq"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// ErrNotFound and ErrInvalidTransition are defined in domain so store contracts
// can assert on them; these names are the same sentinels.
var (
	ErrNotFound          = domain.ErrNotFound
	ErrInvalidTransition = domain.ErrInvalidTransition
	ErrImmutable         = errors.New("persistence: ready artifact is immutable")
)

var (
	ErrReadingAlreadyCompleted = errors.New("persistence: Book has already been completed")
	ErrBookLanguageRequired    = errors.New("persistence: book language must be chosen before moving to To Read")
	ErrPreparedDeckClaimLost   = errors.New("persistence: prepared-deck claim lost")
	ErrFenced                  = ErrPreparedDeckClaimLost
	ErrPreparedDeckIdentity    = errors.New("persistence: prepared-deck identity mismatch")
)

var (
	ErrAliasConflict      = errors.New("persistence: book alias conflict")
	ErrSourceBookConflict = errors.New("persistence: source material belongs to a different book")
	ErrBookNotFound       = ErrNotFound
)

// ErrVocabularyBrowseCountsPending and ErrVocabularyBrowseCountsUnavailable are
// domain sentinels; these names are the same values for existing callers.
var (
	ErrVocabularyBrowseCountsPending     = domain.ErrVocabularyBrowseCountsPending
	ErrVocabularyBrowseCountsUnavailable = domain.ErrVocabularyBrowseCountsUnavailable
)

type Store interface {
	Ping(context.Context) error
	Close() error
}
type PostgresStore struct {
	pool *pgxpool.Pool
	// tx, when set, binds every generated query and the reads that accept a
	// DBTX to one transaction instead of the pool. Only a read-only review
	// sample sets it, on a store it owns; a normal store leaves it nil.
	tx pgx.Tx
	// classicalLanguages maps a Reading-unit key to its classical language,
	// recorded by manifest reconciliation.
	classicalLanguages sync.Map
	// enqueueLookupResolution queues the resolution of a Book's Lookups in the
	// transaction of the write that made them resolvable (ADR 0010). Nil queues
	// nothing, as in tests that run no resolve job.
	enqueueLookupResolution LookupResolutionEnqueuer
	// enqueueHighlightResolution does the same for a Book's Highlights.
	enqueueHighlightResolution HighlightResolutionEnqueuer
	// enqueuePositionAnchors queues the anchoring of a Book's Device position
	// reports in the transaction of the push that added one. Nil queues nothing.
	enqueuePositionAnchors PositionAnchorEnqueuer
	// enqueueReadSpanPlacements queues the placement of a Book's Read spans in
	// the transaction of the write that stored or linked them. Nil queues
	// nothing.
	enqueueReadSpanPlacements ReadSpanPlacementEnqueuer
	// enqueueStudyWithdrawalReview queues the check of a learner's withdrawn
	// words in the transaction that withdrew one or changed a Lemma decision.
	// Nil queues nothing.
	enqueueStudyWithdrawalReview StudyPlanningEnqueuer
	// studyFrequencies supplies the Study frequency tables; nil reads the
	// committed, embedded ones. A test sets a small table so its fixtures state
	// their own numbers (spec #3375 Testing Decisions).
	studyFrequencies domain.StudyFrequencySource
	// studyIdiomsActive reports whether a language's idiom switch is on for new
	// words planned into a daily plan, and studyIdiomIndexVersion is the index
	// version its candidate counts were built against (ADR 0137 §4, ADR 0193
	// §3). Nil/empty leaves Idioms out of new plans; existing Idiom reviews are
	// planned regardless.
	studyIdiomsActive      func(language string) bool
	studyIdiomIndexVersion string
	// objects holds every stored file (ADR 0199). Nil reads inline bytea rows
	// only and fails reads that resolve an object reference.
	objects objectstore.Store
}

// Pool exposes the shared pgx pool to infrastructure packages that need to
// participate in the same transaction (notably River job insertion).
func (s *PostgresStore) Pool() *pgxpool.Pool { return s.pool }

// NewStore wraps an existing pool as a store, for a composition root or a
// package that receives only the pool its caller already opened. The caller
// keeps ownership of the pool.
func NewStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

// OpenOption adjusts the pool Open creates or binds a dependency to the store.
// Callers can only use the options this package defines, such as
// WithRequestTiming and WithObjectStore.
type OpenOption struct {
	apply     func(*pgxpool.Config)
	configure func(*PostgresStore)
}

// WithMaxConns caps the pool at maxConns connections. Callers read it from
// MOUSEION_DATABASE_MAX_CONNS; leaving it unset keeps pgx's CPU-based default.
func WithMaxConns(maxConns int) OpenOption {
	return OpenOption{apply: func(cfg *pgxpool.Config) {
		cfg.MaxConns = int32(maxConns) //nolint:gosec // validated to 2..1000 from MOUSEION_DATABASE_MAX_CONNS
	}}
}

func Open(ctx context.Context, databaseURL string, opts ...OpenOption) (*PostgresStore, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	patch := make([]func(*PostgresStore), 0, len(opts))
	for _, opt := range opts {
		if opt.apply != nil {
			opt.apply(cfg)
		}
		if opt.configure != nil {
			patch = append(patch, opt.configure)
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	s := &PostgresStore{pool: pool}
	for _, apply := range patch {
		apply(s)
	}
	if err := s.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// Migrate applies the application migrations, then River's. Notices a
// migration raises (RAISE NOTICE, the ADR 0038 verification report) are written
// to the server log.
func Migrate(databaseURL string) error {
	if err := applyApplicationMigrations(databaseURL, migrations.FS, log.Printf); err != nil {
		return err
	}
	return migrateRiver(databaseURL)
}

// applyApplicationMigrations brings the database up to the latest migration in
// fsys, as golang-migrate's Up does. The database driver is built on a
// connection whose notice handler forwards to logf, labelled with the
// migration being applied: golang-migrate records it in schema_migrations,
// marked dirty, before it runs the migration, so the handler reads it back
// there on a second connection.
func applyApplicationMigrations(databaseURL string, fsys fs.FS, logf func(format string, args ...any)) (err error) {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return fmt.Errorf("initialize migrations: %w", err)
	}
	source, err := iofs.New(fsys, ".")
	if err != nil {
		return fmt.Errorf("open embedded migrations: %w", err)
	}
	connector, err := pq.NewConnector(databaseURL)
	if err != nil {
		return errors.Join(fmt.Errorf("initialize migrations: %w", err), source.Close())
	}
	lookup := sql.OpenDB(connector)
	defer func() { err = errors.Join(err, lookup.Close()) }()
	runningVersion := func() string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var version int64
		if lookup.QueryRowContext(ctx, `SELECT version FROM schema_migrations LIMIT 1`).Scan(&version) != nil {
			return "unknown"
		}
		return fmt.Sprintf("%06d", version)
	}
	db := sql.OpenDB(pq.ConnectorWithNoticeHandler(connector, func(notice *pq.Error) {
		logf("migration %s: %s: %s", runningVersion(), notice.Severity, notice.Message)
	}))
	// DatabaseName is the URL path, as golang-migrate's own Open sets it, so the
	// advisory lock stays the one earlier binaries take.
	driver, err := postgres.WithInstance(db, &postgres.Config{DatabaseName: parsed.Path})
	if err != nil {
		return errors.Join(fmt.Errorf("initialize migrations: %w", err), db.Close(), source.Close())
	}
	m, err := migrate.NewWithInstance("iofs", source, "postgres", driver)
	if err != nil {
		return errors.Join(fmt.Errorf("initialize migrations: %w", err), driver.Close(), source.Close())
	}
	defer func() {
		sourceErr, databaseErr := m.Close()
		err = errors.Join(err, sourceErr, databaseErr)
	}()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

func migrateRiver(databaseURL string) error {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("open postgres for River migrations: %w", err)
	}
	defer pool.Close()
	riverMigrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("initialize River migrations: %w", err)
	}
	if _, err = riverMigrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("apply River migrations: %w", err)
	}
	return nil
}
func (s *PostgresStore) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }
func (s *PostgresStore) Close() error                   { s.pool.Close(); return nil }

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Begin opens a transaction on the shared pool, so a caller that holds a narrow
// store interface can still commit a reservation and a River job together.
func (s *PostgresStore) Begin(ctx context.Context) (pgx.Tx, error) { return s.pool.Begin(ctx) }
