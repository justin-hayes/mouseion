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
	return &libraryHarness{store: store, owner: owner, bookID: pushed.BookID, fileID: pending.ID, epub: content, digest: sha, dir: dir, analysis: &acquisitionAnalysis{}}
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

func (f *failingCompletion) CompleteLibraryFile(ctx context.Context, owner, fileID, revisionID string) error {
	if f.fail {
		return errors.New("completion refused")
	}
	return f.LibraryFiles.CompleteLibraryFile(ctx, owner, fileID, revisionID)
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
