//go:build integration

package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/sourcecheck"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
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
	dir      libraryfile.Dir
	analysis *acquisitionAnalysis
}

// newLibraryHarness pushes a To Read Book with a pending Library file, as the
// push handler leaves it, and keeps the file on a temporary directory.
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
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "library store", store.Close)
	owner, err := store.CreateUser(ctx, "library-worker", false)
	require.NoError(t, err)
	library, err := store.CreateCalibreLibrary(ctx, owner.ID, "Shelf", "shelf-k3f9", "keyhash")
	require.NoError(t, err)

	content := testutil.ZipEPUBDirectory(t, fixture)
	sum := domain.EPUBContentDigest(content)
	sha := sum[len("sha256:"):]
	dir := libraryfile.NewDir(t.TempDir())
	if keepFile {
		source := filepath.Join(t.TempDir(), "pushed.epub")
		require.NoError(t, os.WriteFile(source, content, 0o600))
		require.NoError(t, dir.Keep(source, sha))
	}
	pushed, err := store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID: owner.ID, CalibreLibraryID: library.ID, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: "Pushed", Author: "Author", Language: "de",
		File: domain.LibraryFile{SHA256: sha, DocumentDigest: download.PartialMD5Of(content), Size: int64(len(content))},
	})
	require.NoError(t, err)
	pending, err := store.GetPendingLibraryFile(ctx, owner.ID, pushed.BookID)
	require.NoError(t, err)
	return &libraryHarness{store: store, owner: owner, bookID: pushed.BookID, library: library.ID, fileID: pending.ID, epub: content, digest: sha, dir: dir, analysis: &acquisitionAnalysis{}}
}

func (h *libraryHarness) worker() *EPUBAcquisitionWorker {
	worker := &EPUBAcquisitionWorker{Store: h.store, Analysis: h.analysis}
	return worker.WithLibraryFiles(LibraryFileAcquisition{
		Files: h.store,
		Path:  h.dir.Path,
		Discard: func(ctx context.Context, sha256 string) error {
			return h.dir.RemoveUnreferenced(ctx, sha256, h.store.LibraryFileReferenced)
		},
		Import: func(ctx context.Context, owner, language, bookID string, file epub.LocalFile) (epub.ImportResult, error) {
			return epub.ImportLocalFile(ctx, epub.NewService(h.store), owner, language, bookID, file)
		},
	})
}

func (h *libraryHarness) work(worker *EPUBAcquisitionWorker) error {
	return worker.Work(context.Background(), &river.Job[EPUBAcquisitionArgs]{Args: EPUBAcquisitionArgs{OwnerID: h.owner.ID, BookID: h.bookID}})
}

func TestEPUBAcquisitionWorkerPreparesAPushedBookFromItsLibraryFile(t *testing.T) {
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
	path, err := h.dir.Path(h.digest)
	require.NoError(t, err)
	kept, err := os.ReadFile(path) //nolint:gosec // a test path.
	require.NoError(t, err)
	assert.Equal(t, h.epub, kept, "the Library file itself is untouched")
}

