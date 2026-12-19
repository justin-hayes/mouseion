//go:build integration

package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/sourcecheck"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type libraryHarness struct {
	store    *persistence.PostgresStore
	owner    domain.User
	bookID   string
	library  string
	fileID   string
	epub     []byte
	digest   string
	files    libraryfile.Store
	objects  *objectstoretest.Fake
	analysis *acquisitionAnalysis
}

// newLibraryHarness pushes a To Read Book with a pending Library file, as the
// push handler leaves it, and keeps the file in the object store.
func newLibraryHarness(t *testing.T, keepFile bool) *libraryHarness {
	t.Helper()
	return newLibraryHarnessFrom(t, keepFile, filepath.Join("..", "epub", "testfixtures", "epub3-main-text"))
}

// newLibraryHarnessFrom is newLibraryHarness with the EPUB fixture directory the
// pushed file is built from.
func newLibraryHarnessFrom(t *testing.T, keepFile bool, fixture string) *libraryHarness {
	t.Helper()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "library store", store.Close)
	owner, err := store.CreateUser(ctx, "library-worker")
	require.NoError(t, err)
	library, err := store.CreateCalibreLibrary(ctx, owner.ID, "Shelf", "shelf-k3f9", "keyhash")
	require.NoError(t, err)

	content := testutil.ZipEPUBDirectory(t, fixture)
	sum := domain.EPUBContentDigest(content)
	sha := sum[len("sha256:"):]
	objects := objectstoretest.NewFake(time.Now)
	files := libraryfile.NewStore(objects)
	if keepFile {
		keptSHA, err := files.Put(ctx, content)
		require.NoError(t, err)
		require.Equal(t, sha, keptSHA)
	}
	pushed, err := store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID: owner.ID, CalibreLibraryID: library.ID, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: "Pushed", Author: "Author", Language: "de",
		File: domain.LibraryFile{SHA256: sha, DocumentDigest: download.PartialMD5Of(content), Size: int64(len(content))},
	})
	require.NoError(t, err)
	pending, err := store.GetPendingLibraryFile(ctx, owner.ID, pushed.BookID)
	require.NoError(t, err)
	return &libraryHarness{store: store, owner: owner, bookID: pushed.BookID, library: library.ID, fileID: pending.ID, epub: content, digest: sha, files: files, objects: objects, analysis: &acquisitionAnalysis{}}
}

func (h *libraryHarness) worker() *EPUBAcquisitionWorker {
	return h.workerWith(h.analysis)
}

func (h *libraryHarness) workerWith(analysis EPUBAcquisitionSubmission) *EPUBAcquisitionWorker {
	worker := &EPUBAcquisitionWorker{Store: h.store, Analysis: analysis}
	return worker.WithLibraryFiles(LibraryFileAcquisition{
		Files: h.store,
		Read:  h.files.Read,
		Import: func(ctx context.Context, owner, language, bookID string, file epub.LocalFile) (epub.ImportResult, error) {
			return epub.ImportBytes(ctx, epub.NewService(h.store, time.Now), owner, language, bookID, file)
		},
	})
}

// has reports whether the object store holds the file with sha.
func (h *libraryHarness) has(t *testing.T, sha string) bool {
	t.Helper()
	has, err := h.files.Has(t.Context(), sha)
	require.NoError(t, err)
	return has
}

func (h *libraryHarness) work(worker *EPUBAcquisitionWorker) error {
	return worker.Work(context.Background(), &river.Job[EPUBAcquisitionArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   EPUBAcquisitionArgs{OwnerID: h.owner.ID, BookID: h.bookID},
	})
}

// workAs runs the worker as the River job with id, so a result it records on
// the job is stored where /jobs reads it.
func (h *libraryHarness) workAs(worker *EPUBAcquisitionWorker, id int64) error {
	return worker.Work(context.Background(), &river.Job[EPUBAcquisitionArgs]{
		JobRow: &rivertype.JobRow{ID: id},
		Args:   EPUBAcquisitionArgs{OwnerID: h.owner.ID, BookID: h.bookID},
	})
}

