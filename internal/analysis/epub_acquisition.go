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

	"github.com/justin-hayes/mouseion/internal/cataloguesync"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/jobstop"
	"github.com/justin-hayes/mouseion/internal/opds"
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
	RecordEPUBAcquisitionFailure(context.Context, domain.EPUBAcquisitionFailureRecord) error
	ClearEPUBAcquisitionFailure(context.Context, string, string) error
}

// EPUBAcquisitionTargetFinder resolves the Catalog index entry a Book's EPUB is
// acquired from.
type EPUBAcquisitionTargetFinder func(context.Context, string, string) (cataloguesync.AcquisitionTarget, error)

// EPUBAcquisitionAcquirer downloads and imports one Catalog entry.
type EPUBAcquisitionAcquirer func(context.Context, string, string, string, string, opds.Entry) (epub.ImportResult, error)

// LibraryFiles is the persistence a Book with a pushed Library file needs;
// *persistence.PostgresStore implements it.
type LibraryFiles interface {
	// GetPendingLibraryFile returns the Book's pending file, or
	// domain.ErrNotFound when it has none.
	GetPendingLibraryFile(ctx context.Context, owner, bookID string) (domain.LibraryFile, error)
	// CompleteLibraryFile makes the imported file current, recording the
	// content revision imported from it, even when a newer push replaced its
	// pending row meanwhile, and returns the SHA-256 of the current file it
	// replaced, or "" when there was none.
	CompleteLibraryFile(ctx context.Context, owner, bookID string, file domain.LibraryFile, revisionID string) (superseded string, err error)
}

// ErrLibraryFileMissing reports a Library file the server no longer holds on
// its volume.
var ErrLibraryFileMissing = errors.New("analysis: Library file is missing from the Library file directory")

// LibraryFileImporter prepares a Book from a local EPUB file: the Retained EPUB
// derivation and the import every acquisition shares.
type LibraryFileImporter func(ctx context.Context, owner, language, bookID string, file epub.LocalFile) (epub.ImportResult, error)

// LibraryFileAcquisition lets the worker prepare a Book from the Library file a
// push kept, never through OPDS. A Book with no pending Library file is
// acquired from its Catalog entry as before.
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
// acquired. A Catalog acquisition follows To Read intent; a pushed Library
// file is analysed whatever the Book's disposition.
type EPUBAcquisitionSubmission interface {
	SubmitToReadBookAnalysis(context.Context, string, string, string) (Handle, error)
	SubmitAnalysis(context.Context, string, string) (Handle, error)
}

// EPUBAcquisitionWorker acquires one Book's Catalog file and then submits the
// existing analysis job unchanged. A failed acquisition records the Book
// preparation failure and leaves the Book To Read; the learner retries from
// My Books.
type EPUBAcquisitionWorker struct {
	river.WorkerDefaults[EPUBAcquisitionArgs]

	Store      EPUBAcquisitionStore
	FindTarget EPUBAcquisitionTargetFinder
	Acquire    EPUBAcquisitionAcquirer
	Analysis   EPUBAcquisitionSubmission
	// Library is optional; without it every Book is acquired through OPDS.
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
	return w.acquireAndSubmit(ctx, owner, bookID)
}