func TestEPUBAcquisitionWorkerRecordsAMissingLibraryFileAsAFetchFailure(t *testing.T) {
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

func TestEPUBAcquisitionWorkerFailsWhenTheLibraryFileCannotBeCompleted(t *testing.T) {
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
	h := newLibraryHarness(t, false)
	ctx := context.Background()
	worker := h.worker()
	require.Error(t, h.work(worker), "the first run finds the file missing")

	source := filepath.Join(t.TempDir(), "restored.epub")
	require.NoError(t, os.WriteFile(source, h.epub, 0o600))
	require.NoError(t, h.dir.Keep(source, h.digest))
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
// keeping it on the Library file directory as the push handler does.
func (h *libraryHarness) pushFile(t *testing.T, content []byte) (sha string) {
	t.Helper()
	sum := domain.EPUBContentDigest(content)
	sha = sum[len("sha256:"):]
	source := filepath.Join(t.TempDir(), "new.epub")
	require.NoError(t, os.WriteFile(source, content, 0o600))
	require.NoError(t, h.dir.Keep(source, sha))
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
// on the Library file directory as the push handler does.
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

func TestAnImportedNewFileBecomesCurrentAndTheSupersededFileIsDeleted(t *testing.T) {
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	first, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	firstRevision := first.Acquired.Source.ContentRevisionID

	_, newSHA := h.pushNewFile(t)
	require.Equal(t, map[string]string{"current": h.digest, "pending": newSHA}, h.libraryFileRows(t), "the current file keeps serving until the import succeeds")
	require.True(t, h.dir.Has(h.digest))
	require.NoError(t, h.work(worker))

	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.Acquired)
	assert.NotEqual(t, firstRevision, detail.Acquired.Source.ContentRevisionID, "the new bytes are a new content revision")
	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t))
	var currentRevision string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT content_revision_id::text FROM library_files WHERE owner_id = $1 AND book_id = $2`, h.owner.ID, h.bookID).Scan(&currentRevision))
	assert.Equal(t, detail.Acquired.Source.ContentRevisionID, currentRevision, "the new file is current for the new revision")
	assert.True(t, h.dir.Has(newSHA))
	assert.False(t, h.dir.Has(h.digest), "the superseded file is gone from the volume")
	var oldDigest *string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT document_digest FROM source_content_revisions WHERE owner_id = $1 AND revision_id = $2`, h.owner.ID, firstRevision).Scan(&oldDigest))
	require.NotNil(t, oldDigest)
	assert.Equal(t, download.PartialMD5Of(h.epub), *oldDigest, "the superseded revision keeps its Document digest")
}

func TestASupersededFileAnotherLearnerStillReferencesStaysOnTheVolume(t *testing.T) {
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	other, err := h.store.CreateUser(ctx, "library-sharer", false)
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

	assert.True(t, h.dir.Has(h.digest), "another learner's Book still names the file")
}

func TestAFailedImportKeepsThePreviousFileCurrentAndThePendingFileForRetry(t *testing.T) {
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
	assert.True(t, h.dir.Has(h.digest))
	assert.True(t, h.dir.Has(newSHA))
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
	h := newLibraryHarness(t, true)
	worker := h.worker()
	require.NoError(t, h.work(worker))
	content, newSHA := h.pushNewFile(t)
	require.NoError(t, h.dir.RemoveUnreferenced(context.Background(), newSHA, func(context.Context, string) (bool, error) { return false, nil }))

	require.ErrorIs(t, h.work(worker), ErrLibraryFileMissing)
	detail, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.EPUBAcquisition)
	assert.Equal(t, domain.BookPreparationStageFetch, detail.EPUBAcquisition.Stage)
	assert.Equal(t, domain.BookPreparationCodeLibraryFileMissing, detail.EPUBAcquisition.Code)
	assert.Equal(t, map[string]string{"current": h.digest, "pending": newSHA}, h.libraryFileRows(t))

	source := filepath.Join(t.TempDir(), "restored.epub")
	require.NoError(t, os.WriteFile(source, content, 0o600))
	require.NoError(t, h.dir.Keep(source, newSHA))
	require.NoError(t, h.work(worker))
	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t))
}

func TestAReadBookWithAPendingLibraryFileIsPreparedFromIt(t *testing.T) {
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	require.NoError(t, h.store.MarkBookPreviouslyRead(ctx, h.owner.ID, h.bookID))
	_, newSHA := h.pushNewFile(t)
	calls := h.analysis.calls

	require.NoError(t, h.work(worker))

	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t), "the new file is current")
	assert.False(t, h.dir.Has(h.digest))
	detail, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	assert.False(t, detail.HasPendingLibraryFile)
	assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket(), "the Book stays Read")
	assert.Equal(t, calls+1, h.analysis.calls, "the new file is analysed, so the Read Book's Corpus is what was read")
	assert.Equal(t, calls+1, h.analysis.unguarded, "a pushed file's analysis does not wait for To Read intent")
	assert.Equal(t, detail.Acquired.Source.ID, h.analysis.sourceID)
}

func TestACurrentReadingBookWithANewPendingFileIsPreparedAndStaysCurrentReading(t *testing.T) {
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	require.NoError(t, h.work(worker))
	_, err := h.store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, h.owner.ID, h.bookID)
	require.NoError(t, err)
	_, newSHA := h.pushNewFile(t)
	calls := h.analysis.calls

	require.NoError(t, h.work(worker))

	assert.Equal(t, map[string]string{"current": newSHA}, h.libraryFileRows(t))
	goal, err := h.store.GetCurrentReading(ctx, h.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, h.bookID, goal.BookID, "the Book stays the Current reading")
	assert.Equal(t, calls+1, h.analysis.calls, "the new content revision is analysed")
	assert.Equal(t, calls+1, h.analysis.unguarded)
}