func TestEPUBAcquisitionWorkerPreparesAPushedBookFromItsLibraryFile(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()

	require.NoError(t, h.work(h.worker()))

	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.Acquired, "the Book is prepared from the kept file")
	assert.Equal(t, 1, h.analysis.calls, "analysis is submitted for the imported source")
	assert.Equal(t, detail.Acquired.Source.ID, h.analysis.sourceID)
	assert.Nil(t, detail.EPUBAcquisition)

	var state, documentDigest string
	var revision *string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `
		SELECT f.state, f.content_revision_id::text, r.document_digest
		  FROM library_files f JOIN source_content_revisions r ON r.owner_id = f.owner_id AND r.revision_id = f.content_revision_id
		 WHERE f.owner_id = $1 AND f.book_id = $2`, h.owner.ID, h.bookID).Scan(&state, &revision, &documentDigest))
	assert.Equal(t, "current", state, "the pending file becomes current")
	assert.Equal(t, detail.Acquired.Source.ContentRevisionID, *revision)
	assert.Equal(t, download.PartialMD5Of(h.epub), documentDigest, "the revision records the Library file's Document digest")
	var origin string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT origin FROM source_content_revision_document_digests WHERE owner_id = $1 AND revision_id = $2 AND document_digest = $3`, h.owner.ID, *revision, documentDigest).Scan(&origin))
	assert.Equal(t, string(domain.DocumentDigestOriginLibraryFile), origin, "the set records the digest as a Library file's")

	_, err = h.store.GetPendingLibraryFile(ctx, h.owner.ID, h.bookID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	kept, err := h.files.Read(ctx, h.digest)
	require.NoError(t, err)
	assert.Equal(t, h.epub, kept, "the Library file itself is untouched")
}

func TestEPUBAcquisitionWorkerRecordsAMissingLibraryFileAsAFetchFailure(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, false)
	ctx := context.Background()

	err := h.work(h.worker())

	require.Error(t, err)
	detail, getErr := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, getErr)
	require.NotNil(t, detail.EPUBAcquisition)
	assert.Equal(t, domain.BookPreparationStageFetch, detail.EPUBAcquisition.Stage)
	assert.Equal(t, domain.BookPreparationCodeLibraryFileMissing, detail.EPUBAcquisition.Code)
	assert.Equal(t, domain.AcquisitionLibraryFileMissing, detail.Classification().Acquisition.State)
	assert.Equal(t, domain.RecoveryRetryAcquisition, detail.Classification().Recovery)
	assert.Nil(t, detail.Acquired)
	assert.Zero(t, h.analysis.calls)
	pending, err := h.store.GetPendingLibraryFile(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err, "a failed preparation leaves the file pending so Retry can resubmit it")
	assert.Equal(t, h.fileID, pending.ID)
}

// failingCompletion makes the completion of the Library file fail while the
// import itself succeeds.
type failingCompletion struct {
	LibraryFiles
	fail bool
}

func (f *failingCompletion) CompleteLibraryFile(ctx context.Context, owner, bookID string, file domain.LibraryFile, revisionID string) (string, error) {
	if f.fail {
		return "", errors.New("completion refused")
	}
	return f.LibraryFiles.CompleteLibraryFile(ctx, owner, bookID, file, revisionID)
}

func (f *failingCompletion) JoinUnchangedLibraryFile(ctx context.Context, owner, bookID, sourceID, revisionID string, file domain.LibraryFile) (bool, string, error) {
	if f.fail {
		return false, "", errors.New("join refused")
	}
	return f.LibraryFiles.JoinUnchangedLibraryFile(ctx, owner, bookID, sourceID, revisionID, file)
}

// racingJoin queues another run between the worker's unchanged-file comparison
// and its join transaction, as a concurrent submission would.
type racingJoin struct {
	LibraryFiles
	race func()
}

func (r *racingJoin) JoinUnchangedLibraryFile(ctx context.Context, owner, bookID, sourceID, revisionID string, file domain.LibraryFile) (bool, string, error) {
	r.race()
	return r.LibraryFiles.JoinUnchangedLibraryFile(ctx, owner, bookID, sourceID, revisionID, file)
}

func TestEPUBAcquisitionWorkerFailsWhenTheLibraryFileCannotBeCompleted(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	files := &failingCompletion{LibraryFiles: h.store, fail: true}
	worker := h.worker()
	worker.Library.Files = files

	require.Error(t, h.work(worker), "the job fails rather than succeeding with a pending file")
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.EPUBAcquisition, "the failure is recorded for Retry")
	assert.Zero(t, h.analysis.calls)
	_, err = h.store.GetPendingLibraryFile(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err, "the file is still pending")

	files.fail = false
	require.NoError(t, h.work(worker), "the rerun completes the file")
	_, err = h.store.GetPendingLibraryFile(ctx, h.owner.ID, h.bookID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	assert.Equal(t, 1, h.analysis.calls)
}

func TestRetryAfterARestoredLibraryFilePreparesTheBookAndPromotesTheFile(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, false)
	ctx := context.Background()
	worker := h.worker()
	require.Error(t, h.work(worker), "the first run finds the file missing")

	_, err := h.files.Put(ctx, h.epub)
	require.NoError(t, err)
	require.NoError(t, h.work(worker), "Retry runs the job again")

	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.Acquired, "the Book is prepared from the kept file")
	assert.Nil(t, detail.EPUBAcquisition, "the failure is cleared")
	assert.Equal(t, 1, h.analysis.calls)
	var state string
	require.NoError(t, h.store.Pool().QueryRow(ctx,
		`SELECT state FROM library_files WHERE owner_id = $1 AND book_id = $2`, h.owner.ID, h.bookID).Scan(&state))
	assert.Equal(t, "current", state, "the pending file is promoted")
}

// pushFile pushes content as the next version of the harness's Calibre book,
// keeping it in the object store as the push handler does.
func (h *libraryHarness) pushFile(t *testing.T, content []byte) (sha string) {
	t.Helper()
	sum := domain.EPUBContentDigest(content)
	sha = sum[len("sha256:"):]
	keptSHA, err := h.files.Put(context.Background(), content)
	require.NoError(t, err)
	require.Equal(t, sha, keptSHA)
	result, err := h.store.PushCalibreBook(context.Background(), domain.CalibrePushBook{
		OwnerID: h.owner.ID, CalibreLibraryID: h.library, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: "Pushed", Author: "Author", Language: "de",
		File: domain.LibraryFile{SHA256: sha, DocumentDigest: download.PartialMD5Of(content), Size: int64(len(content))},
	})
	require.NoError(t, err)
	require.Equal(t, domain.CalibrePushNewFile, result.Outcome)
	return sha
}

// pushNewFile pushes the next bytes of the harness's Calibre book, keeping them
// in the object store as the push handler does.
func (h *libraryHarness) pushNewFile(t *testing.T) (content []byte, sha string) {
	t.Helper()
	content = testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-reimport"))
	sha = h.pushFile(t, content)
	return content, sha
}

func (h *libraryHarness) libraryFileRows(t *testing.T) map[string]string {
	t.Helper()
	rows, err := h.store.Pool().Query(context.Background(), `SELECT state, sha256 FROM library_files WHERE owner_id = $1 AND book_id = $2`, h.owner.ID, h.bookID)
	require.NoError(t, err)
	defer rows.Close()
	states := map[string]string{}
	for rows.Next() {
		var state, sha string
		require.NoError(t, rows.Scan(&state, &sha))
		states[state] = sha
	}
	require.NoError(t, rows.Err())
	return states
}

func TestAnImportedNewFileBecomesCurrentAndTheSupersededObjectStaysForTheSweep(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	first, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	firstRevision := first.Acquired.Source.ContentRevisionID

	_, newSHA := h.pushNewFile(t)
	require.Equal(t, map[string]string{"current": h.digest, "pending": newSHA}, h.libraryFileRows(t), "the current file keeps serving until the import succeeds")
	require.True(t, h.has(t, h.digest))
	require.NoError(t, h.work(worker))

	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.Acquired)
	assert.NotEqual(t, firstRevision, detail.Acquired.Source.ContentRevisionID, "the new bytes are a new content revision")
	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t))
	var currentRevision string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT content_revision_id::text FROM library_files WHERE owner_id = $1 AND book_id = $2`, h.owner.ID, h.bookID).Scan(&currentRevision))
	assert.Equal(t, detail.Acquired.Source.ContentRevisionID, currentRevision, "the new file is current for the new revision")
	assert.True(t, h.has(t, newSHA))
	assert.True(t, h.has(t, h.digest), "the superseded object stays until the sweep")
	var oldDigest *string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT document_digest FROM source_content_revisions WHERE owner_id = $1 AND revision_id = $2`, h.owner.ID, firstRevision).Scan(&oldDigest))
	require.NotNil(t, oldDigest)
	assert.Equal(t, download.PartialMD5Of(h.epub), *oldDigest, "the superseded revision keeps its Document digest")
}

func TestAChangedIdentifierRepushAttachesToTheBooksCurrentSource(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	before := h.prepareAndPublish(t)
	sourceID := before.Acquired.Source.ID
	firstRevision := before.Acquired.Source.ContentRevisionID

	content, _ := h.pushNewFile(t)
	first, err := epub.ExtractV2(h.epub)
	require.NoError(t, err)
	changed, err := epub.ExtractV2(content)
	require.NoError(t, err)
	require.NotEqual(t, first.Book.SourceIdentifier, changed.Book.SourceIdentifier, "the changed file declares a different first identifier")

	capabilities := analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{{
		Language: "de", SupportedFeatures: []string{"tokenize", "pos", "lemma", "depparse"}, Ready: true,
	}}}}
	client, err := NewClient(h.store.Pool(), h.store, &analyzertest.Fake{}, capabilities, time.Now)
	require.NoError(t, err)
	require.NoError(t, h.work(h.workerWith(NewService(h.store.Pool(), client))))

	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.Acquired)
	retained, err := epub.Retain(bytes.NewReader(content), int64(len(content)), epub.DefaultRetainedLimit)
	require.NoError(t, err)
	expectedDigest := domain.EPUBContentDigest(retained.Content)

	t.Run("the Book keeps its one source material and gains a new current revision", func(t *testing.T) {
		require.Equal(t, sourceID, detail.Acquired.Source.ID, "the re-push attaches to the Book's existing source")
		require.NotEqual(t, firstRevision, detail.Acquired.Source.ContentRevisionID)
		require.Equal(t, expectedDigest, detail.Acquired.Source.ContentHash)
		var sources int
		require.NoError(t, h.store.Pool().QueryRow(ctx,
			`SELECT count(*) FROM source_materials WHERE owner_id=$1 AND book_id=$2`, h.owner.ID, h.bookID).Scan(&sources))
		require.Equal(t, 1, sources, "the changed identifier creates no second source material")
	})

	t.Run("the current Library file names the imported revision and accepts its Document digest", func(t *testing.T) {
		var currentRevision, revisionDigest string
		require.NoError(t, h.store.Pool().QueryRow(ctx, `
			SELECT lf.content_revision_id::text, r.content_digest
			  FROM library_files lf
			  JOIN source_content_revisions r ON r.owner_id = lf.owner_id AND r.revision_id = lf.content_revision_id
			 WHERE lf.owner_id = $1 AND lf.book_id = $2 AND lf.state = 'current'`,
			h.owner.ID, h.bookID).Scan(&currentRevision, &revisionDigest))
		require.Equal(t, detail.Acquired.Source.ContentRevisionID, currentRevision)
		require.Equal(t, expectedDigest, revisionDigest)
		require.Contains(t, h.revisionDocumentDigests(t, currentRevision), download.PartialMD5Of(content))
	})

	t.Run("an analysis run is queued for the new revision", func(t *testing.T) {
		var runs int
		require.NoError(t, h.store.Pool().QueryRow(ctx, `
			SELECT count(*) FROM analysis_runs
			 WHERE owner_id = $1 AND source_material_id = $2 AND content_revision_id = $3 AND state = 'queued'`,
			h.owner.ID, sourceID, detail.Acquired.Source.ContentRevisionID).Scan(&runs))
		require.Equal(t, 1, runs)
	})
}

func TestASupersededFileAnotherLearnerStillReferencesStaysInTheBucket(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	other, err := h.store.CreateUser(ctx, "library-sharer")
	require.NoError(t, err)
	otherLibrary, err := h.store.CreateCalibreLibrary(ctx, other.ID, "Other shelf", "other-k3f9", "keyhash")
	require.NoError(t, err)
	_, err = h.store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID: other.ID, CalibreLibraryID: otherLibrary.ID, CalibreUUID: "99999999-2222-3333-4444-555555555555",
		Title: "Shared", Author: "Author", Language: "de",
		File: domain.LibraryFile{SHA256: h.digest, DocumentDigest: download.PartialMD5Of(h.epub), Size: int64(len(h.epub))},
	})
	require.NoError(t, err)

	h.pushNewFile(t)
	require.NoError(t, h.work(worker))

	assert.True(t, h.has(t, h.digest), "another learner's Book still names the file")
}

func TestAFailedImportKeepsThePreviousFileCurrentAndThePendingFileForRetry(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	_, newSHA := h.pushNewFile(t)
	realImport := worker.Library.Import
	worker.Library.Import = func(context.Context, string, string, string, epub.LocalFile) (epub.ImportResult, error) {
		return epub.ImportResult{}, epub.ImportError{Err: errors.New("import refused")}
	}

	require.Error(t, h.work(worker))

	assert.Equal(t, map[string]string{"current": h.digest, "pending": newSHA}, h.libraryFileRows(t))
	assert.True(t, h.has(t, h.digest))
	assert.True(t, h.has(t, newSHA))
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.EPUBAcquisition)
	assert.Equal(t, domain.BookPreparationStageImport, detail.EPUBAcquisition.Stage)
	assert.True(t, detail.HasPendingLibraryFile)

	worker.Library.Import = realImport
	require.NoError(t, h.work(worker), "Retry imports the pending file")
	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t))
}

func TestAMissingNewFileRecordsLibraryFileMissingAndRetrySucceedsOnceRestored(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	worker := h.worker()
	require.NoError(t, h.work(worker))
	content, newSHA := h.pushNewFile(t)
	require.NoError(t, h.objects.Delete(context.Background(), objectstore.PrefixLibraryFiles+newSHA))

	require.ErrorIs(t, h.work(worker), ErrLibraryFileMissing)
	detail, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.EPUBAcquisition)
	assert.Equal(t, domain.BookPreparationStageFetch, detail.EPUBAcquisition.Stage)
	assert.Equal(t, domain.BookPreparationCodeLibraryFileMissing, detail.EPUBAcquisition.Code)
	assert.Equal(t, map[string]string{"current": h.digest, "pending": newSHA}, h.libraryFileRows(t))

	restoredSHA, err := h.files.Put(context.Background(), content)
	require.NoError(t, err)
	require.Equal(t, newSHA, restoredSHA)
	require.NoError(t, h.work(worker))
	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t))
}

func TestEPUBAcquisitionWorkerFailsWithAnOrdinaryErrorWhenTheObjectStoreReadFails(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	worker := h.worker()
	worker.Library.Read = func(context.Context, string) ([]byte, error) {
		return nil, errors.New("object store unreachable")
	}

	err := h.work(worker)

	require.ErrorContains(t, err, "object store unreachable")
	require.NotErrorIs(t, err, ErrLibraryFileMissing, "a store failure is not a missing file")
	detail, getErr := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, getErr)
	require.NotNil(t, detail.EPUBAcquisition)
	assert.Equal(t, domain.BookPreparationStageImport, detail.EPUBAcquisition.Stage)
	assert.Equal(t, domain.BookPreparationCodeEPUBImportFailed, detail.EPUBAcquisition.Code)
}

func TestAReadBookWithAPendingLibraryFileIsPreparedFromIt(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	require.NoError(t, h.store.MarkBookPreviouslyRead(ctx, h.owner.ID, h.bookID, time.Now()))
	_, newSHA := h.pushNewFile(t)
	calls := h.analysis.calls

	require.NoError(t, h.work(worker))

	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t), "the new file is current")
	assert.True(t, h.has(t, h.digest), "the superseded object stays until the sweep")
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	assert.False(t, detail.HasPendingLibraryFile)
	assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket(), "the Book stays Read")
	assert.Equal(t, calls+1, h.analysis.calls, "the new file is analysed, so the Read Book's Corpus is what was read")
	assert.Equal(t, calls+1, h.analysis.unguarded, "a pushed file's analysis does not wait for To Read intent")
	assert.Equal(t, detail.Acquired.Source.ID, h.analysis.sourceID)
}

func TestACurrentReadingBookWithANewPendingFileIsPreparedAndStaysInReading(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	seedProjectionCurrent(t, ctx, h.store, h.owner.ID, h.bookID)
	_, newSHA := h.pushNewFile(t)
	calls := h.analysis.calls

	require.NoError(t, h.work(worker))

	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t))
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketStarted, detail.WorkflowBucket(), "the Reading report keeps the Book Started")
	assert.Equal(t, calls+1, h.analysis.calls, "the new content revision is analysed")
	assert.Equal(t, calls+1, h.analysis.unguarded)
}

func TestAPushedToReadBookIsAnalysedAfterItsFileIsImported(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)

	require.NoError(t, h.work(h.worker()))

	assert.Equal(t, 1, h.analysis.unguarded, "a pushed file's analysis is submitted like the Read and Current reading Books'")
}

func TestASecondPushDuringAnImportIsImportedNextWithoutAFailure(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	realImport := worker.Library.Import
	var newSHA string
	imports := 0
	worker.Library.Import = func(ctx context.Context, owner, language, bookID string, file epub.LocalFile) (epub.ImportResult, error) {
		imports++
		result, err := realImport(ctx, owner, language, bookID, file)
		if imports == 1 {
			_, newSHA = h.pushNewFile(t)
		}
		return result, err
	}

	require.NoError(t, h.work(worker), "the newer file is imported in the same job")

	assert.Equal(t, 2, imports)
	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t), "the newer file is current, with no learner action")
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	assert.Nil(t, detail.EPUBAcquisition, "no failure is recorded")
	assert.False(t, detail.HasPendingLibraryFile)
	var currentRevision string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT content_revision_id::text FROM library_files WHERE owner_id = $1 AND book_id = $2`, h.owner.ID, h.bookID).Scan(&currentRevision))
	assert.Equal(t, detail.Acquired.Source.ContentRevisionID, currentRevision)
	assert.Equal(t, 1, h.analysis.calls, "the newest revision is analysed once")
	assert.Equal(t, detail.Acquired.Source.ID, h.analysis.sourceID)
}

