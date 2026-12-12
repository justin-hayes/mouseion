package analysis

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// HighlightResolutionQueue is the River queue of Highlight resolutions.
// Resolution reads a Book's whole text, so it never holds up analysis.
const HighlightResolutionQueue = "highlight_resolution"

// HighlightResolutionArgs queues the resolution of one Book's Highlights to the
// sentences they cover (#2903). The job reads the Book's current analysis
// itself, so its result never depends on when it was queued.
type HighlightResolutionArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	BookID  string `json:"book_id" river:"unique"`
	// Revision is how many of the Book's Highlights were waiting, when the
	// latest arrived and the analysis they wait for. It only keys uniqueness: a
	// Highlight that arrives while a job runs is a new key, so the running job,
	// which may have read its Highlights already, never absorbs it.
	Revision string `json:"revision" river:"unique"`
}

func (HighlightResolutionArgs) Kind() string { return "resolve_book_highlights" }

// InsertOpts makes a resolution unique per Book and revision while it waits or
// runs, so a burst of identical triggers is one job; each batch of new
// Highlights is a job of its own, which is harmless as the job is idempotent.
func (HighlightResolutionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: HighlightResolutionQueue, MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveJobStates}}
}

// HighlightResolutionWorker resolves a Book's Highlights. It is idempotent: a
// pending Highlight already resolved against the Book's current analysis is
// left alone, every Highlight of a current generated classical Library file is
// resolved again to the same result, and a retry after a failure repeats only
// what was not stored.
type HighlightResolutionWorker struct {
	river.WorkerDefaults[HighlightResolutionArgs]
	Store highlightResolutionStore
}

// highlightResolutionStore is the persistence a Highlight resolution needs: the
// resolution on the worker's pool transaction and the reconciliation read that
// schedules it.
type highlightResolutionStore interface {
	ResolveBookHighlights(ctx context.Context, owner, book string) error
	ListBooksWithHighlightsToResolve(ctx context.Context) ([]persistence.HighlightResolutionTarget, error)
}

func (w *HighlightResolutionWorker) Work(ctx context.Context, job *river.Job[HighlightResolutionArgs]) error {
	return w.Store.ResolveBookHighlights(ctx, job.Args.OwnerID, job.Args.BookID)
}

// highlightResolutionInserter is the insert-only River client that queues a
// resolution from inside another transaction. It has no workers.
var highlightResolutionInserter = sync.OnceValues(func() (*river.Client[pgx.Tx], error) {
	return river.NewClient(riverpgxv5.New(nil), &river.Config{})
})

// EnqueueHighlightResolutionTx queues the resolution of the Book's Highlights in
// the caller's transaction, when it has any without a resolution against the
// Book's current analysis. The writes that store Highlights or link a Document
// call it, and so may publishing an analysis.
func EnqueueHighlightResolutionTx(ctx context.Context, tx pgx.Tx, owner, book string) error {
	target, pending, err := persistence.BookHighlightResolutionTargetTx(ctx, tx, owner, book)
	if err != nil || !pending {
		return err
	}
	client, err := highlightResolutionInserter()
	if err != nil {
		return fmt.Errorf("create Highlight resolution inserter: %w", err)
	}
	if _, err := client.InsertTx(ctx, tx, HighlightResolutionArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision}, nil); err != nil {
		return fmt.Errorf("enqueue Highlight resolution for Book %s: %w", book, err)
	}
	return nil
}

// EnqueueMissingHighlightResolutions queues the resolution of every Book with a
// linked Highlight that has none against the Book's current analysis, and of
// every Book with a Highlight of its current generated classical Library file,
// whose Highlights are re-resolved inside their spine file's slice (#3395). It
// catches up what no hook queued, such as an enqueue lost to a crash, and
// re-resolves what the whole-unit rule stored before slicing. Repeating it is
// safe.
func (s *Service) EnqueueMissingHighlightResolutions(ctx context.Context) error {
	if s == nil || s.store == nil || s.client == nil {
		return errors.New("analysis: Highlight resolution service is not configured")
	}
	targets, err := s.store.ListBooksWithHighlightsToResolve(ctx)
	if err != nil {
		return err
	}
	jobs := make([]catchUpJob, 0, len(targets))
	for _, target := range targets {
		jobs = append(jobs, catchUpJob{bookID: target.BookID, args: HighlightResolutionArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision}})
	}
	return s.enqueueCatchUp(ctx, "Highlight resolution", jobs)
}
