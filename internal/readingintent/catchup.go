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

// CatchUpStore reads every Book in Reading, across owners, and one Book's
// detail. The index carries identity only; the catch-up loads the detail to
// classify the Book's analysis.
type CatchUpStore interface {
	ListBooksInReading(context.Context) ([]domain.Book, error)
	GetBookDetail(context.Context, string, string) (domain.MyBook, error)
}

// CatchUp prepares every Book in Reading whose analysis is not in effect, so a
// Read or Previously read Book has its text when the learner wants it (ADR
// 0153). Preparation submissions are ensure-once and converge on a live job.
type CatchUp struct {
	books       CatchUpStore
	preparation Preparation
}

// NewCatchUp builds the catch-up over the Book index and the one preparation
// seam.
func NewCatchUp(books CatchUpStore, preparation Preparation) *CatchUp {
	return &CatchUp{books: books, preparation: preparation}
}

// Run prepares every Book in Reading without a current analysis. A Book removed
// while the catch-up runs is skipped. A per-Book submission failure is logged
// and never stops the rest; only reading the Book index fails the run.
func (c *CatchUp) Run(ctx context.Context) error {
	if c == nil || c.books == nil || c.preparation == nil {
		return errors.New("reading intent: preparation catch-up is not configured")
	}
	books, err := c.books.ListBooksInReading(ctx)
	if err != nil {
		return fmt.Errorf("reading intent: list Books in Reading: %w", err)
	}
	for _, book := range books {
		detail, err := c.books.GetBookDetail(ctx, book.OwnerID, book.ID)
		if errors.Is(err, domain.ErrNotFound) {
			// The Book left Reading while the catch-up ran.
			continue
		}
		if err != nil {
			logCatchUpFailure(book.OwnerID, book.ID, "load", err)
			continue
		}
		if detail.Classification().AnalysisInEffect() {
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

// CatchUpArgs is the durable switchover job that prepares every Book in
// Reading without a current analysis. It is enqueued once for the life of the
// database: its uniqueness covers every River state, so a restart reuses the
// completed job instead of scanning again.
type CatchUpArgs struct{}

// Kind implements river.JobArgs.
func (CatchUpArgs) Kind() string { return analysis.PreparationCatchUpQueue }

// InsertOpts makes the catch-up a one-time job. Unlike preparation jobs, a
// completed, discarded or cancelled catch-up still blocks another, because its
// work is a switchover sweep, not a retry.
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