// validate rejects a worker whose collaborators were not attached. A missing
// seam is a wiring mistake, not a Book failure.
func (w *EPUBAcquisitionWorker) validate() error {
	switch {
	case w == nil || w.Store == nil:
		return errors.New("analysis: EPUB acquisition store is required")
	case w.FindTarget == nil || w.Acquire == nil:
		return errors.New("analysis: EPUB acquisition catalogue seam is required")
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
	if book.HasPendingLibraryFile && w.Library != nil {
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

// acquireAndSubmit resolves the indexed target, acquires it, clears the old
// failure, and submits analysis against the reloaded current source.
func (w *EPUBAcquisitionWorker) acquireAndSubmit(ctx context.Context, owner, bookID string) error {
	if w.Library != nil {
		file, err := w.Library.Files.GetPendingLibraryFile(ctx, owner, bookID)
		switch {
		case err == nil:
			return w.acquireFromLibraryFile(ctx, owner, bookID, file)
		case !errors.Is(err, domain.ErrNotFound):
			logAcquisitionStepFailure(owner, bookID, "library file lookup", err)
			return err
		}
	}
	target, err := w.FindTarget(ctx, owner, bookID)
	if err != nil {
		if unresolvedCatalogEntry(err) {
			w.recordFailure(ctx, owner, bookID, target, err)
			return err
		}
		logAcquisitionStepFailure(owner, bookID, "target lookup", err)
		return err
	}
	if _, err := w.Acquire(ctx, owner, target.ConnectionID, target.Language, bookID, target.Entry); err != nil {
		w.recordFailure(ctx, owner, bookID, target, err)
		return err
	}
	w.clearFailure(ctx, owner, bookID)
	return w.submitAnalysis(ctx, owner, bookID, toReadAnalysis)
}

// acquireFromLibraryFile prepares the Book from its pending Library file on
// disk, with no Catalog entry and no download. On success the file becomes
// current, recording the content revision imported from it. A newer file
// pushed during the import is imported next in the same job, so the learner
// never has to retry it. The newest revision is then analysed, whatever the
// Book's disposition: a Book sent as read joins the Corpus, and the Current
// reading stays in place.
func (w *EPUBAcquisitionWorker) acquireFromLibraryFile(ctx context.Context, owner, bookID string, file domain.LibraryFile) error {
	for {
		if err := w.importLibraryFile(ctx, owner, bookID, file); err != nil {
			return err
		}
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
	return w.submitAnalysis(ctx, owner, bookID, pushedFileAnalysis)
}

// importLibraryFile imports one Library file and makes it the Book's current
// file, deleting the bytes of the file it replaced.
func (w *EPUBAcquisitionWorker) importLibraryFile(ctx context.Context, owner, bookID string, file domain.LibraryFile) error {
	book, err := w.Store.GetBookDetail(ctx, owner, bookID)
	if err != nil {
		logAcquisitionStepFailure(owner, bookID, "reload", err)
		return err
	}
	path, err := w.Library.Path(file.SHA256)
	if err != nil {
		w.recordFailure(ctx, owner, bookID, cataloguesync.AcquisitionTarget{}, err)
		return err
	}
	if _, statErr := os.Stat(path); errors.Is(statErr, fs.ErrNotExist) {
		w.recordFailure(ctx, owner, bookID, cataloguesync.AcquisitionTarget{}, ErrLibraryFileMissing)
		return ErrLibraryFileMissing
	}
	local := epub.LocalFile{Path: path, Size: file.Size, Digest: "sha256:" + file.SHA256, DocumentDigest: file.DocumentDigest, DocumentDigestOrigin: domain.DocumentDigestOriginLibraryFile}
	if _, err := w.Library.Import(ctx, owner, book.Book.LanguageTag, bookID, local); err != nil {
		w.recordFailure(ctx, owner, bookID, cataloguesync.AcquisitionTarget{}, err)
		return err
	}
	imported, err := w.Store.GetBookDetail(ctx, owner, bookID)
	if err != nil {
		logAcquisitionStepFailure(owner, bookID, "reload", err)
		return err
	}
	if imported.Acquired == nil || imported.Acquired.Source.ContentRevisionID == "" {
		err = errors.New("analysis: Library file import produced no current content revision")
		logAcquisitionStepFailure(owner, bookID, "reload", err)
		return err
	}
	superseded, err := w.Library.Files.CompleteLibraryFile(ctx, owner, bookID, file, imported.Acquired.Source.ContentRevisionID)
	if err != nil {
		// The Book has a source but its file is still pending: fail the job so
		// the learner sees a retryable import failure.
		logAcquisitionStepFailure(owner, bookID, "library file completion", err)
		err = epub.ImportError{Err: err}
		w.recordFailure(ctx, owner, bookID, cataloguesync.AcquisitionTarget{}, err)
		return err
	}
	w.discardSuperseded(ctx, owner, bookID, superseded)
	return nil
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

// analysisAdmission says which intent an analysis submission waits for.
type analysisAdmission int

const (
	// toReadAnalysis follows To Read intent, as a Catalog acquisition does.
	toReadAnalysis analysisAdmission = iota
	// pushedFileAnalysis analyses a pushed Library file whatever the Book's
	// disposition, leaving the Current reading in place.
	pushedFileAnalysis
)

// submitAnalysis submits the existing analysis job against the source the
// import just made current.
func (w *EPUBAcquisitionWorker) submitAnalysis(ctx context.Context, owner, bookID string, admission analysisAdmission) error {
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
	if admission == pushedFileAnalysis {
		_, err = w.Analysis.SubmitAnalysis(ctx, owner, reloaded.Acquired.Source.ID)
	} else {
		_, err = w.Analysis.SubmitToReadBookAnalysis(ctx, owner, bookID, reloaded.Acquired.Source.ID)
	}
	if err != nil {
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
func (w *EPUBAcquisitionWorker) recordFailure(ctx context.Context, owner, bookID string, target cataloguesync.AcquisitionTarget, err error) {
	if jobstop.CancelledByClientStop(ctx) {
		return
	}
	stage, code := classifyAcquisitionFailure(err)
	record := domain.EPUBAcquisitionFailureRecord{
		OwnerID:         owner,
		BookID:          bookID,
		ConnectionID:    target.ConnectionID,
		EntryIdentifier: target.Entry.ID,
		Stage:           stage,
		Code:            code,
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

// unresolvedCatalogEntry reports whether acquisition could not resolve a
// Catalog entry at all: the Book has no usable catalog-entry alias, the alias's
// connection is gone, or the entry is no longer indexed. They share the entry
// stage and code; only a missing index entry still names the connection and
// entry identifier.
func unresolvedCatalogEntry(err error) bool {
	return errors.Is(err, cataloguesync.ErrCatalogEntryAliasMissing) ||
		errors.Is(err, cataloguesync.ErrConnectionNotFound) ||
		errors.Is(err, cataloguesync.ErrCatalogEntryMissing)
}

// classifyAcquisitionFailure maps one failed download or import attempt to the
// stable stage and code the domain vocabulary defines.
func classifyAcquisitionFailure(err error) (domain.BookPreparationStage, domain.BookPreparationCode) {
	switch {
	case errors.Is(err, ErrLibraryFileMissing):
		return domain.BookPreparationStageFetch, domain.BookPreparationCodeLibraryFileMissing
	case unresolvedCatalogEntry(err):
		return domain.BookPreparationStageEntry, domain.BookPreparationCodeCatalogEntryMissing
	case errors.Is(err, opds.ErrDownloadTooLarge), errors.Is(err, opds.ErrRetainedEPUBTooLarge), errors.Is(err, epub.ErrRetainedSizeLimit):
		return domain.BookPreparationStageSource, domain.BookPreparationCodeSourceOversize
	case errors.Is(err, opds.ErrNoEPUB),
		errors.Is(err, epub.ErrInvalidEPUB),
		errors.Is(err, opds.ErrIncompatibleMediaType):
		return domain.BookPreparationStageSource, domain.BookPreparationCodeSourceFormatUnknown
	case errors.Is(err, opds.ErrImportFailed), errors.As(err, new(epub.ImportError)):
		return domain.BookPreparationStageImport, domain.BookPreparationCodeEPUBImportFailed
	default:
		// A refused or failed download is retryable, including a catalog that
		// could not be reached.
		return domain.BookPreparationStageFetch, domain.BookPreparationCodeSourceDownloadFailed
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
func AddEPUBAcquisitionWorker(workers *river.Workers, store EPUBAcquisitionStore, findTarget EPUBAcquisitionTargetFinder, acquire EPUBAcquisitionAcquirer) *EPUBAcquisitionWorker {
	worker := &EPUBAcquisitionWorker{Store: store, FindTarget: findTarget, Acquire: acquire}
	if err := river.AddWorkerSafely(workers, worker); err != nil {
		log.Printf("mouseion: register EPUB acquisition worker: %v", err)
	}
	return worker
}