func TestASecondPushDuringAnImportCompletesAgainstTheImportedFile(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	realImport := worker.Library.Import
	var newSHA string
	worker.Library.Import = func(ctx context.Context, owner, language, bookID string, file epub.LocalFile) (epub.ImportResult, error) {
		if newSHA == "" {
			result, err := realImport(ctx, owner, language, bookID, file)
			_, newSHA = h.pushNewFile(t)
			return result, err
		}
		return epub.ImportResult{}, epub.ImportError{Err: errors.New("import refused")}
	}

	require.Error(t, h.work(worker), "the newer file's import fails")

	assert.Equal(t, map[string]string{"current": h.digest, "pending": newSHA}, h.libraryFileRows(t),
		"the imported file is current and the newer one stays pending for Retry")
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	var currentRevision string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT content_revision_id::text FROM library_files WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`, h.owner.ID, h.bookID).Scan(&currentRevision))
	assert.Equal(t, detail.Acquired.Source.ContentRevisionID, currentRevision)
	require.NotNil(t, detail.EPUBAcquisition)
	assert.Equal(t, domain.BookPreparationStageImport, detail.EPUBAcquisition.Stage)
}

func TestPushingABookWithAnEntryFailureClearsItAndPreparesIt(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	require.NoError(t, h.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: h.owner.ID, BookID: h.bookID,
		Stage: domain.BookPreparationStageEntry, Code: domain.BookPreparationCodeCatalogEntryMissing,
	}))

	require.NoError(t, h.work(h.worker()))

	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	assert.Nil(t, detail.EPUBAcquisition, "the push clears the entry failure")
	assert.NotNil(t, detail.Acquired, "the pushed file is prepared")
}

// prepareAndPublish prepares the harness's Book from its first file and
// publishes the analysis, as a later push finds it. It returns the detail the
// published Book reads.
func (h *libraryHarness) prepareAndPublish(t *testing.T) domain.MyBook {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.work(h.worker()))
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.Acquired)
	publishCurrentAnalysis(t, ctx, h.store, h.owner.ID, h.bookID, detail.Acquired.Source.ID)
	detail, err = h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.Equal(t, domain.PublishedCurrent, detail.Acquired.Signals.Published)
	require.Equal(t, domain.RunCompleted, detail.Acquired.Signals.LatestRun)
	return detail
}

// preparationCounts is what a join must leave unchanged: no content revision,
// snapshot, unit or analysis run is created.
type preparationCounts struct {
	revisions int
	snapshots int
	units     int
	runs      int
}

// preparationCounts reports the content revisions, snapshots, units and analysis
// runs the Book's source holds, so a test can prove a join created none.
func (h *libraryHarness) preparationCounts(t *testing.T) preparationCounts {
	t.Helper()
	var sourceID string
	require.NoError(t, h.store.Pool().QueryRow(context.Background(),
		`SELECT id::text FROM source_materials WHERE owner_id=$1 AND book_id=$2`, h.owner.ID, h.bookID).Scan(&sourceID))
	var counts preparationCounts
	require.NoError(t, h.store.Pool().QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM source_content_revisions WHERE owner_id=$1 AND source_material_id=$2),
		       (SELECT count(*) FROM source_material_unit_snapshots WHERE owner_id=$1 AND source_material_id=$2),
		       (SELECT count(*) FROM source_material_units WHERE owner_id=$1 AND source_material_id=$2),
		       (SELECT count(*) FROM analysis_runs WHERE owner_id=$1 AND source_material_id=$2)`,
		h.owner.ID, sourceID).Scan(&counts.revisions, &counts.snapshots, &counts.units, &counts.runs))
	return counts
}

