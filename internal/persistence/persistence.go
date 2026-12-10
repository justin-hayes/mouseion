// Package persistence provides PostgreSQL repositories with explicit ownership boundaries.
package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/lib/pq"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// ErrNotFound and ErrInvalidTransition are defined in domain so store contracts
// can assert on them; these names are the same sentinels.
var ErrNotFound = domain.ErrNotFound
var ErrInvalidTransition = domain.ErrInvalidTransition
var ErrImmutable = errors.New("persistence: ready artifact is immutable")

var ErrReadingAlreadyCompleted = errors.New("persistence: Book has already been completed")
var ErrBookLanguageRequired = errors.New("persistence: book language must be chosen before moving to To Read")
var ErrPreparedDeckClaimLost = errors.New("persistence: prepared-deck claim lost")
var ErrFenced = ErrPreparedDeckClaimLost
var ErrPreparedDeckIdentity = errors.New("persistence: prepared-deck identity mismatch")

var ErrAliasConflict = errors.New("persistence: book alias conflict")
var ErrSourceBookConflict = errors.New("persistence: source material belongs to a different book")
var ErrBookNotFound = ErrNotFound

// ErrVocabularyBrowseCountsPending and ErrVocabularyBrowseCountsUnavailable are
// domain sentinels; these names are the same values for existing callers.
var ErrVocabularyBrowseCountsPending = domain.ErrVocabularyBrowseCountsPending
var ErrVocabularyBrowseCountsUnavailable = domain.ErrVocabularyBrowseCountsUnavailable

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
	// studyFrequencies supplies the Study frequency tables; nil reads the
	// committed, embedded ones. A test sets a small table so its fixtures state
	// their own numbers (spec #3375 Testing Decisions).
	studyFrequencies domain.StudyFrequencySource
}

// Pool exposes the shared pgx pool to infrastructure packages that need to
// participate in the same transaction (notably River job insertion).
func (s *PostgresStore) Pool() *pgxpool.Pool { return s.pool }

// OpenOption adjusts the pool Open creates. Callers can only use the options
// this package defines, such as WithRequestTiming.
type OpenOption struct{ apply func(*pgxpool.Config) }

func Open(ctx context.Context, databaseURL string, opts ...OpenOption) (*PostgresStore, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	for _, opt := range opts {
		if opt.apply != nil {
			opt.apply(cfg)
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	s := &PostgresStore{pool: pool}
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

func (s *PostgresStore) CreateUser(ctx context.Context, username string) (u domain.User, err error) {
	row, err := s.queries().CreateUser(ctx, username)
	if err == nil {
		u = domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}
	}
	return
}
func (s *PostgresStore) CreateUserWithPassword(ctx context.Context, username, passwordHash string) (u domain.User, err error) {
	row, err := s.queries().CreateUserWithPassword(ctx, sqlcgen.CreateUserWithPasswordParams{Username: username, PasswordHash: textArg(passwordHash)})
	if err == nil {
		u = domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}
	}
	return
}
func (s *PostgresStore) HasUsers(ctx context.Context) (exists bool, err error) {
	return s.queries().HasUsers(ctx)
}
func (s *PostgresStore) CreateFirstUserAndSession(ctx context.Context, username, passwordHash, tokenHash string, expiresAt time.Time) (u domain.User, created bool, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return u, false, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// This process-wide advisory lock serializes first-user creation; it is a
	// domain fence rather than a data query and therefore remains raw SQL.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(110011)`); err != nil {
		return u, false, err
	}
	exists, err := q.HasUsers(ctx)
	if err != nil || exists {
		return u, false, err
	}
	row, err := q.CreateFirstUserAndSession(ctx, sqlcgen.CreateFirstUserAndSessionParams{Username: username, PasswordHash: textArg(passwordHash)})
	if err != nil {
		return u, false, err
	}
	if err := q.InsertSession(ctx, sqlcgen.InsertSessionParams{UserID: row.ID, TokenHash: tokenHash, ExpiresAt: expiresAt}); err != nil {
		return u, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return u, false, err
	}
	return domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}, true, nil
}
func (s *PostgresStore) GetUserByUsername(ctx context.Context, username string) (u domain.User, passwordHash string, err error) {
	row, err := s.queries().GetUserByUsername(ctx, username)
	if err != nil {
		return domain.User{}, "", missing(err)
	}
	return domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}, row.PasswordHash, nil
}
func (s *PostgresStore) GetUserByID(ctx context.Context, id string) (u domain.User, err error) {
	row, err := s.queries().GetUserByID(ctx, id)
	if err != nil {
		return domain.User{}, missing(err)
	}
	return domain.User{ID: row.ID, Username: row.Username, CreatedAt: row.CreatedAt}, nil
}