func TestAPushedToReadBookIsAnalysedAfterItsFileIsImported(t *testing.T) {
	h := newLibraryHarness(t, true)

	require.NoError(t, h.work(h.worker()))

	assert.Equal(t, 1, h.analysis.unguarded, "a pushed file's analysis is submitted like the Read and Current reading Books'")
}

func TestASecondPushDuringAnImportIsImportedNextWithoutAFailure(t *testing.T) {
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
			require.NoError(t, h.dir.RemoveUnreferenced(ctx, h.digest, h.store.LibraryFileReferenced))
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

func TestABookRemovedFromReadingWithAPendingLibraryFileIsNotPrepared(t *testing.T) {
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	require.NoError(t, h.store.RemoveBookFromMyBooks(ctx, h.owner.ID, h.bookID))

	require.NoError(t, h.work(h.worker()))

	assert.Equal(t, map[string]string{"pending": h.digest}, h.libraryFileRows(t))
}

func TestPushingABookWithAnEntryFailureClearsItAndPreparesIt(t *testing.T) {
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

// preparationCounts reports the content revisions, snapshots, units and analysis
// runs the Book's source holds, so a test can prove a join created none.
func (h *libraryHarness) preparationCounts(t *testing.T) (revisions, snapshots, units, runs int) {
	t.Helper()
	var sourceID string
	require.NoError(t, h.store.Pool().QueryRow(context.Background(),
		`SELECT id::text FROM source_materials WHERE owner_id=$1 AND book_id=$2`, h.owner.ID, h.bookID).Scan(&sourceID))
	require.NoError(t, h.store.Pool().QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM source_content_revisions WHERE owner_id=$1 AND source_material_id=$2),
		       (SELECT count(*) FROM source_material_unit_snapshots WHERE owner_id=$1 AND source_material_id=$2),
		       (SELECT count(*) FROM source_material_units WHERE owner_id=$1 AND source_material_id=$2),
		       (SELECT count(*) FROM analysis_runs WHERE owner_id=$1 AND source_material_id=$2)`,
		h.owner.ID, sourceID).Scan(&revisions, &snapshots, &units, &runs))
	return revisions, snapshots, units, runs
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
	service := &Service{pool: h.store.Pool()}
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
	h := newLibraryHarness(t, true)
	ctx := context.Background()
	worker := h.worker()
	before := h.prepareAndPublish(t)
	revisionID, runID := before.Acquired.Source.ContentRevisionID, before.Acquired.AnalysisRunID
	revisions, snapshots, units, runs := h.preparationCounts(t)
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
	_, err = h.store.StartCurrentReading(ctx, h.owner.ID, "de", h.bookID)
	require.NoError(t, err)

	variant := h.metadataOnlyVariant(t)
	variantSHA := h.pushFile(t, variant)
	jobID := h.recordAcquisitionJob(t)
	require.NoError(t, h.work(worker))
	h.completeAcquisitionJob(t, jobID)

	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)
	assert.Equal(t, revisionID, after.Acquired.Source.ContentRevisionID, "the Book keeps its content revision")
	assert.Equal(t, before.Acquired.Source.ContentSnapshotID, after.Acquired.Source.ContentSnapshotID, "the snapshot stays current")
	assert.Equal(t, runID, after.Acquired.AnalysisRunID, "the published analysis stays")
	assert.Equal(t, 1, h.analysis.calls, "no analysis is submitted for a joined file")
	assert.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t), "the pushed file becomes current")
	assert.False(t, h.dir.Has(h.digest), "the replaced file's bytes are deleted")
	assert.Equal(t, []int{revisions, snapshots, units, runs}, func() []int {
		a, b, c, d := h.preparationCounts(t)
		return []int{a, b, c, d}
	}(), "no revision, snapshot, unit or analysis run is created")

	digests := h.revisionDocumentDigests(t, revisionID)
	assert.ElementsMatch(t, []string{download.PartialMD5Of(h.epub), download.PartialMD5Of(variant)}, digests,
		"the revision accepts the joined file's Document digest as well as its own")
	var origin string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `
		SELECT origin FROM source_content_revision_document_digests
		 WHERE owner_id=$1 AND revision_id=$2 AND document_digest=$3`,
		h.owner.ID, revisionID, download.PartialMD5Of(variant)).Scan(&origin))
	assert.Equal(t, string(domain.DocumentDigestOriginLibraryFile), origin)
	var legacy string
	require.NoError(t, h.store.Pool().QueryRow(ctx,
		`SELECT document_digest FROM source_content_revisions WHERE owner_id=$1 AND revision_id=$2`,
		h.owner.ID, revisionID).Scan(&legacy))
	assert.Equal(t, download.PartialMD5Of(h.epub), legacy, "the single Document digest column is untouched")

	device, err := h.store.CreateDevice(ctx, h.owner.ID, "Palma", "palma-join", "hash")
	require.NoError(t, err)
	_, err = h.store.Pool().Exec(ctx, `
		INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, progress)
		VALUES ($1, $2, 'progress_sync', 0.2, now(), $3, $4, '/body/DocFragment[2]/body/p[1]/text().0')`,
		h.owner.ID, h.bookID, device.ID, download.PartialMD5Of(variant))
	require.NoError(t, err)
	require.NoError(t, persistence.ResolveBookPositionAnchors(ctx, h.store.Pool(), h.owner.ID, h.bookID, time.Now(), epub.PlacePosition))
	var anchored int
	require.NoError(t, h.store.Pool().QueryRow(ctx,
		`SELECT count(*) FROM reading_position_anchors anchor
		   JOIN reading_position_reports report ON report.id = anchor.report_id
		  WHERE report.owner_id = $1 AND report.book_id = $2`, h.owner.ID, h.bookID).Scan(&anchored))
	assert.Equal(t, 1, anchored, "the Calibre copy's Document digest anchors progress after joining")

	assert.Equal(t, offerBefore, h.structureOffer(t, before.Acquired.Source.ID), "a pending structure update offer is unaffected")
	reading, err := h.store.GetCurrentReading(ctx, h.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, h.bookID, reading.BookID, "the Book stays the Current reading")
	assert.Equal(t, domain.BookDispositionToRead, after.Disposition, "the Book's place in Reading is untouched")

	rows, err := h.store.ListBookPreparationJobs(ctx, h.owner.ID)
	require.NoError(t, err)
	var joined *domain.BookPreparationJob
	for i := range rows {
		if rows[i].Kind == domain.BookPreparationKindEPUBAcquisition && rows[i].JobID == jobID {
			joined = &rows[i]
		}
	}
	require.NotNil(t, joined, "the preparation row is listed")
	assert.True(t, joined.TextUnchanged, "the preparation's result says its text was unchanged")
}

func TestACoverOnlyLibraryFileJoinsThePublishedRevision(t *testing.T) {
	h := newLibraryHarnessFrom(t, true, filepath.Join("..", "epub", "testfixtures", "illustrated"))
	worker := h.worker()
	before := h.prepareAndPublish(t)
	revisions, snapshots, units, runs := h.preparationCounts(t)

	variant := testutil.MutateEPUB(t, h.epub, func(files map[string][]byte) {
		files["OPS/images/cover.jpg"] = []byte("a cover Calibre rewrote")
	})
	variantSHA := h.pushFile(t, variant)
	require.NoError(t, h.work(worker))

	after, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)
	assert.Equal(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID, "the Book keeps its content revision")
	assert.Equal(t, 1, h.analysis.calls)
	assert.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
	assert.Contains(t, h.revisionDocumentDigests(t, before.Acquired.Source.ContentRevisionID), download.PartialMD5Of(variant))
	a, b, c, d := h.preparationCounts(t)
	assert.Equal(t, []int{revisions, snapshots, units, runs}, []int{a, b, c, d}, "nothing is created")
}

func TestAChangedTextLibraryFileIsPreparedAsToday(t *testing.T) {
	h := newLibraryHarness(t, true)
	worker := h.worker()
	before := h.prepareAndPublish(t)

	variant := testutil.MutateEPUB(t, h.epub, func(files map[string][]byte) {
		testutil.ReplaceOnce(t, files, "OPS/Text/chapter-two.xhtml", "Haupttext zwei", "Haupttext drei")
	})
	variantSHA := h.pushFile(t, variant)
	require.NoError(t, h.work(worker))

	after, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)
	assert.NotEqual(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID, "changed text is a new content revision")
	assert.Equal(t, 2, h.analysis.calls, "changed text is analysed")
	assert.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
}

func TestAReformattedLibraryFileWithTheSameTextIsPreparedAsToday(t *testing.T) {
	h := newLibraryHarness(t, true)
	worker := h.worker()
	before := h.prepareAndPublish(t)

	variant := testutil.MutateEPUB(t, h.epub, func(files map[string][]byte) {
		testutil.ReplaceOnce(t, files, "OPS/Text/chapter-one.xhtml",
			"<p>Dies ist Haupttext eins.</p>",
			`<p class="polished">Dies ist Haupttext eins.</p>`)
	})
	variantSHA := h.pushFile(t, variant)
	require.NoError(t, h.work(worker))

	after, err := h.store.GetBookDetail(context.Background(), h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)
	assert.NotEqual(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID,
		"reformatted markup is a new content revision even when the text is the same")
	assert.Equal(t, 2, h.analysis.calls)
	assert.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
}

func TestAPushedFileForAnUnpublishedBookIsPreparedAsToday(t *testing.T) {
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
	assert.NotEqual(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID, "a Book with no published analysis compares nothing")
	assert.Equal(t, 2, h.analysis.calls)
	assert.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
}

func TestAFilePushedWhileANewerRunIsNotCompletedIsPreparedAsToday(t *testing.T) {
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
			assert.NotEqual(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID, "a newer run that is not completed is prepared as today")
			assert.Equal(t, 2, h.analysis.calls)
			assert.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
		})
	}
}

func TestAnUnchangedFileJoinsWhenTheSnapshotPredatesTheExtractionContract(t *testing.T) {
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
	require.NoError(t, h.store.SetBookDisposition(ctx, h.owner.ID, h.bookID, domain.BookDispositionToRead))
	publishCurrentAnalysis(t, ctx, h.store, h.owner.ID, h.bookID, source.ID)
	before, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.Equal(t, source.ID, before.Acquired.Source.ID)

	variantSHA := h.pushFile(t, h.metadataOnlyVariant(t))
	require.NoError(t, h.work(h.worker()))

	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	require.NotNil(t, after.Acquired)
	assert.Equal(t, source.ContentRevisionID, after.Acquired.Source.ContentRevisionID, "the older snapshot's contract does not make the file changed")
	assert.Zero(t, h.analysis.calls, "no analysis is submitted")
	assert.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
}

func TestRetryAfterAFailedJoinCompletesTheJoin(t *testing.T) {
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
	assert.Equal(t, before.Acquired.Source.ContentRevisionID, detail.Acquired.Source.ContentRevisionID, "the revision is unchanged")
	assert.Equal(t, 1, h.analysis.calls, "a failed join submits no analysis")
	assert.Equal(t, map[string]string{"current": h.digest, "pending": variantSHA}, h.libraryFileRows(t))

	files.fail = false
	require.NoError(t, h.work(worker), "Retry completes the join")

	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	assert.Equal(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
	assert.Equal(t, 1, h.analysis.calls, "Retry submits no analysis")
	assert.Nil(t, after.EPUBAcquisition, "the failure is cleared")
	assert.Equal(t, map[string]string{"current": variantSHA}, h.libraryFileRows(t))
}

func TestPushingTheSameJoinedFileAgainChangesNothing(t *testing.T) {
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
	assert.Equal(t, domain.CalibrePushUnchanged, result.Outcome, "a repeat push of the file it already holds is unchanged")
	_, err = h.store.GetPendingLibraryFile(ctx, h.owner.ID, h.bookID)
	require.ErrorIs(t, err, domain.ErrNotFound, "nothing is left for preparation")
	after, err := h.store.GetBookDetail(ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	assert.Equal(t, before.Acquired.Source.ContentRevisionID, after.Acquired.Source.ContentRevisionID)
	assert.Equal(t, joined.Acquired.AnalysisRunID, after.Acquired.AnalysisRunID)
	assert.Equal(t, 1, h.analysis.calls)
}