// recordAcquisitionJob inserts the River job row the test is about to run as, as
// River records a running job, and returns its id. Completing it afterwards lets
// /jobs read the preparation's result.
func (h *libraryHarness) recordAcquisitionJob(t *testing.T) int64 {
	t.Helper()
	args, err := json.Marshal(EPUBAcquisitionArgs{OwnerID: h.owner.ID, BookID: h.bookID})
	require.NoError(t, err)
	var id int64
	require.NoError(t, h.store.Pool().QueryRow(context.Background(), `
		INSERT INTO river_job(kind, args, state, queue, max_attempts, priority, attempt)
		VALUES ('epub_acquisition', $1::jsonb, 'running', 'epub_acquisition', 1, 1, 1)
		RETURNING id`, args).Scan(&id))
	return id
}

// completeAcquisitionJob settles the River job row a test inserted, as River
// does when Work returns nil.
func (h *libraryHarness) completeAcquisitionJob(t *testing.T, id int64) {
	t.Helper()
	_, err := h.store.Pool().Exec(context.Background(),
		`UPDATE river_job SET state='completed', finalized_at=now() WHERE id=$1`, id)
	require.NoError(t, err)
}

// revisionDocumentDigests returns the Document digests the revision accepts.
func (h *libraryHarness) revisionDocumentDigests(t *testing.T, revisionID string) []string {
	t.Helper()
	rows, err := h.store.Pool().Query(context.Background(),
		`SELECT document_digest FROM source_content_revision_document_digests WHERE owner_id=$1 AND revision_id=$2`, h.owner.ID, revisionID)
	require.NoError(t, err)
	defer rows.Close()
	var digests []string
	for rows.Next() {
		var digest string
		require.NoError(t, rows.Scan(&digest))
		digests = append(digests, digest)
	}
	require.NoError(t, rows.Err())
	return digests
}