// GetStoredActiveStudyLanguage returns the nullable learner context without
// resolving it against the currently derived study-language set.
func (s *PostgresStore) GetStoredActiveStudyLanguage(ctx context.Context, owner string) (string, error) {
	value, err := s.queries().GetStoredActiveStudyLanguage(ctx, owner)
	if err != nil {
		return "", missing(err)
	}
	return pgText(value), nil
}

// SetActiveStudyLanguage stores only the context pointer. Callers validate it
// against the learner's allowed language context before writing; reads remain lazy.
func (s *PostgresStore) SetActiveStudyLanguage(ctx context.Context, owner, language string) error {
	language = canonicalization.NormalizeLanguage(strings.TrimSpace(language))
	affected, err := s.queries().SetActiveStudyLanguage(ctx, sqlcgen.SetActiveStudyLanguageParams{
		ID: owner, ActiveStudyLanguage: nullableTextArg(language),
	})
	if err == nil && affected == 0 {
		return ErrNotFound
	}
	return err
}

// OnboardingEreaderStepSkipped reports whether the learner has skipped the
// onboarding checklist's e-reader step.
func (s *PostgresStore) OnboardingEreaderStepSkipped(ctx context.Context, owner string) (bool, error) {
	skipped, err := s.queries().GetOnboardingEreaderStepSkipped(ctx, owner)
	if err != nil {
		return false, missing(err)
	}
	return skipped, nil
}

// SkipOnboardingEreaderStep records that the learner skipped the e-reader step.
// A skip is permanent: skipping again keeps the first time.
func (s *PostgresStore) SkipOnboardingEreaderStep(ctx context.Context, owner string, at time.Time) error {
	affected, err := s.queries().SkipOnboardingEreaderStep(ctx, sqlcgen.SkipOnboardingEreaderStepParams{
		ID: owner, EreaderStepSkippedAt: pgTimeArgPtr(&at),
	})
	if err == nil && affected == 0 {
		return ErrNotFound
	}
	return err
}

