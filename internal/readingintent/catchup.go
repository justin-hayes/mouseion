package readingintent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// CatchUpStore reads every Book in Reading, across owners, and one owner's
// reading state. The index carries identity only; the catch-up loads the
// detail to classify the Book's analysis.
type CatchUpStore interface {
	ListBooksInReading(context.Context) ([]domain.Book, error)
	// ReadingProjection loads one owner's reading state once, so the catch-up
	// does not rebuild it for every Book of the owner.
	ReadingProjection(context.Context, string) (domain.ReadingProjection, error)
	// GetBookDetailInProjection is GetBookDetail with the owner's projection
	// already loaded.
	GetBookDetailInProjection(context.Context, string, string, domain.ReadingProjection) (domain.MyBook, error)
	// HasCurrentGeneratedLibraryFile reports whether the Book's current
	// content revision already has a generated Library file.
	HasCurrentGeneratedLibraryFile(context.Context, string, string) (bool, error)
}

// CatchUp prepares every Book in Reading whose analysis is not in effect, so a
// Read or Previously read Book has its text when the learner wants it (ADR
// 0153), and asks for a Device file for every prepared classical Book that has
// none. Both submissions are ensure-once and converge on a live job.
type CatchUp struct {
	books       CatchUpStore
	preparation Preparation
	generation  ClassicalGeneration
}

// NewCatchUp builds the catch-up over the Book index, the preparation seam and
// the generation seam.
func NewCatchUp(books CatchUpStore, preparation Preparation, generation ClassicalGeneration) *CatchUp {
	return &CatchUp{books: books, preparation: preparation, generation: generation}
}

// Run prepares every Book in Reading without a current analysis, then backfills
// a Device file for every prepared classical Book that has none. A Book removed
// while the catch-up runs is skipped. A per-Book failure is logged and never
// stops the rest; only reading the Book index fails the run.
func (c *CatchUp) Run(ctx context.Context) error {
	if c == nil || c.books == nil || c.preparation == nil || c.generation == nil {
		return errors.New("reading intent: preparation catch-up is not configured")
	}
	books, err := c.books.ListBooksInReading(ctx)
	if err != nil {
		return fmt.Errorf("reading intent: list Books in Reading: %w", err)
	}
	projections := map[string]domain.ReadingProjection{}
	for _, book := range books {
		projection, err := c.readingProjection(ctx, book.OwnerID, projections)
		if err != nil {
			logCatchUpFailure(book.OwnerID, book.ID, "load reading state", err)
			continue
		}
		detail, err := c.books.GetBookDetailInProjection(ctx, book.OwnerID, book.ID, projection)
		if errors.Is(err, domain.ErrNotFound) {
			// The Book left Reading while the catch-up ran.
			continue
		}
		if err != nil {
			logCatchUpFailure(book.OwnerID, book.ID, "load", err)
			continue
		}
		if detail.Classification().AnalysisInEffect() {
			c.catchUpGeneration(ctx, book, detail)
			continue
		}
		submission := c.preparation.Prepare(ctx, book.OwnerID, detail)
		switch submission.Kind {
		case SubmissionQueued, SubmissionAlreadyCurrent:
		default:
			logCatchUpSubmission(book.OwnerID, book.ID, submission)
		}
	}
	return nil
}

// catchUpGeneration asks for the Device file a prepared classical Book lacks.
// A Book that already has a file for its current revision, or one that is not
// classical or is withdrawn, queues nothing. A failure is logged for the one
// Book and never stops the rest.
func (c *CatchUp) catchUpGeneration(ctx context.Context, book domain.Book, detail domain.MyBook) {
	if detail.ReadingUnit == nil || detail.ReadingUnit.Withdrawn {
		return
	}
	hasFile, err := c.books.HasCurrentGeneratedLibraryFile(ctx, book.OwnerID, book.ID)
	if err != nil {
		logCatchUpFailure(book.OwnerID, book.ID, "check generated Library file", err)
		return
	}
	if hasFile {
		return
	}
	handle, err := c.generation.SubmitClassicalGeneration(ctx, book.OwnerID, book.ID)
	if err != nil {
		logCatchUpFailure(book.OwnerID, book.ID, "submit generation", err)
		return
	}
	if !handle.Queued {
		logCatchUpGeneration(book.OwnerID, book.ID, handle)
	}
}