// structureOffer returns the Source structure update offer the Book's source has.
func (h *libraryHarness) structureOffer(t *testing.T, sourceID string) domain.SourceStructureUpdateCandidate {
	t.Helper()
	service := &Service{pool: h.store.Pool(), store: h.store}
	candidates, err := service.SourceStructureUpdateCandidates(context.Background(), h.owner.ID, []string{sourceID})
	require.NoError(t, err)
	return candidates[sourceID]
}

// metadataOnlyVariant returns the harness's EPUB with only the package
// document's title changed, as Calibre rewrites it when its metadata changes.
func (h *libraryHarness) metadataOnlyVariant(t *testing.T) []byte {
	t.Helper()
	return testutil.MutateEPUB(t, h.epub, func(files map[string][]byte) {
		testutil.ReplaceOnce(t, files, "OPS/package.opf",
			"<dc:title>Main Text Fixture</dc:title>",
			"<dc:title>Main Text Fixture, revised by Calibre</dc:title>")
	})
}

func TestAMetadataOnlyLibraryFileJoinsThePublishedRevision(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	before := h.prepareAndPublish(t)
	revisionID, runID := before.Acquired.Source.ContentRevisionID, before.Acquired.AnalysisRunID
	beforeCounts := h.preparationCounts(t)
	target := sourcecheck.ConfiguredTarget()
	_, err := h.store.Pool().Exec(ctx, `
		INSERT INTO source_structure_checks(owner_id, source_material_id, content_revision_id, snapshot_id,
			target_contract_version, structure_convention_set, outcome, result_identity)
		VALUES ($1, $2, $3, $4, $5, $6, 'update_available', 'checked-identity')`,
		h.owner.ID, before.Acquired.Source.ID, revisionID, before.Acquired.Source.ContentSnapshotID,
		target.ContractVersion, target.ConventionSet)
	require.NoError(t, err)
	offerBefore := h.structureOffer(t, before.Acquired.Source.ID)
	require.NotEmpty(t, offerBefore.ResultIdentity)

	variant := h.metadataOnlyVariant(t)
	variantSHA := h.pushFile(t, variant)
	jobID := h.recordAcquisitionJob(t)
	require.NoError(t, h.workAs(worker, jobID))
	h.completeAcquisitionJob(t, jobID)

	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)
	digests := h.revisionDocumentDigests(t, revisionID)

	device, err := h.store.CreateDevice(ctx, h.owner.ID, "Palma", "palma-join", "hash")
	require.NoError(t, err)
	h.store.SetPositionAnchorEnqueuer(EnqueuePositionAnchorsTx)
	require.NoError(t, h.store.RecordKosyncPush(ctx, h.owner.ID, device.ID, domain.KosyncPush{
		Document:   download.PartialMD5Of(variant),
		Progress:   "/body/DocFragment[2]/body/p[1]/text().0",
		Percentage: 0.2,
		Device:     "Palma",
		DeviceID:   "palma-join",
	}, time.Now()))
	var rawArgs []byte
	require.NoError(t, h.store.Pool().QueryRow(ctx,
		`SELECT args FROM river_job WHERE kind=$1 ORDER BY id DESC LIMIT 1`,
		(PositionAnchorArgs{}).Kind()).Scan(&rawArgs))
	var anchorArgs PositionAnchorArgs
	require.NoError(t, json.Unmarshal(rawArgs, &anchorArgs))
	require.NoError(t, NewPositionAnchorWorker(h.store, libraryfile.NewStore(objectstoretest.NewFake(time.Now)), time.Now).Work(ctx, &river.Job[PositionAnchorArgs]{Args: anchorArgs}))

	t.Run("the Book keeps its content revision, snapshot and published analysis", func(t *testing.T) {
		require.Equal(t, revisionID, after.Acquired.Source.ContentRevisionID, "the Book keeps its content revision")
		require.Equal(t, before.Acquired.Source.ContentSnapshotID, after.Acquired.Source.ContentSnapshotID, "the snapshot stays current")
		require.Equal(t, runID, after.Acquired.AnalysisRunID, "the published analysis stays")
	})
	t.Run("no analysis is submitted for a joined file", func(t *testing.T) {
		require.Equal(t, 1, h.analysis.calls)
	})
	t.Run("the pushed file becomes current and the replaced object stays for the sweep", func(t *testing.T) {
		require.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t), "the pushed file becomes current")
		require.True(t, h.has(t, h.digest), "the replaced object stays until the sweep")
	})
	t.Run("no revision, snapshot, unit or analysis run is created", func(t *testing.T) {
		require.Equal(t, beforeCounts, h.preparationCounts(t))
	})
	t.Run("the revision accepts the joined file's Document digest", func(t *testing.T) {
		require.ElementsMatch(t, []string{download.PartialMD5Of(h.epub), download.PartialMD5Of(variant)}, digests,
			"the revision accepts the joined file's Document digest as well as its own")
		var origin string
		require.NoError(t, h.store.Pool().QueryRow(ctx, `
			SELECT origin FROM source_content_revision_document_digests
			 WHERE owner_id=$1 AND revision_id=$2 AND document_digest=$3`,
			h.owner.ID, revisionID, download.PartialMD5Of(variant)).Scan(&origin))
		require.Equal(t, string(domain.DocumentDigestOriginLibraryFile), origin)
	})
	t.Run("the revision's single Document digest column is untouched", func(t *testing.T) {
		var legacy string
		require.NoError(t, h.store.Pool().QueryRow(ctx,
			`SELECT document_digest FROM source_content_revisions WHERE owner_id=$1 AND revision_id=$2`,
			h.owner.ID, revisionID).Scan(&legacy))
		require.Equal(t, download.PartialMD5Of(h.epub), legacy, "the single Document digest column is untouched")
	})
	t.Run("the Calibre copy's digest links and anchors progress through device sync", func(t *testing.T) {
		var links int
		require.NoError(t, h.store.Pool().QueryRow(ctx,
			`SELECT count(*) FROM document_links WHERE owner_id=$1 AND book_id=$2 AND document_digest=$3`,
			h.owner.ID, h.bookID, download.PartialMD5Of(variant)).Scan(&links))
		require.Equal(t, 1, links, "the digest links automatically to the Book")
		var reports int
		require.NoError(t, h.store.Pool().QueryRow(ctx,
			`SELECT count(*) FROM reading_position_reports
			  WHERE owner_id=$1 AND book_id=$2 AND source='progress_sync' AND document_digest=$3`,
			h.owner.ID, h.bookID, download.PartialMD5Of(variant)).Scan(&reports))
		require.Equal(t, 1, reports, "the device's push becomes a report of the Book")
		var anchored int
		require.NoError(t, h.store.Pool().QueryRow(ctx,
			`SELECT count(*) FROM reading_position_anchors anchor
			   JOIN reading_position_reports report ON report.id = anchor.report_id
			  WHERE report.owner_id = $1 AND report.book_id = $2`, h.owner.ID, h.bookID).Scan(&anchored))
		require.Equal(t, 1, anchored, "the Calibre copy's Document digest anchors progress after joining")
	})
	t.Run("a pending structure update offer is unaffected", func(t *testing.T) {
		require.Equal(t, offerBefore, h.structureOffer(t, before.Acquired.Source.ID))
	})
	t.Run("the Book stays in Reading", func(t *testing.T) {
		require.Equal(t, domain.MyBookBucketToRead, after.WorkflowBucket(), "the Book's place in Reading is untouched")
	})
	t.Run("the preparation's result says its text was unchanged", func(t *testing.T) {
		rows, err := h.store.ListBookPreparationJobs(ctx, h.owner.ID)
		require.NoError(t, err)
		var joined *domain.BookPreparationJob
		for i := range rows {
			if rows[i].Kind == domain.BookPreparationKindEPUBAcquisition && rows[i].JobID == jobID {
				joined = &rows[i]
			}
		}
		require.NotNil(t, joined, "the preparation row is listed")
		require.True(t, joined.TextUnchanged, "the preparation's result says its text was unchanged")
	})
}

