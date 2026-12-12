// Package readingintent owns a learner's intent to read one Book: the choice
// between Classical preparation and EPUB acquisition and analysis, and the
// classification of the result. Handlers translate its typed outcome into a
// sentence; it returns no learner-facing text and knows nothing about HTTP.
package readingintent

import (
	"context"
	"errors"
	"log"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ErrAcquisitionUnavailable reports a deployment with no acquisition
// that could prepare a Book's source. It keeps the error the web app returned
// before this module owned the rule.
var ErrAcquisitionUnavailable = errors.New("catalogue acquisition cannot promote this book")

// ErrPreparationUnavailable reports a deployment with no Classical preparation
// seam. It is not a submission failure: the Book is prepared without a job.
var ErrPreparationUnavailable = errors.New("reading intent: classical preparation is not configured")

// BookReader loads the owner-scoped Book detail the decision is made from.
type BookReader interface {
	GetBookDetail(context.Context, string, string) (domain.MyBook, error)
}

// Config supplies Retry's collaborators. Books and Preparation are required; a
// missing one is a wiring mistake. Generation is optional: a deployment without
// it still prepares Books and simply queues no Device file.
type Config struct {
	Books       BookReader
	Preparation Preparation
	Generation  ClassicalGeneration
}

// Module carries out reading intent for one Book.
type Module struct {
	books       BookReader
	preparation Preparation
	generation  ClassicalGeneration
}

// New validates the required collaborators and returns the module.
func New(cfg Config) (*Module, error) {
	switch {
	case cfg.Books == nil:
		return nil, errors.New("reading intent: a Book reader is required")
	case cfg.Preparation == nil:
		return nil, errors.New("reading intent: a preparation seam is required")
	}
	return &Module{
		books:       cfg.Books,
		preparation: cfg.Preparation,
		generation:  cfg.Generation,
	}, nil
}

// Retry re-runs the submission route for any Book the learner has. A Book,
// once it exists, is in Reading for good (ADR 0167), so GetBookDetail loads
// every Book and preparation follows the Book, not the To Read bucket
// (ADR 0153). It never changes the Book's Reading state.
func (m *Module) Retry(ctx context.Context, owner, bookID string) (Outcome, error) {
	book, err := m.books.GetBookDetail(ctx, owner, bookID)
	if errors.Is(err, domain.ErrNotFound) {
		return Outcome{Kind: OutcomeNotFound}, nil
	}
	if err != nil {
		return Outcome{}, err
	}
	outcome := m.route(ctx, owner, book)
	m.ensureGeneration(ctx, owner, bookID, outcome)
	return outcome, nil
}

// ensureGeneration asks for the Device file a prepared classical Book lacks
// when it enters Reading again. Preparation already being current is exactly
// the re-add case: the Book was removed while its preparation finished, so the
// publication's generation job may have been skipped. The submission is
// ensure-once and queues nothing when a file or a live job exists.
func (m *Module) ensureGeneration(ctx context.Context, owner, bookID string, outcome Outcome) {
	if m.generation == nil || outcome.Kind != OutcomeAlreadyCurrent {
		return
	}
	if outcome.Book.ReadingUnit == nil || outcome.Book.ReadingUnit.Withdrawn {
		return
	}
	handle, err := m.generation.SubmitClassicalGeneration(ctx, owner, bookID)
	if err != nil {
		log.Printf("mouseion: classical generation submission failed for owner %s book %s: %s",
			strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(err.Error()))
		return
	}
	if !handle.Queued {
		log.Printf("mouseion: classical generation did not queue for owner %s book %s current=%t not_ready=%t",
			strconv.Quote(owner), strconv.Quote(bookID), handle.Current, handle.NotReady)
	}
}

// route prepares the Book through the one seam and classifies its submission.
// Preparation decides how the Book's evidence reaches it; it changes no
// Reading state.
func (m *Module) route(ctx context.Context, owner string, book domain.MyBook) Outcome {
	return classifySubmission(m.preparation.Prepare(ctx, owner, book))
}

// classifySubmission maps the seam's typed submission to the outcome the web
// app renders. Reading intent owns this classification so both implementations
// stay free of learner-facing outcomes.
func classifySubmission(submission Submission) Outcome {
	outcome := Outcome{
		Kind:        OutcomeCouldNotStart,
		Route:       submission.Route,
		JobNumber:   submission.JobNumber,
		Acquisition: submission.Acquisition,
		Book:        submission.Book,
		Err:         submission.Err,
	}
	switch submission.Kind {
	case SubmissionQueued:
		outcome.Kind = OutcomeJobQueued
	case SubmissionAlreadyCurrent:
		outcome.Kind = OutcomeAlreadyCurrent
	case SubmissionCouldNotStart:
	case SubmissionRefused:
		switch submission.Refusal {
		case RefusalPreparationUnavailable:
			outcome.Kind = OutcomePreparationUnavailable
		case RefusalLegacyRows:
			outcome.Kind = OutcomeLegacyRows
		case RefusalWithdrawnDefinition:
			outcome.Kind = OutcomeWithdrawnDefinition
		case RefusalSourceRefused:
			outcome.Kind = OutcomeSourceRefused
		case RefusalNoUsableEPUBUnits:
			outcome.Kind = OutcomeNoUsableEPUBUnits
		}
	case SubmissionUnspecified:
	default:
		// The zero and unknown kinds are wiring mistakes: report them as a
		// submission that could not start.
	}
	return outcome
}
