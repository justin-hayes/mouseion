package analysis

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/jobstop"
	"github.com/justin-hayes/mouseion/internal/sourcecheck"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

const (
	// EPUBAcquisitionQueue is the durable queue one Catalog Book's EPUB
	// acquisition runs on. It is separate from analysis so a download never
	// waits behind an analysis and a retried analysis never downloads again.
	EPUBAcquisitionQueue = "epub_acquisition"

	// epubAcquisitionTimeout bounds one download and import.
	epubAcquisitionTimeout = 10 * time.Minute
)

// EPUBAcquisitionArgs names one Book to acquire. River uniqueness is scoped to
// the live states, so a second Add or Retry while acquisition is queued or
// running inserts nothing, while a settled failure can be retried as a new job.
type EPUBAcquisitionArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	BookID  string `json:"book_id" river:"unique"`
}

// Kind implements river.JobArgs.
func (EPUBAcquisitionArgs) Kind() string { return EPUBAcquisitionQueue }

// EPUBAcquisitionHandle reports the one live job a submission found or inserted.
type EPUBAcquisitionHandle struct {
	JobID int64
}

// jobInserter is the River enqueue seam the acquisition submission uses.
type jobInserter interface {
	Insert(context.Context, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// SubmitEPUBAcquisition enqueues one acquisition job for a Book. A live job for
// the same owner and Book is returned as the submission's handle rather than
// duplicated.
func (s *Service) SubmitEPUBAcquisition(ctx context.Context, owner, bookID string) (result EPUBAcquisitionHandle, err error) {
	if s == nil || s.acquisitionInserter == nil {
		return result, errors.New("analysis: EPUB acquisition service is not configured")
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(bookID) == "" {
		return result, errors.New("analysis: EPUB acquisition owner and Book are required")
	}
	inserted, err := s.acquisitionInserter.Insert(ctx, EPUBAcquisitionArgs{OwnerID: owner, BookID: bookID}, &river.InsertOpts{
		Queue:       EPUBAcquisitionQueue,
		MaxAttempts: 1,
		UniqueOpts: river.UniqueOpts{
			ByArgs:  true,
			ByQueue: true,
			ByState: liveJobStates,
		},
	})
	if err != nil {
		return result, fmt.Errorf("enqueue EPUB acquisition: %w", err)
	}
	if inserted == nil || inserted.Job == nil {
		return result, errors.New("enqueue EPUB acquisition: River returned no job")
	}
	return EPUBAcquisitionHandle{JobID: inserted.Job.ID}, nil
}

// EPUBAcquisitionStore is the persistence the acquisition worker needs.
// *persistence.PostgresStore implements it.
type EPUBAcquisitionStore interface {
	GetBookDetail(context.Context, string, string) (domain.MyBook, error)
	GetCurrentReading(context.Context, string, string) (domain.CurrentReading, error)
	// GetSourceContentRevisionContent returns one content revision's stored
	// Retained EPUB bytes, which a pushed file is compared against.
	GetSourceContentRevisionContent(ctx context.Context, owner, revisionID string) ([]byte, error)
	// RecordEPUBAcquisitionOutput records the job's result on its River job, so
	// /jobs attributes it to the job that produced it.
	RecordEPUBAcquisitionOutput(ctx context.Context, jobID int64, output domain.EPUBAcquisitionOutput) error
	RecordEPUBAcquisitionFailure(context.Context, domain.EPUBAcquisitionFailureRecord) error
	ClearEPUBAcquisitionFailure(context.Context, string, string) error
}

// LibraryFiles is the persistence a Book with a pushed Library file needs;
// *persistence.PostgresStore implements it.
type LibraryFiles interface {
	// GetPendingLibraryFile returns the Book's pending file, or
	// domain.ErrNotFound when it has none.
	GetPendingLibraryFile(ctx context.Context, owner, bookID string) (domain.LibraryFile, error)
	// CompleteLibraryFile makes the imported file current, recording the content
	// revision imported from it, even when a newer push replaced its pending row
	// meanwhile. It returns the SHA-256 of the current file it replaced, or ""
	// when there was none.
	CompleteLibraryFile(ctx context.Context, owner, bookID string, file domain.LibraryFile, revisionID string) (superseded string, err error)
	// JoinUnchangedLibraryFile makes an unchanged file current on revisionID
	// and adds its Document digest to that revision's set, when the Book is
	// still settled on the revision. It reports false, changing nothing, when a
	// run was queued, started, failed or cancelled meanwhile. It returns the
	// SHA-256 of the current file it replaced, or "" when there was none.
	JoinUnchangedLibraryFile(ctx context.Context, owner, bookID, sourceID, revisionID string, file domain.LibraryFile) (joined bool, superseded string, err error)
}

// ErrNoLibraryFile reports a Book that was never pushed from Calibre: it has
// no pending Library file, so there is nothing to prepare it from. The learner
// fixes it by pushing the Book from Calibre.
var ErrNoLibraryFile = errors.New("analysis: Book has no pushed Library file")

// ErrLibraryFileMissing reports a Library file the server no longer holds on
// its volume.
var ErrLibraryFileMissing = errors.New("analysis: Library file is missing from the Library file directory")

// LibraryFileImporter prepares a Book from a local EPUB file: the Retained EPUB
// derivation and the import every acquisition shares.
type LibraryFileImporter func(ctx context.Context, owner, language, bookID string, file epub.LocalFile) (epub.ImportResult, error)

// LibraryFileAcquisition lets the worker prepare a Book from the Library file a
// push kept. A Book with no pending Library file has nothing to prepare from.
type LibraryFileAcquisition struct {
	Files LibraryFiles
	// Path returns where the Library file with a SHA-256 is kept.
	Path   func(sha256 string) (string, error)
	Import LibraryFileImporter
	// Discard deletes a superseded file's bytes unless a Library file row, of
	// any owner, still references them.
	Discard func(ctx context.Context, sha256 string) error
}

// EPUBAcquisitionSubmission submits the existing analysis job after an EPUB is
// acquired. A pushed Library file is analysed whatever the Book's disposition.
type EPUBAcquisitionSubmission interface {
	SubmitAnalysis(context.Context, string, string) (Handle, error)
}

// EPUBAcquisitionWorker prepares one Book from its pushed Library file and then
// submits the existing analysis job unchanged. A failed acquisition records the Book
// preparation failure and leaves the Book To Read; the learner retries from
// My Books.
type EPUBAcquisitionWorker struct {
	river.WorkerDefaults[EPUBAcquisitionArgs]

	Store    EPUBAcquisitionStore
	Analysis EPUBAcquisitionSubmission
	// Library is required, attached with WithLibraryFiles.
	Library *LibraryFileAcquisition
}

// WithLibraryFiles lets the worker prepare Books with a pending Library file
// from that file.
func (w *EPUBAcquisitionWorker) WithLibraryFiles(library LibraryFileAcquisition) *EPUBAcquisitionWorker {
	w.Library = &library
	return w
}

// Timeout bounds one acquisition job.
func (w *EPUBAcquisitionWorker) Timeout(*river.Job[EPUBAcquisitionArgs]) time.Duration {
	return epubAcquisitionTimeout
}

// Work implements river.Worker.
func (w *EPUBAcquisitionWorker) Work(ctx context.Context, job *river.Job[EPUBAcquisitionArgs]) error {
	if err := w.validate(); err != nil {
		return err
	}
	owner, bookID := job.Args.OwnerID, job.Args.BookID
	skip, err := w.skip(ctx, owner, bookID)
	if err != nil || skip {
		return err
	}
	return w.acquireAndSubmit(ctx, owner, bookID, job.ID)
}

// validate rejects a worker whose collaborators were not attached. A missing
// seam is a wiring mistake, not a Book failure.
func (w *EPUBAcquisitionWorker) validate() error {
	switch {
	case w == nil || w.Store == nil:
		return errors.New("analysis: EPUB acquisition store is required")
	case w.Library == nil:
		return errors.New("analysis: EPUB acquisition Library file seam is required")
	case w.Analysis == nil:
		return errors.New("analysis: EPUB acquisition analysis submission is required")
	}
	return nil
}

// skip re-checks the learner's intent at work time. A Book removed from My
// Books, no longer To Read, or already current is not downloaded and records no
// failure. A Book with a pushed Library file waiting is prepared whatever its
// disposition, the Current reading and a Read Book included: the learner
// already reads it, and the new file is what they now read.
func (w *EPUBAcquisitionWorker) skip(ctx context.Context, owner, bookID string) (bool, error) {
	book, err := w.Store.GetBookDetail(ctx, owner, bookID)
	if errors.Is(err, domain.ErrNotFound) {
		logEPUBAcquisitionSkip(owner, bookID, "missing")
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if book.HasPendingLibraryFile {
		return false, nil
	}
	if book.Disposition != domain.BookDispositionToRead {
		logEPUBAcquisitionSkip(owner, bookID, "not-to-read")
		return true, nil
	}
	if book.Book.LanguageTag == "" {
		return false, nil
	}
	current, err := w.Store.GetCurrentReading(ctx, owner, book.Book.LanguageTag)
	if err != nil {
		return false, err
	}
	if current.IsActive() && current.BookID == bookID {
		logEPUBAcquisitionSkip(owner, bookID, "current")
		return true, nil
	}
	return false, nil
}

// acquireAndSubmit prepares the Book from its pending Library file. A Book with
// none was never pushed from Calibre: the entry-stage failure is recorded with
// no network request, and the learner pushes the Book.
func (w *EPUBAcquisitionWorker) acquireAndSubmit(ctx context.Context, owner, bookID string, jobID int64) error {
	file, err := w.Library.Files.GetPendingLibraryFile(ctx, owner, bookID)
	switch {
	case err == nil:
		return w.acquireFromLibraryFile(ctx, owner, bookID, jobID, file)
	case errors.Is(err, domain.ErrNotFound):
		w.recordFailure(ctx, owner, bookID, ErrNoLibraryFile)
		return ErrNoLibraryFile
	default:
		logAcquisitionStepFailure(owner, bookID, "library file lookup", err)
		return err
	}
}

// acquireFromLibraryFile prepares the Book from its pending Library file on
// disk. On success the file becomes current, recording the content revision it
// belongs to. A newer file pushed during the preparation is prepared next in
// the same job, so the learner never has to retry it. A file that was unchanged
// joins the published analysis's revision instead, so nothing is analysed. The
// newest revision is then analysed, whatever the Book's disposition: a Book sent
// as read joins the Corpus, and the Current reading stays in place.
func (w *EPUBAcquisitionWorker) acquireFromLibraryFile(ctx context.Context, owner, bookID string, jobID int64, file domain.LibraryFile) error {
	imported, joined := false, false
	for {
		prepared, err := w.prepareLibraryFile(ctx, owner, bookID, file)
		if err != nil {
			return err
		}
		imported = imported || prepared == libraryFileImported
		joined = joined || prepared == libraryFileJoined
		next, err := w.Library.Files.GetPendingLibraryFile(ctx, owner, bookID)
		if errors.Is(err, domain.ErrNotFound) {
			break
		}
		if err != nil {
			logAcquisitionStepFailure(owner, bookID, "library file lookup", err)
			return err
		}
		file = next
	}
	w.clearFailure(ctx, owner, bookID)
	if joined && !imported {
		// Record the result on the job so /jobs attributes it to the job that
		// joined, not to a later job that leaves the same file current. A
		// failure to record it never fails the preparation.
		if err := w.Store.RecordEPUBAcquisitionOutput(ctx, jobID, domain.EPUBAcquisitionOutput{TextUnchanged: true}); err != nil {
			logAcquisitionStepFailure(owner, bookID, "library file result", err)
		}
	}
	if !imported {
		logEPUBAcquisitionComplete(owner, bookID)
		return nil
	}
	return w.submitAnalysis(ctx, owner, bookID)
}

// libraryFilePreparation is what preparing one Library file did.
type libraryFilePreparation int

const (
	// libraryFileJoined kept the Book's current content revision and published
	// analysis, making the file current on that revision (ADR 0149).
	libraryFileJoined libraryFilePreparation = iota
	// libraryFileImported created a new content revision and made it current.
	libraryFileImported
)

// prepareLibraryFile prepares one Library file: it joins the Book's current
// content revision when the file is unchanged, and otherwise imports it and
// makes it the Book's current file, deleting the bytes of the file it replaced.
func (w *EPUBAcquisitionWorker) prepareLibraryFile(ctx context.Context, owner, bookID string, file domain.LibraryFile) (libraryFilePreparation, error) {
	book, err := w.Store.GetBookDetail(ctx, owner, bookID)
	if err != nil {
		logAcquisitionStepFailure(owner, bookID, "reload", err)
		return 0, err
	}
	path, err := w.Library.Path(file.SHA256)
	if err != nil {
		w.recordFailure(ctx, owner, bookID, err)
		return 0, err
	}
	if _, statErr := os.Stat(path); errors.Is(statErr, fs.ErrNotExist) {
		w.recordFailure(ctx, owner, bookID, ErrLibraryFileMissing)
		return 0, ErrLibraryFileMissing
	}
	joined, err := w.joinUnchangedLibraryFile(ctx, owner, bookID, book, file, path)
	if err != nil {
		return 0, err
	}
	if joined {
		return libraryFileJoined, nil
	}
	local := epub.LocalFile{Path: path, Size: file.Size, Digest: "sha256:" + file.SHA256, DocumentDigest: file.DocumentDigest, DocumentDigestOrigin: domain.DocumentDigestOriginLibraryFile}
	if _, err := w.Library.Import(ctx, owner, book.Book.LanguageTag, bookID, local); err != nil {
		w.recordFailure(ctx, owner, bookID, err)
		return 0, err
	}
	imported, err := w.Store.GetBookDetail(ctx, owner, bookID)
	if err != nil {
		logAcquisitionStepFailure(owner, bookID, "reload", err)
		return 0, err
	}
	if imported.Acquired == nil || imported.Acquired.Source.ContentRevisionID == "" {
		err = errors.New("analysis: Library file import produced no current content revision")
		logAcquisitionStepFailure(owner, bookID, "reload", err)
		return 0, err
	}
	if _, err := w.finishLibraryFile(ctx, owner, bookID, func() (bool, string, error) {
		superseded, completeErr := w.Library.Files.CompleteLibraryFile(ctx, owner, bookID, file, imported.Acquired.Source.ContentRevisionID)
		return true, superseded, completeErr
	}); err != nil {
		return 0, err
	}
	return libraryFileImported, nil
}

// joinUnchangedLibraryFile compares the pending Library file with the Book's
// current content revision before anything is written and, when the file is
// unchanged, makes it the Book's current Library file of that same revision
// (ADR 0149). It reports whether the file joined. Only a settled Book is
// compared: one whose published analysis matches its current content revision,
// with no newer run queued, running, failed or cancelled. A comparison that
// cannot run leaves the file to be prepared as today, and a join whose
// transaction finds the Book no longer settled does the same.
func (w *EPUBAcquisitionWorker) joinUnchangedLibraryFile(ctx context.Context, owner, bookID string, book domain.MyBook, file domain.LibraryFile, path string) (bool, error) {
	if book.Acquired == nil || !book.Acquired.Signals.SettledForUnchangedLibraryFile() {
		return false, nil
	}
	pending, err := os.ReadFile(path) //nolint:gosec // the Library file directory's own path.
	if err != nil {
		logAcquisitionStepFailure(owner, bookID, "unchanged Library file read", err)
		return false, nil
	}
	revisionID := book.Acquired.Source.ContentRevisionID
	retained, err := w.Store.GetSourceContentRevisionContent(ctx, owner, revisionID)
	if err != nil {
		logAcquisitionStepFailure(owner, bookID, "current content revision read", err)
		return false, nil
	}
	if !sourcecheck.IsUnchangedLibraryFile(pending, retained) {
		return false, nil
	}
	joined, err := w.finishLibraryFile(ctx, owner, bookID, func() (bool, string, error) {
		return w.Library.Files.JoinUnchangedLibraryFile(ctx, owner, bookID, book.Acquired.Source.ID, revisionID, file)
	})
	if err != nil {
		return false, err
	}
	return joined, nil
}

// finishLibraryFile runs complete, which makes the prepared file current, and
// discards the file it replaced. A persistence failure is recorded as a
// retryable import failure. It reports whether the file became current: a join
// reports false when its transaction found the Book no longer settled.
func (w *EPUBAcquisitionWorker) finishLibraryFile(ctx context.Context, owner, bookID string, complete func() (bool, string, error)) (bool, error) {
	completed, superseded, err := complete()
	if err != nil {
		// The Book has a source but its file is still pending: fail the job so
		// the learner sees a retryable import failure.
		logAcquisitionStepFailure(owner, bookID, "library file completion", err)
		err = epub.ImportError{Err: err}
		w.recordFailure(ctx, owner, bookID, err)
		return false, err
	}
	if !completed {
		return false, nil
	}
	w.discardSuperseded(ctx, owner, bookID, superseded)
	return true, nil
}

// discardSuperseded deletes the file the new current file replaced from the
// volume. Its content revision keeps its Document digest. A failure is logged,
// never the acquisition's: the leftover file is only unreferenced bytes.
func (w *EPUBAcquisitionWorker) discardSuperseded(ctx context.Context, owner, bookID, sha256 string) {
	if sha256 == "" || w.Library.Discard == nil {
		return
	}
	if err := w.Library.Discard(context.WithoutCancel(ctx), sha256); err != nil {
		logAcquisitionStepFailure(owner, bookID, "superseded Library file removal", err)
	}
}

// submitAnalysis submits the existing analysis job against the source the
// import just made current.
func (w *EPUBAcquisitionWorker) submitAnalysis(ctx context.Context, owner, bookID string) error {
	reloaded, err := w.Store.GetBookDetail(ctx, owner, bookID)
	if err != nil {
		logAcquisitionStepFailure(owner, bookID, "reload", err)
		return err
	}
	if reloaded.Acquired == nil {
		err = errors.New("analysis: EPUB acquisition produced no current source")
		logAcquisitionStepFailure(owner, bookID, "reload", err)
		return err
	}
	if _, err = w.Analysis.SubmitAnalysis(ctx, owner, reloaded.Acquired.Source.ID); err != nil {
		logAcquisitionStepFailure(owner, bookID, "analysis submission", err)
		return err
	}
	logEPUBAcquisitionComplete(owner, bookID)
	return nil
}

// recordFailure stores the stable stage and code only. It never writes source
// text, an error message, or a Book title.
//
// A job stopped by a server shutdown records nothing: River runs it again.
func (w *EPUBAcquisitionWorker) recordFailure(ctx context.Context, owner, bookID string, err error) {
	if jobstop.CancelledByClientStop(ctx) {
		return
	}
	stage, code := classifyAcquisitionFailure(err)
	record := domain.EPUBAcquisitionFailureRecord{
		OwnerID: owner,
		BookID:  bookID,
		Stage:   stage,
		Code:    code,
	}
	if putErr := w.Store.RecordEPUBAcquisitionFailure(ctx, record); putErr != nil {
		log.Printf("mouseion: record EPUB acquisition failure owner=%s book=%s stage=%s code=%s",
			strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(string(stage)), strconv.Quote(string(code)))
		return
	}
	log.Printf("mouseion: EPUB acquisition failed owner=%s book=%s stage=%s code=%s",
		strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(string(stage)), strconv.Quote(string(code)))
}

// clearFailure deletes a previous failure after a successful acquisition. A
// clearing failure never changes the acquisition outcome.
func (w *EPUBAcquisitionWorker) clearFailure(ctx context.Context, owner, bookID string) {
	if err := w.Store.ClearEPUBAcquisitionFailure(ctx, owner, bookID); err != nil {
		log.Printf("mouseion: clear EPUB acquisition failure owner=%s book=%s: %s",
			strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(err.Error()))
	}
}

// classifyAcquisitionFailure maps one failed import attempt to the stable stage
// and code the domain vocabulary defines.
func classifyAcquisitionFailure(err error) (domain.BookPreparationStage, domain.BookPreparationCode) {
	switch {
	case errors.Is(err, ErrNoLibraryFile):
		return domain.BookPreparationStageEntry, domain.BookPreparationCodeCatalogEntryMissing
	case errors.Is(err, ErrLibraryFileMissing):
		return domain.BookPreparationStageFetch, domain.BookPreparationCodeLibraryFileMissing
	case errors.Is(err, epub.ErrRetainedSizeLimit):
		return domain.BookPreparationStageSource, domain.BookPreparationCodeSourceOversize
	case errors.Is(err, epub.ErrInvalidEPUB):
		return domain.BookPreparationStageSource, domain.BookPreparationCodeSourceFormatUnknown
	default:
		return domain.BookPreparationStageImport, domain.BookPreparationCodeEPUBImportFailed
	}
}

func logEPUBAcquisitionSkip(owner, bookID, reason string) {
	log.Printf("mouseion: EPUB acquisition skipped owner=%s book=%s reason=%s",
		strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(reason))
}

func logEPUBAcquisitionComplete(owner, bookID string) {
	log.Printf("mouseion: EPUB acquisition complete owner=%s book=%s",
		strconv.Quote(owner), strconv.Quote(bookID))
}

// logAcquisitionStepFailure logs a non-durable operational failure. Identifiers
// and the quoted error are enough to diagnose it without source text.
func logAcquisitionStepFailure(owner, bookID, step string, err error) {
	log.Printf("mouseion: EPUB acquisition %s failed owner=%s book=%s: %s",
		step, strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(err.Error()))
}

// AddEPUBAcquisitionWorker registers the acquisition worker on a River worker
// set and returns it so main can attach the analysis seam once the River client
// exists.
func AddEPUBAcquisitionWorker(workers *river.Workers, store EPUBAcquisitionStore) *EPUBAcquisitionWorker {
	worker := &EPUBAcquisitionWorker{Store: store}
	if err := river.AddWorkerSafely(workers, worker); err != nil {
		log.Printf("mouseion: register EPUB acquisition worker: %v", err)
	}
	return worker
}
