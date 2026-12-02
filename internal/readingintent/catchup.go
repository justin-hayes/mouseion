package readingintent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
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
// 0153). It is the switchover catch-up: preparation submissions are ensure-once
// and converge on a live job, so running it again queues nothing.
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

// logCatchUpFailure writes the stage and the quoted error only: raw error text
// can carry source detail, and a Book id from the database is still quoted so
// it cannot forge a log line.
func logCatchUpFailure(owner, bookID, step string, err error) {
	log.Printf("mouseion: preparation catch-up %s failed for owner %s book %s: %s",
		step, strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(err.Error()))
}

// logCatchUpSubmission records a preparation that did not queue or already hold
// a job, such as the current Book's refused submission.
func logCatchUpSubmission(owner, bookID string, submission Submission) {
	log.Printf("mouseion: preparation catch-up did not queue for owner %s book %s kind=%d refusal=%s",
		strconv.Quote(owner), strconv.Quote(bookID), submission.Kind, strconv.Quote(string(submission.Refusal)))
}