func TestACoverOnlyLibraryFileJoinsThePublishedRevision(t *testing.T) {
	t.Parallel()
	h := newLibraryHarnessFrom(t, true, filepath.Join("..", "epub", "testfixtures", "illustrated"))
	worker := h.worker()
	before := h.prepareAndPublish(t)
	beforeCounts := h.preparationCounts(t)

	variant := testutil.MutateEPUB(t, h.epub, func(files map[string][]byte) {
		files["OPS/images/cover.jpg"] = []byte("a cover Calibre rewrote")
	})
	variantSHA := h.pushFile(t, variant)
	require.NoError(t, h.work(worker))

	after, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)
	digests := h.revisionDocumentDigests(t, before.Acquired.Source.ContentRevisionID)

	t.Run("the Book keeps its content revision", func(t *testing.T) {
		require.Equal(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
	})
	t.Run("no analysis is submitted", func(t *testing.T) {
		require.Equal(t, 1, h.analysis.calls)
	})
	t.Run("the pushed file becomes current", func(t *testing.T) {
		require.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
	})
	t.Run("the revision accepts the joined file's Document digest", func(t *testing.T) {
		require.Contains(t, digests, download.PartialMD5Of(variant))
	})
	t.Run("nothing is created", func(t *testing.T) {
		require.Equal(t, beforeCounts, h.preparationCounts(t))
	})
}