// readingProjection returns the owner's reading state from the cache, loading
// it once for all of the owner's Books.
func (c *CatchUp) readingProjection(ctx context.Context, owner string, cache map[string]domain.ReadingProjection) (domain.ReadingProjection, error) {
	if projection, ok := cache[owner]; ok {
		return projection, nil
	}
	projection, err := c.books.ReadingProjection(ctx, owner)
	if err != nil {
		return domain.ReadingProjection{}, err
	}
	cache[owner] = projection
	return projection, nil
}

// CatchUpArgs is the durable switchover job that prepares every Book in
// Reading without a current analysis. River uniqueness holds while a job row
// exists, so a restart reuses it; once River prunes the settled row, a restart
// inserts a new one, and running again is idempotent: it queues only Books that
// still lack a current analysis.
type CatchUpArgs struct{}

// Kind implements river.JobArgs.
func (CatchUpArgs) Kind() string { return analysis.PreparationCatchUpQueue }

// InsertOpts keeps the catch-up unique while its River row exists. Unlike
// preparation jobs, a settled catch-up still blocks another until River prunes
// the row, because its work is a switchover sweep, not a retry.
func (CatchUpArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       analysis.PreparationCatchUpQueue,
		MaxAttempts: 3,
		UniqueOpts:  river.UniqueOpts{ByArgs: true, ByState: catchUpJobStates},
	}
}

// catchUpJobStates covers every River state, so a settled catch-up is never
// inserted again.
var catchUpJobStates = []rivertype.JobState{
	rivertype.JobStateAvailable,
	rivertype.JobStatePending,
	rivertype.JobStateRunning,
	rivertype.JobStateRetryable,
	rivertype.JobStateScheduled,
	rivertype.JobStateCompleted,
	rivertype.JobStateDiscarded,
	rivertype.JobStateCancelled,
}

// CatchUpInserter is the River enqueue seam that schedules the one catch-up.
type CatchUpInserter interface {
	Insert(context.Context, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// EnqueueCatchUp schedules the one durable preparation catch-up. A second
// enqueue, including after the first job settled, inserts nothing.
func EnqueueCatchUp(ctx context.Context, client CatchUpInserter) error {
	if client == nil {
		return errors.New("reading intent: preparation catch-up enqueue is not configured")
	}
	if _, err := client.Insert(ctx, CatchUpArgs{}, nil); err != nil {
		return fmt.Errorf("enqueue preparation catch-up: %w", err)
	}
	return nil
}

// CatchUpWorker runs the one switchover catch-up on the shared River client.
type CatchUpWorker struct {
	river.WorkerDefaults[CatchUpArgs]
	CatchUp *CatchUp
}

// Work implements river.Worker.
func (w *CatchUpWorker) Work(ctx context.Context, _ *river.Job[CatchUpArgs]) error {
	if w == nil || w.CatchUp == nil {
		return errors.New("reading intent: preparation catch-up worker is not configured")
	}
	return w.CatchUp.Run(ctx)
}

// AddCatchUpWorker registers the catch-up worker on a River worker set. Main
// attaches the catch-up once the reading-intent preparation exists and the
// River client is built.
func AddCatchUpWorker(workers *river.Workers) *CatchUpWorker {
	worker := &CatchUpWorker{}
	if err := river.AddWorkerSafely(workers, worker); err != nil {
		log.Printf("mouseion: register preparation catch-up worker: %v", err)
	}
	return worker
}

// logCatchUpFailure writes the stage and the quoted error only: raw error text
// can carry source detail, and a Book id from the database is still quoted so
// it cannot forge a log line.
func logCatchUpFailure(owner, bookID, step string, err error) {
	log.Printf("mouseion: preparation catch-up %s failed for owner %s book %s: %s",
		step, strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(err.Error()))
}

// logCatchUpSubmission records a preparation that did not queue or already hold
// a job, such as a refused submission.
func logCatchUpSubmission(owner, bookID string, submission Submission) {
	log.Printf("mouseion: preparation catch-up did not queue for owner %s book %s kind=%d refusal=%s",
		strconv.Quote(owner), strconv.Quote(bookID), submission.Kind, strconv.Quote(string(submission.Refusal)))
}

// logCatchUpGeneration records a generation submission that queued nothing
// because the Book's preparation is incomplete or its current revision already
// has a file.
func logCatchUpGeneration(owner, bookID string, handle analysis.ClassicalGenerationHandle) {
	log.Printf("mouseion: preparation catch-up generation not queued for owner %s book %s not_ready=%t current=%t",
		strconv.Quote(owner), strconv.Quote(bookID), handle.NotReady, handle.Current)
}
