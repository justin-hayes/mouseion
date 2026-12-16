package analysis

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// LookupResolutionQueue is the River queue of Lookup resolutions. Resolution
// reads a Book's whole text, so it never holds up analysis.
const LookupResolutionQueue = "lookup_resolution"

// LookupResolutionArgs queues the resolution of one Book's Lookups to the
// occurrences the learner selected (#2883). The job reads the Book's current
// analysis itself, so its result never depends on when it was queued.
type LookupResolutionArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	BookID  string `json:"book_id" river:"unique"`
	// Revision is how many of the Book's Lookups were waiting, when the
	// latest arrived and the analysis they wait for. It only keys uniqueness: a Lookup that arrives while a job
	// runs is a new key, so the running job, which may have read its Lookups
	// already, never absorbs it.
	Revision string `json:"revision" river:"unique"`
}

func (LookupResolutionArgs) Kind() string { return "resolve_book_lookups" }

// InsertOpts makes a resolution unique per Book and revision while it waits or
// runs, so a burst of identical triggers is one job; each batch of new Lookups is a job of its own, which is harmless as the job is idempotent.
func (LookupResolutionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: LookupResolutionQueue, MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveJobStates}}
}

// LookupResolutionWorker resolves a Book's Lookups. It is idempotent: a Lookup
// already resolved against the Book's current analysis is left alone, and a
// retry after a failure repeats only what was not stored.
type LookupResolutionWorker struct {
	river.WorkerDefaults[LookupResolutionArgs]
	Store lookupResolutionStore
	// clock stamps the Study planner trigger the resolution queues. The server
	// sets it to the wall clock; a test may fix it. It is required, so only
	// NewLookupResolutionWorker sets it.
	clock func() time.Time
}

// NewLookupResolutionWorker returns the Lookup resolution worker over the
// store and the clock its planner trigger reads.
func NewLookupResolutionWorker(store lookupResolutionStore, clock func() time.Time) *LookupResolutionWorker {
	return &LookupResolutionWorker{Store: store, clock: clock}
}

// lookupResolutionStore is the persistence a Lookup resolution needs: the
// resolution on the worker's pool transaction and the reconciliation read that
// schedules it.
type lookupResolutionStore interface {
	planningTriggerStore

	ResolveBookLookupsWithPlanning(ctx context.Context, owner, book string, enqueue persistence.StudyPlanningEnqueuer) error
	ListBooksWithLookupsToResolve(ctx context.Context) ([]persistence.LookupResolutionTarget, error)
}

func (w *LookupResolutionWorker) Work(ctx context.Context, job *river.Job[LookupResolutionArgs]) error {
	// The plan is inserted after the resolutions, in the same transaction
	// (ADR 0156 §6, unchanged by ADR 0194 §6); it no longer depends on Lookups
	// (ADR 0194 §1).
	enqueue := func(ctx context.Context, tx pgx.Tx, owner, language string) error {
		return study.EnqueueCoalescedPlanningTx(ctx, w.Store, tx, owner, language, w.clock)
	}
	return w.Store.ResolveBookLookupsWithPlanning(ctx, job.Args.OwnerID, job.Args.BookID, enqueue)
}

// lookupResolutionInserter is the insert-only River client that queues a
// resolution from inside another transaction. It has no workers.
var lookupResolutionInserter = sync.OnceValues(func() (*river.Client[pgx.Tx], error) {
	return river.NewClient(riverpgxv5.New(nil), &river.Config{})
})

// EnqueueLookupResolutionTx queues the resolution of the Book's Lookups in the
// caller's transaction, when it has any without a resolution against the Book's
// current analysis. Publishing an analysis calls it, so the Lookups that arrived
// before the analysis, and those a reanalysis made stale, are resolved against
// the new analysis exactly when it is published.
func EnqueueLookupResolutionTx(ctx context.Context, tx pgx.Tx, owner, book string) error {
	target, pending, err := persistence.BookLookupResolutionTargetTx(ctx, tx, owner, book)
	if err != nil || !pending {
		return err
	}
	client, err := lookupResolutionInserter()
	if err != nil {
		return fmt.Errorf("create Lookup resolution inserter: %w", err)
	}
	if _, err := client.InsertTx(ctx, tx, LookupResolutionArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision}, nil); err != nil {
		return fmt.Errorf("enqueue Lookup resolution for Book %s: %w", book, err)
	}
	return nil
}

// EnqueueMissingLookupResolutions queues the resolution of every Book with a
// linked Lookup that has none against the Book's current analysis. It catches
// up what no hook queued: a link made by a push, or an enqueue lost to a crash
// after the link or the Lookups were stored. Repeating it is safe.
func (s *Service) EnqueueMissingLookupResolutions(ctx context.Context) error {
	if s == nil || s.store == nil || s.client == nil {
		return errors.New("analysis: Lookup resolution service is not configured")
	}
	targets, err := s.store.ListBooksWithLookupsToResolve(ctx)
	if err != nil {
		return err
	}
	return s.enqueueLookupResolutions(ctx, targets)
}

// enqueueLookupResolutions queues one resolution per target in one transaction.
func (s *Service) enqueueLookupResolutions(ctx context.Context, targets []persistence.LookupResolutionTarget) (err error) {
	if len(targets) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Lookup resolution scheduling: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	for _, target := range targets {
		if _, err := s.client.InsertTx(ctx, tx, LookupResolutionArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision}, nil); err != nil {
			return fmt.Errorf("enqueue Lookup resolution for Book %s: %w", target.BookID, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Lookup resolution scheduling: %w", err)
	}
	return nil
}
