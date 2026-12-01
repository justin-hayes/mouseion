//go:build integration

package analysis

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/justin-hayes/mouseion/internal/cataloguesync"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/opds"
	"github.com/justin-hayes/mouseion/internal/persistence"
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
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "library store", store.Close)
	owner, err := store.CreateUser(ctx, "library-worker", false)
	require.NoError(t, err)
	library, err := store.CreateCalibreLibrary(ctx, owner.ID, "Shelf", "shelf-k3f9", "keyhash")
	require.NoError(t, err)

	content := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text"))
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
	notOPDS := errors.New("a Library file Book must never reach OPDS")
	worker := &EPUBAcquisitionWorker{
		Store: h.store, Analysis: h.analysis,
		FindTarget: func(context.Context, string, string) (cataloguesync.AcquisitionTarget, error) {
			return cataloguesync.AcquisitionTarget{}, notOPDS
		},
		Acquire: func(context.Context, string, string, string, string, opds.Entry) (epub.ImportResult, error) {
			return epub.ImportResult{}, notOPDS
		},
	}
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

// pushNewFile pushes the next bytes of the harness's Calibre book, keeping them
// on the Library file directory as the push handler does.
func (h *libraryHarness) pushNewFile(t *testing.T) (content []byte, sha string) {
	t.Helper()
	content = testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-reimport"))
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