func TestAChangedLibraryFileIsPreparedAsToday(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(t *testing.T, files map[string][]byte)
	}{
		{
			name: "changed text is a new content revision",
			mutate: func(t *testing.T, files map[string][]byte) {
				t.Helper()
				testutil.ReplaceOnce(t, files, "OPS/Text/chapter-two.xhtml", "Haupttext zwei", "Haupttext drei")
			},
		},
		{
			name: "reformatted markup with the same text is a new content revision",
			mutate: func(t *testing.T, files map[string][]byte) {
				t.Helper()
				testutil.ReplaceOnce(t, files, "OPS/Text/chapter-one.xhtml",
					"<p>Dies ist Haupttext eins.</p>",
					`<p class="polished">Dies ist Haupttext eins.</p>`)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newLibraryHarness(t, true)
			worker := h.worker()
			before := h.prepareAndPublish(t)

			variant := testutil.MutateEPUB(t, h.epub, func(files map[string][]byte) {
				tt.mutate(t, files)
			})
			variantSHA := h.pushFile(t, variant)
			require.NoError(t, h.work(worker))

			after, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
			require.NoError(t, err)
			require.NotNil(t, after.Acquired)

			t.Run("the file is a new content revision", func(t *testing.T) {
				require.NotEqual(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
			})
			t.Run("the file is analysed", func(t *testing.T) {
				require.Equal(t, 2, h.analysis.calls)
			})
			t.Run("the pushed file becomes current", func(t *testing.T) {
				require.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
			})
		})
	}
}

func TestAPushedFileForAnUnpublishedBookIsPreparedAsToday(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	worker := h.worker()
	require.NoError(t, h.work(worker))
	before, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.Equal(t, domain.PublishedNone, before.Acquired.Signals.Published)
	variantSHA := h.pushFile(t, h.metadataOnlyVariant(t))
	require.NoError(t, h.work(worker))

	after, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)

	t.Run("a Book with no published analysis compares nothing", func(t *testing.T) {
		require.NotEqual(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
	})
	t.Run("the pushed file is analysed", func(t *testing.T) {
		require.Equal(t, 2, h.analysis.calls)
	})
	t.Run("the pushed file becomes current", func(t *testing.T) {
		require.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
	})
}