// MostRecentlyActivatedStudyLanguage is deliberately a read-time fallback;
// creating or retagging a Book never updates the stored context eagerly. It
// orders by the Book's creation time, since no Book is ever restored.
func (s *PostgresStore) MostRecentlyActivatedStudyLanguage(ctx context.Context, owner string) (string, error) {
	value, err := s.queries().MostRecentlyActivatedStudyLanguage(ctx, owner)
	if err != nil {
		return "", missing(err)
	}
	return value, nil
}
func (s *PostgresStore) SetUserPassword(ctx context.Context, userID, passwordHash string) error {
	affected, err := s.queries().SetUserPassword(ctx, sqlcgen.SetUserPasswordParams{ID: userID, PasswordHash: textArg(passwordHash)})
	if err == nil && affected == 0 {
		return ErrNotFound
	}
	return err
}
func (s *PostgresStore) CreateSession(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	return s.queries().InsertSession(ctx, sqlcgen.InsertSessionParams{UserID: userID, TokenHash: tokenHash, ExpiresAt: expiresAt})
}
func (s *PostgresStore) GetSession(ctx context.Context, tokenHash string) (u domain.User, expiresAt time.Time, err error) {
	row, err := s.queries().GetSession(ctx, tokenHash)
	if err != nil {
		return domain.User{}, time.Time{}, missing(err)
	}
	return domain.User{ID: row.UID, Username: row.Username, CreatedAt: row.CreatedAt}, row.ExpiresAt, nil
}
func (s *PostgresStore) DeleteSession(ctx context.Context, tokenHash string) error {
	return s.queries().DeleteSession(ctx, tokenHash)
}
func (s *PostgresStore) DeleteUserSessions(ctx context.Context, userID string) error {
	return s.queries().DeleteUserSessions(ctx, userID)
}
func (s *PostgresStore) PutSupportedLanguage(ctx context.Context, language, name string) (v domain.SupportedLanguage, err error) {
	language = canonicalization.NormalizeLanguage(language)
	name = strings.TrimSpace(name)
	if name == "" {
		name = language
	}
	row, err := s.queries().PutSupportedLanguage(ctx, sqlcgen.PutSupportedLanguageParams{Language: language, DisplayName: name})
	if err != nil {
		return v, err
	}
	return domain.SupportedLanguage{Language: row.Language, DisplayName: row.DisplayName, CreatedAt: row.CreatedAt}, nil
}

