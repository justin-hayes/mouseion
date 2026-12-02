//go:build integration

package analysis

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// acquisitionAnalysis records the analysis submission the worker makes after a
// successful acquisition.
type acquisitionAnalysis struct {
	calls int
	// unguarded counts the submissions that do not wait for To Read intent.
	unguarded int
	owner     string
	sourceID  string
	err       error
}

func (a *acquisitionAnalysis) SubmitAnalysis(_ context.Context, owner, sourceID string) (Handle, error) {
	a.calls++
	a.unguarded++
	a.owner, a.sourceID = owner, sourceID
	return Handle{ID: 42, DisplayNumber: 1}, a.err
}

// untouchedLibraryFiles fails the test when the worker reads Library files: a
// skipped Book is never looked up.
type untouchedLibraryFiles struct{ t *testing.T }

func (f untouchedLibraryFiles) GetPendingLibraryFile(context.Context, string, string) (domain.LibraryFile, error) {
	f.t.Helper()
	f.t.Fatal("a skipped Book must not be looked up")
	return domain.LibraryFile{}, nil
}

func (f untouchedLibraryFiles) CompleteLibraryFile(context.Context, string, string, domain.LibraryFile, string) (string, error) {
	f.t.Helper()
	f.t.Fatal("a skipped Book must not be completed")
	return "", nil
}

func (f untouchedLibraryFiles) JoinUnchangedLibraryFile(context.Context, string, string, string, string, domain.LibraryFile) (bool, string, error) {
	f.t.Helper()
	f.t.Fatal("a skipped Book must not be joined")
	return false, "", nil
}

type acquisitionWorkerHarness struct {
	store    *persistence.PostgresStore
	pool     *pgxpool.Pool
	owner    domain.User
	bookID   string
	analysis *acquisitionAnalysis
}

// newAcquisitionWorkerHarness seeds one To Read Book that was never pushed from
// Calibre: it has a source identifier and no Library file.
func newAcquisitionWorkerHarness(t *testing.T) *acquisitionWorkerHarness {
	t.Helper()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "acquisition store", store.Close)
	owner, err := store.CreateUser(ctx, "acquisition-worker-"+time.Now().Format("150405.000000000"), false)
	require.NoError(t, err)
	bookID, err := store.ResolveOrCreateBookForAcquisition(ctx, owner.ID, "never-pushed-source", "de", "Never pushed")
	require.NoError(t, err)
	return &acquisitionWorkerHarness{store: store, pool: pool, owner: owner, bookID: bookID, analysis: &acquisitionAnalysis{}}
}

// worker prepares Books from Library files held by files.
func (h *acquisitionWorkerHarness) worker(files LibraryFiles) *EPUBAcquisitionWorker {
	return &EPUBAcquisitionWorker{
		Store: h.store, Analysis: h.analysis, Library: &LibraryFileAcquisition{Files: files},
	}
}

func (h *acquisitionWorkerHarness) work(t *testing.T, worker *EPUBAcquisitionWorker, bookID string) error {
	t.Helper()
	return worker.Work(context.Background(), &river.Job[EPUBAcquisitionArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   EPUBAcquisitionArgs{OwnerID: h.owner.ID, BookID: bookID},
	})
}

func (h *acquisitionWorkerHarness) detail(t *testing.T, bookID string) domain.MyBook {
	t.Helper()
	detail, err := h.store.GetBookDetail(context.Background(), h.owner.ID, bookID)
	require.NoError(t, err)
	return detail
}

func TestEPUBAcquisitionWorkerPersistsPushGuidanceForANeverPushedBook(t *testing.T) {
	t.Parallel()
	h := newAcquisitionWorkerHarness(t)

	err := h.work(t, h.worker(h.store), h.bookID)

	require.ErrorIs(t, err, ErrNoLibraryFile)
	detail := h.detail(t, h.bookID)
	require.NotNil(t, detail.EPUBAcquisition)
	assert.Equal(t, domain.BookPreparationStageEntry, detail.EPUBAcquisition.Stage)
	assert.Equal(t, domain.BookPreparationCodeCatalogEntryMissing, detail.EPUBAcquisition.Code)
	assert.Equal(t, domain.RecoveryNone, detail.Classification().Recovery)
	assert.Nil(t, detail.Acquired)
	assert.Zero(t, h.analysis.calls)

	var connectionID, entryIdentifier string
	require.NoError(t, h.pool.QueryRow(context.Background(), `
		SELECT COALESCE(connection_id::text, ''), COALESCE(entry_identifier, '')
		FROM book_preparation_failures
		WHERE owner_id = $1 AND book_id = $2`, h.owner.ID, h.bookID).Scan(&connectionID, &entryIdentifier))
	assert.Empty(t, connectionID, "a never-pushed Book names no connection")
	assert.Empty(t, entryIdentifier, "a never-pushed Book names no entry")
}