func TestAFilePushedWhileANewerRunIsNotCompletedIsPreparedAsToday(t *testing.T) {
	t.Parallel()
	tests := []struct {
		state string
		want  domain.LatestRunSignal
	}{
		{state: "queued", want: domain.RunQueued},
		{state: "running", want: domain.RunRunning},
		{state: "failed", want: domain.RunFailed},
		{state: "cancelled", want: domain.RunCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			h := newLibraryHarness(t, true)
			ctx := context.Background()
			worker := h.worker()
			before := h.prepareAndPublish(t)
			var jobID int64
			require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT COALESCE(MAX(river_job_id),0)+1000 FROM analysis_jobs`).Scan(&jobID))
			var runID string
			require.NoError(t, h.store.Pool().QueryRow(ctx, `
				INSERT INTO analysis_runs(owner_id, source_material_id, content_revision_id, snapshot_id,
					analyzer_name, analyzer_version, config_identity, state)
				VALUES ($1, $2, $3, $4, 'test', '1', 'newer-run', $5)
				RETURNING id::text`,
				h.owner.ID, before.Acquired.Source.ID, before.Acquired.Source.ContentRevisionID, before.Acquired.Source.ContentSnapshotID, tt.state).Scan(&runID))
			_, err := h.store.Pool().Exec(ctx, `
				INSERT INTO analysis_jobs(river_job_id, owner_id, source_material_id, content_hash, display_number, analysis_run_id)
				VALUES ($1, $2, $3, $4, 1, $5)`,
				jobID, h.owner.ID, before.Acquired.Source.ID, before.Acquired.Source.ContentHash, runID)
			require.NoError(t, err)
			reloaded, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
			require.NoError(t, err)
			require.Equal(t, tt.want, reloaded.Acquired.Signals.LatestRun)

			variantSHA := h.pushFile(t, h.metadataOnlyVariant(t))
			require.NoError(t, h.work(worker))

			after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
			require.NoError(t, err)
			require.NotNil(t, after.Acquired)
			t.Run("a newer run that is not completed is prepared as today", func(t *testing.T) {
				require.NotEqual(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
			})
			t.Run("the file is analysed", func(t *testing.T) {
				require.Equal(t, 2, h.analysis.calls)
			})
			t.Run("the pushed file becomes current", func(t *testing.T) {
				require.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
			})
		})
	}
}

func TestAnUnchangedFileJoinsWhenTheSnapshotPredatesTheExtractionContract(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	retained, err := epub.Retain(bytes.NewReader(h.epub), int64(len(h.epub)), epub.DefaultRetainedLimit)
	require.NoError(t, err)
	source, err := h.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: h.owner.ID, Language: "de", SourceIdentifier: "older-contract-" + h.bookID,
		Title: "Pushed", MediaType: "application/epub+zip", Content: retained.Content, FullText: "Haupttext eins.",
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, h.bookID), Order: 0, SpineIndex: 0, ManifestID: h.bookID,
		SourceHref: h.bookID, ResolvedHref: h.bookID, Text: "Haupttext eins.",
		EndOffset: 15, MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner.ID, h.bookID, source.ID))
	publishCurrentAnalysis(t, ctx, h.store, h.owner.ID, h.bookID, source.ID)
	before, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.Equal(t, source.ID, before.Acquired.Source.ID)

	variantSHA := h.pushFile(t, h.metadataOnlyVariant(t))
	require.NoError(t, h.work(h.worker()))

	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)

	t.Run("the older snapshot's contract does not make the file changed", func(t *testing.T) {
		require.Equal(t, source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
	})
	t.Run("no analysis is submitted", func(t *testing.T) {
		require.Zero(t, h.analysis.calls)
	})
	t.Run("the pushed file becomes current", func(t *testing.T) {
		require.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
	})
}

func TestRetryAfterAFailedJoinCompletesTheJoin(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	before := h.prepareAndPublish(t)
	variantSHA := h.pushFile(t, h.metadataOnlyVariant(t))
	files := &failingCompletion{LibraryFiles: h.store, fail: true}
	worker := h.worker()
	worker.Library.Files = files

	require.Error(t, h.work(worker), "the join fails rather than succeeding with a pending file")
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.EPUBAcquisition, "the failure is recorded for Retry")

	t.Run("the failed join records a retryable failure and keeps the revision", func(t *testing.T) {
		require.Equal(t, before.Acquired.Source.ContentRevisionID, detail.Acquired.Source.ContentRevisionID, "the revision is unchanged")
		require.Equal(t, 1, h.analysis.calls, "a failed join submits no analysis")
	})
	t.Run("the file stays pending beside the current one", func(t *testing.T) {
		require.Equal(t, map[string]string{"current": h.digest, "pending": variantSHA}, h.libraryFileRows(t))
	})

	files.fail = false
	require.NoError(t, h.work(worker), "Retry completes the join")

	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)

	t.Run("Retry completes the join without analysing", func(t *testing.T) {
		require.Equal(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
		require.Equal(t, 1, h.analysis.calls, "Retry submits no analysis")
		require.Nil(t, after.EPUBAcquisition, "the failure is cleared")
	})
	t.Run("the file becomes current", func(t *testing.T) {
		require.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
	})
}

func TestPushingTheSameJoinedFileAgainChangesNothing(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	before := h.prepareAndPublish(t)
	variant := h.metadataOnlyVariant(t)
	variantSHA := h.pushFile(t, variant)
	require.NoError(t, h.work(h.worker()))
	joined, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)

	result, err := h.store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID: h.owner.ID, CalibreLibraryID: h.library, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: "Pushed", Author: "Author", Language: "de",
		File: domain.LibraryFile{SHA256: variantSHA, DocumentDigest: download.PartialMD5Of(variant), Size: int64(len(variant))},
	})
	require.NoError(t, err)
	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)

	t.Run("a repeat push of the file it already holds is unchanged", func(t *testing.T) {
		require.Equal(t, domain.CalibrePushUnchanged, result.Outcome)
	})
	t.Run("nothing is left for preparation", func(t *testing.T) {
		_, err = h.store.GetPendingLibraryFile(ctx, h.owner.ID, h.bookID)
		require.ErrorIs(t, err, domain.ErrNotFound)
	})
	t.Run("the revision and published analysis stay", func(t *testing.T) {
		require.Equal(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
		require.Equal(t, joined.Acquired.AnalysisRunID, after.Acquired.AnalysisRunID)
		require.Equal(t, 1, h.analysis.calls)
	})
}

func TestARunQueuedBetweenTheComparisonAndTheJoinIsPreparedAsToday(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	before := h.prepareAndPublish(t)
	variant := h.metadataOnlyVariant(t)
	variantSHA := h.pushFile(t, variant)

	files := &racingJoin{LibraryFiles: h.store}
	worker := h.worker()
	worker.Library.Files = files
	queued := false
	files.race = func() {
		if queued {
			return
		}
		queued = true
		var jobID int64
		require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT COALESCE(MAX(river_job_id),0)+1000 FROM analysis_jobs`).Scan(&jobID))
		var runID string
		require.NoError(t, h.store.Pool().QueryRow(ctx, `
			INSERT INTO analysis_runs(owner_id, source_material_id, content_revision_id, snapshot_id,
				analyzer_name, analyzer_version, config_identity, state)
			VALUES ($1, $2, $3, $4, 'test', '1', 'raced-run', 'queued')
			RETURNING id::text`,
			h.owner.ID, before.Acquired.Source.ID, before.Acquired.Source.ContentRevisionID, before.Acquired.Source.ContentSnapshotID).Scan(&runID))
		_, err := h.store.Pool().Exec(ctx, `
			INSERT INTO analysis_jobs(river_job_id, owner_id, source_material_id, content_hash, display_number, analysis_run_id)
			VALUES ($1, $2, $3, $4, 1, $5)`,
			jobID, h.owner.ID, before.Acquired.Source.ID, before.Acquired.Source.ContentHash, runID)
		require.NoError(t, err)
	}

	require.NoError(t, h.work(worker))
	require.True(t, queued, "the run was queued between the comparison and the join")
	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)

	t.Run("the join re-check falls back to preparing the file", func(t *testing.T) {
		require.NotEqual(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
	})
	t.Run("the fallback submits analysis", func(t *testing.T) {
		require.Equal(t, 2, h.analysis.calls)
	})
	t.Run("the pushed file becomes current", func(t *testing.T) {
		require.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
	})
}

func TestAReplacedFilePushedAgainDoesNotRecordItsDigestOnTheReplacementRevision(t *testing.T) {
	t.Parallel()
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	original := h.prepareAndPublish(t)
	changed := testutil.MutateEPUB(t, h.epub, func(files map[string][]byte) {
		testutil.ReplaceOnce(t, files, "OPS/Text/chapter-two.xhtml", "Haupttext zwei", "Haupttext drei")
	})
	h.pushFile(t, changed)
	require.NoError(t, h.work(worker))
	replaced, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, replaced.Acquired)

	h.pushFile(t, h.epub)
	require.NoError(t, h.work(worker))
	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)
	digests := h.revisionDocumentDigests(t, replaced.Acquired.Source.ContentRevisionID)

	t.Run("the replaced file pushed again becomes its earlier revision", func(t *testing.T) {
		require.Equal(t, original.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
		require.NotEqual(t, replaced.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
	})
	t.Run("the replaced file's Document digest is not recorded on the replacement revision", func(t *testing.T) {
		require.NotContains(t, digests, download.PartialMD5Of(h.epub))
	})
	t.Run("the replacement revision keeps its own Document digest", func(t *testing.T) {
		require.Contains(t, digests, download.PartialMD5Of(changed))
	})
}