func (s *PostgresStore) SyncSupportedLanguages(ctx context.Context, languages []domain.SupportedLanguage) error {
	for _, language := range languages {
		language.Language = canonicalization.NormalizeLanguage(language.Language)
		if language.Language == "" {
			continue
		}
		if strings.TrimSpace(language.DisplayName) == "" {
			if err := s.queries().PutSupportedLanguageOrIgnore(ctx, language.Language); err != nil {
				return err
			}
			continue
		}
		if _, err := s.PutSupportedLanguage(ctx, language.Language, language.DisplayName); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresStore) ListSupportedLanguages(ctx context.Context) ([]domain.SupportedLanguage, error) {
	rows, err := s.queries().ListSupportedLanguages(ctx)
	if err != nil {
		return nil, err
	}
	var out []domain.SupportedLanguage
	for _, row := range rows {
		out = append(out, domain.SupportedLanguage{Language: row.Language, DisplayName: row.DisplayName, CreatedAt: row.CreatedAt})
	}
	return out, nil
}

func (s *PostgresStore) ListAnalysisJobs(ctx context.Context, owner string) ([]domain.AnalysisJob, error) {
	rows, err := s.queries().ListAnalysisJobs(ctx, owner)
	if err != nil {
		return nil, err
	}
	var out []domain.AnalysisJob
	for _, row := range rows {
		out = append(out, analysisJobFromRow(row))
	}
	if err := s.reconcileAnalysisJobFinalization(ctx, owner, out); err != nil {
		return nil, err
	}
	return out, nil
}

// reconcileAnalysisJobFinalization aligns the list with the detail page when
// River has already settled a finalization attempt whose durable attempt row
// still says queued or running. sqlc's schema does not include River's table, so
// the few active finalize rows are reconciled here after the main query.
func (s *PostgresStore) reconcileAnalysisJobFinalization(ctx context.Context, owner string, jobs []domain.AnalysisJob) error {
	active := make([]int64, 0, len(jobs))
	index := make(map[int64]int, len(jobs))
	for i, job := range jobs {
		if job.Stage == domain.BookPreparationStageFinalize && job.Lifecycle.Active() {
			active = append(active, job.ID)
			index[job.ID] = i
		}
	}
	if len(active) == 0 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `SELECT aj.river_job_id, river.state::text
FROM analysis_jobs aj
JOIN analysis_runs run ON run.owner_id=aj.owner_id AND run.id=aj.analysis_run_id AND run.state='completed'
JOIN LATERAL (
    SELECT river_job_id FROM analysis_run_attempts
    WHERE run_id=run.id
    ORDER BY attempt_number DESC
    LIMIT 1
) attempt ON true
JOIN river_job river ON river.id=attempt.river_job_id
WHERE aj.owner_id=$1 AND aj.river_job_id=ANY($2)`, owner, active)
	if err != nil {
		return fmt.Errorf("reconcile analysis job finalization: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var state string
		if err := rows.Scan(&id, &state); err != nil {
			return fmt.Errorf("scan analysis job finalization: %w", err)
		}
		var lifecycle domain.JobLifecycleState
		switch state {
		case "discarded":
			lifecycle = domain.JobLifecycleFailed
		case "cancelled":
			lifecycle = domain.JobLifecycleCancelled
		default:
			continue
		}
		jobs[index[id]].Lifecycle = lifecycle
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list analysis job finalization: %w", err)
	}
	return nil
}

func (s *PostgresStore) PutSourceMaterial(ctx context.Context, v domain.SourceMaterial) (out domain.SourceMaterial, err error) {
	content := v.Content
	if content == nil {
		content = []byte{}
	}
	id, err := s.queries().PutSourceMaterial(ctx, sqlcgen.PutSourceMaterialParams{
		OwnerID: v.OwnerID, Language: v.Language, SourceIdentifier: v.SourceIdentifier, Title: v.Title,
		MediaType: v.MediaType, ContentHash: v.ContentHash, Content: content, FullText: v.FullText,
	})
	if err != nil {
		return out, err
	}
	return s.GetSourceMaterial(ctx, v.OwnerID, id)
}
func (s *PostgresStore) GetSourceMaterial(ctx context.Context, owner, id string) (v domain.SourceMaterial, err error) {
	row, err := s.queries().GetSourceMaterial(ctx, sqlcgen.GetSourceMaterialParams{OwnerID: owner, ID: id})
	if err != nil {
		return v, missing(err)
	}
	return sourceMaterialFromFields(row.SID, row.SOwnerID, row.Language, row.SourceIdentifier, row.Title, row.MediaType, row.ContentHash, row.ContentDigest, row.ContentRevisionID, row.Content, row.FullText, row.DigestVersion, row.CreatedAt), nil
}

// FindSourceMaterialForAcquisition returns an existing owner-scoped source
// when the current bytes match an OPDS acquisition, either through its source
// identity or through its content digest. A changed download for an existing
// source identity must pass through the immutable revision path instead of
// being incorrectly reported as AlreadyPresent.
func (s *PostgresStore) FindSourceMaterialForAcquisition(ctx context.Context, owner, sourceIdentifier, contentHash string) (v domain.SourceMaterial, found bool, err error) {
	row, err := s.queries().FindSourceMaterialForAcquisition(ctx, sqlcgen.FindSourceMaterialForAcquisitionParams{
		OwnerID: owner, SourceIdentifier: sourceIdentifier, ContentHash: contentHash,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SourceMaterial{}, false, nil
	}
	if err != nil {
		return domain.SourceMaterial{}, false, err
	}
	return sourceMaterialFromFields(row.SID, row.SOwnerID, row.Language, row.SourceIdentifier, row.Title, row.MediaType, row.ContentHash, row.ContentDigest, row.ContentRevisionID, row.Content, row.FullText, row.DigestVersion, row.CreatedAt), true, nil
}

// FillContentRevisionDocumentDigest records a file's Document digest on a
// content revision: it fills the revision's digest column when that is empty,
// never overwriting it, and adds the digest to the revision's set with its
// origin, which must be named. A digest the set holds keeps its
// row.
func (s *PostgresStore) FillContentRevisionDocumentDigest(ctx context.Context, owner, revisionID, documentDigest string, origin domain.DocumentDigestOrigin) error {
	// The two writes are not in one transaction. Each is idempotent (the fill
	// only touches an empty column, the insert ignores a digest the set holds),
	// so a failure between them is healed by running the call again.
	q := s.queries()
	if err := q.FillSourceContentRevisionDocumentDigest(ctx, sqlcgen.FillSourceContentRevisionDocumentDigestParams{OwnerID: owner, RevisionID: revisionID, DocumentDigest: documentDigest}); err != nil {
		return err
	}
	return recordRevisionDocumentDigest(ctx, q, owner, revisionID, documentDigest, origin)
}

// ListSourceMaterials returns an owner's library with lifecycle state and the
// owner/book-scoped current analysis. Operational jobs remain visible for
// status, but never select a learner-facing result.
func (s *PostgresStore) ListSourceMaterials(ctx context.Context, owner string) ([]domain.SourceMaterialSummary, error) {
	rows, err := s.queries().ListSourceMaterials(ctx, owner)
	if err != nil {
		return nil, err
	}
	var out []domain.SourceMaterialSummary
	for _, row := range rows {
		out = append(out, sourceMaterialSummaryFromRow(row))
	}
	return out, nil
}

func (s *PostgresStore) PutArtifact(ctx context.Context, a domain.NormalizedArtifact, lemmas []domain.SharedLemma) error {
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := q.PutNormalizedCorpusArtifact(ctx, sqlcgen.PutNormalizedCorpusArtifactParams{
			ContentHash: a.ContentHash, Language: a.Language, SchemaVersion: a.SchemaVersion,
			NormalizationProfile: a.NormalizationProfile, NormalizationVersion: a.NormalizationVersion,
			AnalyzerName: a.AnalyzerName, AnalyzerVersion: a.AnalyzerVersion,
		}); err != nil {
			return err
		}
		for _, l := range lemmas {
			if err := q.PutSharedLemma(ctx, sqlcgen.PutSharedLemmaParams{
				ContentHash: a.ContentHash, Language: a.Language, CanonicalLemma: l.CanonicalLemma,
				Upos: l.UPOS, Morphology: l.Morphology, Frequency: l.Frequency,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
func (s *PostgresStore) GetArtifact(ctx context.Context, hash string) (a domain.NormalizedArtifact, ls []domain.SharedLemma, err error) {
	artifact, err := s.queries().GetNormalizedCorpusArtifact(ctx, hash)
	if err != nil {
		return a, nil, missing(err)
	}
	a = domain.NormalizedArtifact{
		ContentHash: artifact.ContentHash, Language: artifact.Language, SchemaVersion: artifact.SchemaVersion,
		NormalizationProfile: artifact.NormalizationProfile, NormalizationVersion: artifact.NormalizationVersion,
		AnalyzerName: artifact.AnalyzerName, AnalyzerVersion: artifact.AnalyzerVersion,
		CreatedAt: artifact.CreatedAt,
	}
	rows, err := s.queries().ListSharedLemmas(ctx, hash)
	if err != nil {
		return a, nil, err
	}
	for _, row := range rows {
		ls = append(ls, domain.SharedLemma{
			ContentHash: row.ContentHash, Language: row.Language, CanonicalLemma: row.CanonicalLemma,
			UPOS: row.Upos, Morphology: row.Morphology, Frequency: row.Frequency,
		})
	}
	return a, ls, nil
}
func (s *PostgresStore) PutCorpus(ctx context.Context, owner, sourceID, hash string) (v domain.Corpus, err error) {
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		// This advisory lock serializes per-owner/source corpus replacement; it
		// is a domain fence rather than a data query and remains raw SQL.
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, owner+":"+sourceID); err != nil {
			return err
		}
		latest, err := q.LatestCorpusForSource(ctx, sqlcgen.LatestCorpusForSourceParams{OwnerID: owner, SourceMaterialID: sourceID})
		if errors.Is(err, pgx.ErrNoRows) {
			created, insertErr := q.PutCorpus(ctx, sqlcgen.PutCorpusParams{OwnerID: owner, SourceMaterialID: sourceID, ArtifactHash: hash})
			if insertErr != nil {
				return insertErr
			}
			v = domain.Corpus{ID: created.ID, OwnerID: created.OwnerID, SourceMaterialID: created.SourceMaterialID, ArtifactHash: created.ArtifactHash, Status: created.Status, CreatedAt: created.CreatedAt}
			return nil
		}
		if err != nil {
			return err
		}
		if err := q.UpdateCorpusArtifactHash(ctx, sqlcgen.UpdateCorpusArtifactHashParams{OwnerID: owner, ID: latest.ID, ArtifactHash: hash}); err != nil {
			return err
		}
		v = domain.Corpus{ID: latest.ID, OwnerID: latest.OwnerID, SourceMaterialID: latest.SourceMaterialID, ArtifactHash: hash, Status: latest.Status, CreatedAt: latest.CreatedAt}
		return nil
	})
	return v, err
}
func (s *PostgresStore) GetCorpus(ctx context.Context, owner, id string) (v domain.Corpus, err error) {
	row, err := s.queries().GetCorpus(ctx, sqlcgen.GetCorpusParams{OwnerID: owner, ID: id})
	if err != nil {
		return v, missing(err)
	}
	return corpusFromRow(row), nil
}

func (s *PostgresStore) ListStudyProgressLanguages(ctx context.Context, owner string) ([]domain.StudyLanguage, error) {
	rows, err := s.queries().ListStudyProgressLanguages(ctx, owner)
	if err != nil {
		return nil, err
	}
	var out []domain.StudyLanguage
	for _, row := range rows {
		out = append(out, domain.StudyLanguage{Language: row.Language, DisplayName: row.DisplayName})
	}
	return out, nil
}
func (s *PostgresStore) PutExampleSentence(ctx context.Context, owner, corpus, key, sentence string, loc []byte) (v domain.ExampleSentence, err error) {
	row, err := s.queries().PutExampleSentence(ctx, sqlcgen.PutExampleSentenceParams{
		OwnerID: owner, CorpusID: corpus, SentenceKey: key, SentenceText: sentence, SourceLocation: loc,
	})
	if err != nil {
		return v, err
	}
	return exampleSentenceFromFields(row.ID, row.OwnerID, row.CorpusID, row.SentenceKey, row.SentenceText, row.SourceLocation, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Int4{}, pgtype.Int4{}, nil, false, row.CreatedAt), nil
}

// ReplaceSelectedSentences atomically replaces one owner's ranked examples for
// a vocabulary identity. The owner/corpus foreign key rejects references to a
// different owner's corpus.
func (s *PostgresStore) ReplaceSelectedSentences(ctx context.Context, owner, corpus, language, lemma, upos string, examples []domain.ExampleSentence) error {
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		return replaceSelectedSentencesTx(ctx, sqlcgen.New(tx), owner, corpus, language, lemma, upos, examples)
	})
}

// replaceSelectedSentencesTx verifies the corpus belongs to owner, clears the
// identity's stored examples and inserts the replacement set.
func replaceSelectedSentencesTx(ctx context.Context, q *sqlcgen.Queries, owner, corpus, language, lemma, upos string, examples []domain.ExampleSentence) error {
	ownsCorpus, err := q.CorpusOwned(ctx, sqlcgen.CorpusOwnedParams{OwnerID: owner, ID: corpus})
	if err != nil {
		return err
	}
	if !ownsCorpus {
		return ErrNotFound
	}
	if err := q.DeleteSelectedSentences(ctx, sqlcgen.DeleteSelectedSentencesParams{OwnerID: owner, CorpusID: corpus, Language: textArg(language), CanonicalLemma: textArg(lemma), Upos: textArg(upos)}); err != nil {
		return err
	}
	for _, example := range examples {
		if err := insertSelectedSentence(ctx, q, owner, corpus, language, lemma, upos, example); err != nil {
			return err
		}
	}
	return nil
}

// insertSelectedSentence converts one example's rank and score to their
// validated column forms and inserts it.
func insertSelectedSentence(ctx context.Context, q *sqlcgen.Queries, owner, corpus, language, lemma, upos string, example domain.ExampleSentence) error {
	selectionRank, err := intArg(example.SelectionRank)
	if err != nil {
		return fmt.Errorf("invalid selected sentence rank: %w", err)
	}
	selectionScore, err := intArg(example.SelectionScore)
	if err != nil {
		return fmt.Errorf("invalid selected sentence score: %w", err)
	}
	return q.InsertSelectedSentence(ctx, sqlcgen.InsertSelectedSentenceParams{
		OwnerID: owner, CorpusID: corpus, SentenceKey: example.SentenceKey,
		SentenceText: example.Text, SourceLocation: example.SourceLocation,
		Language: textArg(language), CanonicalLemma: textArg(lemma), Upos: textArg(upos),
		SelectionRank: selectionRank, SelectionScore: selectionScore,
		SelectionReasons: example.SelectionReasons, IsChosen: example.Chosen,
	})
}

func (s *PostgresStore) ListSelectedSentences(ctx context.Context, owner, corpus, language, lemma, upos string) ([]domain.ExampleSentence, error) {
	rows, err := s.queries().ListSelectedSentences(ctx, sqlcgen.ListSelectedSentencesParams{
		Owner: owner, Corpus: corpus,
		Language: textArg(language), CanonicalLemma: textArg(lemma), Upos: textArg(upos),
	})
	if err != nil {
		return nil, err
	}
	var out []domain.ExampleSentence
	for _, row := range rows {
		out = append(out, exampleSentenceFromFields(row.ID, row.OwnerID, row.CorpusID, row.SentenceKey, row.SentenceText, row.SourceLocation, row.Language, row.CanonicalLemma, row.Upos, row.SelectionRank, row.SelectionScore, row.SelectionReasons, row.IsChosen, row.CreatedAt))
	}
	return out, nil
}
func (s *PostgresStore) PutCuratedSentence(ctx context.Context, owner, example, lang, lemma, upos, notes string) (v domain.CuratedSentence, err error) {
	row, err := s.queries().PutCuratedSentence(ctx, sqlcgen.PutCuratedSentenceParams{
		OwnerID: owner, ExampleSentenceID: example, Language: lang, CanonicalLemma: lemma, Upos: upos, Notes: notes,
	})
	if err != nil {
		return v, err
	}
	return curatedSentenceFromFields(row.ID, row.OwnerID, row.ExampleSentenceID, row.Language, row.CanonicalLemma, row.Upos, row.Notes, row.CreatedAt), nil
}

// ListReviewSentences returns the persisted sentence choices for an owner's
// vocabulary identity. The initially selected sentence is first, followed by
// alternatives in deterministic rank order.
func (s *PostgresStore) ListReviewSentences(ctx context.Context, owner, lang, lemma, upos string) ([]domain.ExampleSentence, error) {
	rows, err := s.queries().ListReviewSentences(ctx, sqlcgen.ListReviewSentencesParams{
		Owner: owner, Language: textArg(lang), CanonicalLemma: textArg(lemma), Upos: textArg(upos),
	})
	if err != nil {
		return nil, err
	}
	var out []domain.ExampleSentence
	for _, row := range rows {
		out = append(out, exampleSentenceFromFields(row.ID, row.OwnerID, row.CorpusID, row.SentenceKey, row.SentenceText, row.SourceLocation, row.Language, row.CanonicalLemma, row.Upos, row.SelectionRank, row.SelectionScore, row.SelectionReasons, row.IsChosen, row.CreatedAt))
	}
	return out, nil
}

// ListReviewSentencesForBook binds curation to the source material currently
// being reviewed, even when the same vocabulary identity occurs in other books.
func (s *PostgresStore) ListReviewSentencesForBook(ctx context.Context, owner, bookID, lang, lemma, upos string) ([]domain.ExampleSentence, error) {
	rows, err := s.queries().ListReviewSentencesForBook(ctx, sqlcgen.ListReviewSentencesForBookParams{
		Owner: owner, Book: bookID,
		Language: textArg(lang), CanonicalLemma: textArg(lemma), Upos: textArg(upos),
	})
	if err != nil {
		return nil, err
	}
	var out []domain.ExampleSentence
	for _, row := range rows {
		out = append(out, exampleSentenceFromFields(row.ID, row.OwnerID, row.CorpusID, row.SentenceKey, row.SentenceText, row.SourceLocation, row.Language, row.CanonicalLemma, row.Upos, row.SelectionRank, row.SelectionScore, row.SelectionReasons, row.IsChosen, row.CreatedAt))
	}
	return out, nil
}

// CurateReviewSentence atomically applies an optional owner-scoped text edit,
// records the curated choice, and appends its audit provenance.
func (s *PostgresStore) CurateReviewSentence(ctx context.Context, owner, exampleID, lang, lemma, upos, editedText, notes string, history domain.ProcessingHistory) (v domain.CuratedSentence, err error) {
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		exists, err := q.CuratedSentenceExists(ctx, sqlcgen.CuratedSentenceExistsParams{
			OwnerID: owner, ID: exampleID, Language: textArg(lang), CanonicalLemma: textArg(lemma), Upos: textArg(upos),
		})
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		if editedText != "" {
			if err := q.UpdateExampleSentenceText(ctx, sqlcgen.UpdateExampleSentenceTextParams{ID: exampleID, OwnerID: owner, SentenceText: editedText}); err != nil {
				return err
			}
		}
		row, err := q.UpsertCuratedSentence(ctx, sqlcgen.UpsertCuratedSentenceParams{
			OwnerID: owner, ExampleSentenceID: exampleID, Language: lang, CanonicalLemma: lemma, Upos: upos, Notes: notes,
		})
		if err != nil {
			return err
		}
		v = curatedSentenceFromFields(row.ID, row.OwnerID, row.ExampleSentenceID, row.Language, row.CanonicalLemma, row.Upos, row.Notes, row.CreatedAt)
		return q.InsertProcessingHistoryWithoutCorpus(ctx, sqlcgen.InsertProcessingHistoryWithoutCorpusParams{
			OwnerID: history.OwnerID, Operation: history.Operation, Status: history.Status, Details: history.Details, CompletedAt: pgTimeArgPtr(history.CompletedAt),
		})
	})
	return v, err
}
func (s *PostgresStore) PutProcessingHistory(ctx context.Context, v domain.ProcessingHistory) (out domain.ProcessingHistory, err error) {
	row, err := s.queries().PutProcessingHistory(ctx, sqlcgen.PutProcessingHistoryParams{
		OwnerID: v.OwnerID, CorpusID: nullableUUIDArg(v.CorpusID), Operation: v.Operation, Status: v.Status,
		Details: v.Details, CompletedAt: pgTimeArgPtr(v.CompletedAt),
	})
	if err != nil {
		return out, err
	}
	out = domain.ProcessingHistory{
		ID: row.ID, OwnerID: row.OwnerID, CorpusID: row.CorpusID, Operation: row.Operation, Status: row.Status,
		Details: row.Details, StartedAt: row.StartedAt, CompletedAt: pgTimePtr(row.CompletedAt),
	}
	return out, nil
}

// Begin opens a transaction on the shared pool, so a caller that holds a narrow
// store interface can still commit a reservation and a River job together.
func (s *PostgresStore) Begin(ctx context.Context) (pgx.Tx, error) { return s.pool.Begin(ctx) }
