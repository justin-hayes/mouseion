package analysis

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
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
// Highlight already resolved against the Book's current analysis is left alone,
// and a retry after a failure repeats only what was not stored.
type HighlightResolutionWorker struct {
	river.WorkerDefaults[HighlightResolutionArgs]
	Pool *pgxpool.Pool
}

func (w *HighlightResolutionWorker) Work(ctx context.Context, job *river.Job[HighlightResolutionArgs]) error {
	return persistence.ResolveBookHighlights(ctx, w.Pool, job.Args.OwnerID, job.Args.BookID)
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
// linked Highlight that has none against the Book's current analysis. It catches
// up what no hook queued, such as an enqueue lost to a crash. Repeating it is
// safe.
func (s *Service) EnqueueMissingHighlightResolutions(ctx context.Context) (err error) {
	if s == nil || s.pool == nil || s.client == nil {
		return errors.New("analysis: Highlight resolution service is not configured")
	}
	targets, err := persistence.ListBooksWithHighlightsToResolve(ctx, s.pool)
	if err != nil || len(targets) == 0 {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Highlight resolution scheduling: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	for _, target := range targets {
		if _, err := s.client.InsertTx(ctx, tx, HighlightResolutionArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision}, nil); err != nil {
			return fmt.Errorf("enqueue Highlight resolution for Book %s: %w", target.BookID, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Highlight resolution scheduling: %w", err)
	}
	return nil
}