func TestEPUBAcquisitionWorkerSkipsAMissingBook(t *testing.T) {
	t.Parallel()
	h := newAcquisitionWorkerHarness(t)

	require.NoError(t, h.work(t, h.worker(untouchedLibraryFiles{t}), "00000000-0000-0000-0000-000000000000"))

	assert.Zero(t, h.analysis.calls)
	var failures int
	require.NoError(t, h.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM book_preparation_failures WHERE owner_id = $1`, h.owner.ID).Scan(&failures))
	assert.Zero(t, failures, "a missing Book records no failure")
}

func TestEPUBAcquisitionWorkerPreparesTheCurrentBook(t *testing.T) {
	t.Parallel()
	h := newAcquisitionWorkerHarness(t)
	// StartCurrentReading needs a completed analysis, which nothing has produced
	// yet. A directly seeded current reading is enough to prove the Book is
	// prepared like any other To Read Book.
	_, err := h.pool.Exec(context.Background(),
		`INSERT INTO primary_goals(owner_id, book_id, language) VALUES ($1, $2, 'de')`, h.owner.ID, h.bookID)
	require.NoError(t, err)
	seedProjectionCurrent(t, context.Background(), h.store, h.owner.ID, h.bookID)

	err = h.work(t, h.worker(h.store), h.bookID)

	require.ErrorIs(t, err, ErrNoLibraryFile)
	detail := h.detail(t, h.bookID)
	require.NotNil(t, detail.EPUBAcquisition, "the Current reading records its preparation failure")
	assert.Equal(t, domain.BookPreparationCodeCatalogEntryMissing, detail.EPUBAcquisition.Code)
	assert.Zero(t, h.analysis.calls)
}

func TestEPUBAcquisitionWorkerPreparesAReadBookInReading(t *testing.T) {
	t.Parallel()
	h := newAcquisitionWorkerHarness(t)
	require.NoError(t, h.store.MarkBookPreviouslyRead(context.Background(), h.owner.ID, h.bookID))

	require.ErrorIs(t, h.work(t, h.worker(h.store), h.bookID), ErrNoLibraryFile)

	detail := h.detail(t, h.bookID)
	require.NotNil(t, detail.EPUBAcquisition, "preparation follows membership, not the Read bucket")
	assert.Equal(t, domain.BookPreparationStageEntry, detail.EPUBAcquisition.Stage)
	assert.Equal(t, domain.BookPreparationCodeCatalogEntryMissing, detail.EPUBAcquisition.Code)
	assert.Zero(t, h.analysis.calls)
}

// seedLegacyUnchosenBook inserts, directly in the database, the row shape no
// store operation creates any more: an active My Books member that is not To
// Read and has no reading history (ADR 0117).
func seedLegacyUnchosenBook(t *testing.T, pool *pgxpool.Pool, owner, title string) string {
	t.Helper()
	ctx := context.Background()
	var bookID string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state, language_tag)
		VALUES ($1, $2, 'catalog_sync', 'chosen', 'de') RETURNING id::text`, owner, title).Scan(&bookID))
	_, err := pool.Exec(ctx, `INSERT INTO book_membership(owner_id, book_id, state, activated_at) VALUES ($1, $2, 'active', now())`, owner, bookID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO book_dispositions(owner_id, book_id, disposition) VALUES ($1, $2, 'inbox')`, owner, bookID)
	require.NoError(t, err)
	return bookID
}

func TestEPUBAcquisitionWorkerPreparesALegacyBookInReading(t *testing.T) {
	t.Parallel()
	h := newAcquisitionWorkerHarness(t)
	legacyBookID := seedLegacyUnchosenBook(t, h.pool, h.owner.ID, "Legacy row")

	require.ErrorIs(t, h.work(t, h.worker(h.store), legacyBookID), ErrNoLibraryFile)

	detail, err := h.store.GetBookDetail(context.Background(), h.owner.ID, legacyBookID)
	require.NoError(t, err)
	require.NotNil(t, detail.EPUBAcquisition, "an active member is in Reading whatever its disposition")
	assert.Equal(t, domain.BookPreparationStageEntry, detail.EPUBAcquisition.Stage)
	assert.Zero(t, h.analysis.calls)
}

func TestSubmitEPUBAcquisitionKeepsOneLiveJobPerBook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "acquisition submission store", store.Close)
	owner, err := store.CreateUser(ctx, "acquisition-submission", false)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Submission Book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	workers := river.NewWorkers()
	AddEPUBAcquisitionWorker(workers, nil)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{EPUBAcquisitionQueue: {MaxWorkers: 1}}, Workers: workers,
	})
	require.NoError(t, err)
	service := NewService(pool, client)

	first, err := service.SubmitEPUBAcquisition(ctx, owner.ID, book.ID)
	require.NoError(t, err)
	second, err := service.SubmitEPUBAcquisition(ctx, owner.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, first.JobID, second.JobID, "the second submission reuses the live job")
	assert.Equal(t, 1, countRiverJobs(t, pool, EPUBAcquisitionQueue))

	_, err = pool.Exec(ctx, `UPDATE river_job SET state='discarded', finalized_at=now() WHERE kind=$1`, EPUBAcquisitionQueue)
	require.NoError(t, err)
	third, err := service.SubmitEPUBAcquisition(ctx, owner.ID, book.ID)
	require.NoError(t, err)
	assert.NotEqual(t, first.JobID, third.JobID, "a settled job can be retried as a new job")
	assert.Equal(t, 2, countRiverJobs(t, pool, EPUBAcquisitionQueue))
}

func countRiverJobs(t *testing.T, pool *pgxpool.Pool, kind string) int {
	t.Helper()
	var count int
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM river_job WHERE kind=$1`, kind).Scan(&count))
	return count
}
