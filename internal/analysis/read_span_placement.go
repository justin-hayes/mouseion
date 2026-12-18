package analysis

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

// ReadSpanPlacementQueue is the River queue of Read span placement. Placement
// re-reads a Book's EPUB, so it never holds up analysis or a kosync request.
const ReadSpanPlacementQueue = "read_span_placement"

// ReadSpanPlacementArgs queues the placement of one Book's Read spans in its
// current analysis (#3096). The job reads the Book's spans and analysis itself,
// so its result never depends on when it was queued.
type ReadSpanPlacementArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	BookID  string `json:"book_id" river:"unique"`
	// Revision is how many of the Book's Read spans were waiting, when the
	// newest arrived and the analysis they wait for. It only keys uniqueness: a
	// span that arrives while a job runs is a new key, so the running job, which
	// may have listed its spans already, never absorbs it.
	Revision string `json:"revision" river:"unique"`
	// CatchUp re-places every span of the Book's current generated classical
	// Library file, not only the pending ones, so the ship-time catch-up redoes
	// what the whole-unit rule stored before slicing (#3417). Only the startup
	// catch-up sets it.
	CatchUp bool `json:"catch_up,omitempty" river:"unique"`
	// RetryTooCoarse re-places spans refused as too_coarse in the current
	// analysis, which the pending view leaves alone. Only the one-time catch-up
	// after the empty-element rule sets it (#3840).
	RetryTooCoarse bool `json:"retry_too_coarse,omitempty" river:"unique"`
}

func (ReadSpanPlacementArgs) Kind() string { return "place_read_spans" }

// InsertOpts makes placement unique per Book and revision while it waits or
// runs, so a burst of identical triggers is one job; each new batch of spans is
// a job of its own, which is harmless as the job is idempotent.
func (ReadSpanPlacementArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: ReadSpanPlacementQueue, MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveJobStates}}
}

// ReadSpanPlacementWorker places a Book's Read spans. It is idempotent: a span
// already placed against the Book's current analysis is left alone, and a retry
// after a failure repeats only what was not stored.
type ReadSpanPlacementWorker struct {
	river.WorkerDefaults[ReadSpanPlacementArgs]
	Store readSpanPlacementStore
	Files libraryfile.Dir
	// clock stamps the Study planner trigger the placement queues. The server
	// sets it to the wall clock; a test may fix it. It is required, so only
	// NewReadSpanPlacementWorker sets it.
	clock func() time.Time
}

// NewReadSpanPlacementWorker returns the Read span placement worker over the
// store, the Library file volume a generated classical file's bytes are read
// from, and the clock its planner trigger reads.
func NewReadSpanPlacementWorker(store readSpanPlacementStore, files libraryfile.Dir, clock func() time.Time) *ReadSpanPlacementWorker {
	return &ReadSpanPlacementWorker{Store: store, Files: files, clock: clock}
}

// readSpanPlacementStore is the persistence Read span placement needs: the
// placement on the worker's pool transaction and the reconciliation read that
// schedules it.
type readSpanPlacementStore interface {
	planningTriggerStore

	ResolveBookReadSpansWithPlanning(ctx context.Context, owner, book string, catchUp, retryTooCoarse bool, locators persistence.ReadSpanPlacementLocators, enqueue persistence.StudyPlanningEnqueuer) error
	ListBooksWithReadSpansToPlace(ctx context.Context) ([]persistence.ReadSpanPlacementTarget, error)
	ListBooksWithRefusedReadSpans(ctx context.Context) ([]persistence.ReadSpanPlacementTarget, error)
}

func (w *ReadSpanPlacementWorker) Work(ctx context.Context, job *river.Job[ReadSpanPlacementArgs]) error {
	enqueue := func(ctx context.Context, tx pgx.Tx, owner, language string) error {
		return study.EnqueueCoalescedPlanningTx(ctx, w.Store, tx, owner, language, w.clock)
	}
	return w.Store.ResolveBookReadSpansWithPlanning(ctx, job.Args.OwnerID, job.Args.BookID, job.Args.CatchUp, job.Args.RetryTooCoarse, w.locators(), enqueue)
}

// locators are how the job reads a span's file: the EPUB locator, the classical
// locator over a generated file's bytes, and the Library file volume those bytes
// come from. A worker with no volume leaves a classical Book's spans unplaced.
func (w *ReadSpanPlacementWorker) locators() persistence.ReadSpanPlacementLocators {
	return persistence.ReadSpanPlacementLocators{
		Place:           locateReadSpanEnd,
		PlaceClassical:  locateClassicalReadSpanEnd,
		ReadLibraryFile: w.Files.Read,
	}
}

// locateReadSpanEnd is persistence's Read span placer over the epub locator.
func locateReadSpanEnd(data []byte, spineIndex uint64, xpointer string, contract int, matched domain.MatchedConvention, unitText string) (int, domain.PositionPrecision, error) {
	location, err := epub.LocatePosition(data, spineIndex, xpointer, contract, matched, unitText)
	return location.Offset, location.Precision, err
}

// locateClassicalReadSpanEnd is persistence's classical Read span placer over
// the generated file locator.
func locateClassicalReadSpanEnd(data []byte, spineIndex uint64, xpointer, sliceText string) (int, domain.PositionPrecision, error) {
	location, err := epub.LocateClassicalPosition(data, spineIndex, xpointer, sliceText)
	return location.Offset, location.Precision, err
}

// AddReadSpanPlacementWorker registers the Read span placement worker with the
// Library file volume a generated classical file's bytes are read from and the
// clock its planner trigger reads, and returns it.
func AddReadSpanPlacementWorker(workers *river.Workers, store analysisStore, files libraryfile.Dir, clock func() time.Time) *ReadSpanPlacementWorker {
	worker := NewReadSpanPlacementWorker(store, files, clock)
	if err := river.AddWorkerSafely(workers, worker); err != nil {
		log.Printf("mouseion: register Read span placement worker: %v", err)
	}
	return worker
}

// readSpanPlacementInserter is the insert-only River client that queues placement
// from inside another transaction. It has no workers.
var readSpanPlacementInserter = sync.OnceValues(func() (*river.Client[pgx.Tx], error) {
	return river.NewClient(riverpgxv5.New(nil), &river.Config{})
})

// EnqueueReadSpanPlacementsTx queues the placement of the Book's Read spans in
// the caller's transaction, when it has any without a placement against its
// current analysis. Storing a batch and linking a Document call it.
func EnqueueReadSpanPlacementsTx(ctx context.Context, tx pgx.Tx, owner, book string) error {
	target, pending, err := persistence.BookReadSpanPlacementTargetTx(ctx, tx, owner, book)
	if err != nil || !pending {
		return err
	}
	client, err := readSpanPlacementInserter()
	if err != nil {
		return fmt.Errorf("create Read span placement inserter: %w", err)
	}
	if _, err := client.InsertTx(ctx, tx, ReadSpanPlacementArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision}, nil); err != nil {
		return fmt.Errorf("enqueue Read span placement for Book %s: %w", book, err)
	}
	return nil
}

// EnqueueMissingReadSpanPlacements queues the placement of every Book with a
// linked Read span that has no placement against the Book's current analysis,
// and of every Book with a Read span of its current generated classical Library
// file, whose spans are re-placed inside their spine file's slice (#3395). It
// catches up what no hook queued: an enqueue lost to a crash, spans that arrived
// before the Book was analysed, and the whole-unit placements that shipped
// before slicing. Repeating it is safe.
func (s *Service) EnqueueMissingReadSpanPlacements(ctx context.Context) error {
	if s == nil || s.store == nil || s.client == nil {
		return errors.New("analysis: Read span placement service is not configured")
	}
	targets, err := s.store.ListBooksWithReadSpansToPlace(ctx)
	if err != nil {
		return err
	}
	jobs := make([]catchUpJob, 0, len(targets))
	for _, target := range targets {
		jobs = append(jobs, catchUpJob{bookID: target.BookID, args: ReadSpanPlacementArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision, CatchUp: true}})
	}
	return s.enqueueCatchUp(ctx, "Read span placement", jobs)
}

// RefusedReadSpanPlacementCatchUpArgs is the one durable catch-up that re-places
// the Read spans an earlier analysis refused as too_coarse, after the
// empty-element rule began placing them (#3840). River uniqueness holds while
// its row exists, so a restart reuses a live or settled catch-up instead of
// scanning again; once River prunes the row a restart inserts a new one, and
// running again is idempotent.
type RefusedReadSpanPlacementCatchUpArgs struct{}

func (RefusedReadSpanPlacementCatchUpArgs) Kind() string { return "retry_refused_read_spans" }

// InsertOpts keeps the catch-up unique across every River state, so a settled
// catch-up still blocks another until River prunes its row.
func (RefusedReadSpanPlacementCatchUpArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       ReadSpanPlacementQueue,
		MaxAttempts: 3,
		UniqueOpts:  river.UniqueOpts{ByArgs: true, ByState: settledJobStates},
	}
}

// settledJobStates covers every River state, so a settled one-time catch-up is
// never inserted again while its row exists.
var settledJobStates = []rivertype.JobState{
	rivertype.JobStateAvailable,
	rivertype.JobStatePending,
	rivertype.JobStateRunning,
	rivertype.JobStateRetryable,
	rivertype.JobStateScheduled,
	rivertype.JobStateCompleted,
	rivertype.JobStateDiscarded,
	rivertype.JobStateCancelled,
}

// EnqueueRefusedReadSpanPlacements schedules the one durable catch-up that
// re-places the spans refused as too_coarse. A second enqueue, including after
// the first catch-up settled, inserts nothing while its row exists.
func (s *Service) EnqueueRefusedReadSpanPlacements(ctx context.Context) (err error) {
	if s == nil || s.pool == nil {
		return errors.New("analysis: Read span refusal catch-up is not configured")
	}
	client, err := readSpanPlacementInserter()
	if err != nil {
		return fmt.Errorf("create Read span refusal inserter: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Read span refusal catch-up: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if _, err := client.InsertTx(ctx, tx, RefusedReadSpanPlacementCatchUpArgs{}, nil); err != nil {
		return fmt.Errorf("enqueue Read span refusal catch-up: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Read span refusal catch-up: %w", err)
	}
	return nil
}

// RefusedReadSpanPlacementCatchUpWorker queues one placement job per Book with
// a Read span refused as too_coarse in its current analysis, so each Book is
// re-placed once against the empty-element rule.
type RefusedReadSpanPlacementCatchUpWorker struct {
	river.WorkerDefaults[RefusedReadSpanPlacementCatchUpArgs]
	Store refusedReadSpanCatchUpStore
}

// refusedReadSpanCatchUpStore is what the one-time refusal catch-up reads: the
// Books with a current refusal, and the transaction its jobs are queued in.
type refusedReadSpanCatchUpStore interface {
	ListBooksWithRefusedReadSpans(ctx context.Context) ([]persistence.ReadSpanPlacementTarget, error)
	Begin(ctx context.Context) (pgx.Tx, error)
}

func (w *RefusedReadSpanPlacementCatchUpWorker) Work(ctx context.Context, _ *river.Job[RefusedReadSpanPlacementCatchUpArgs]) error {
	if w == nil || w.Store == nil {
		return errors.New("analysis: Read span refusal catch-up worker is not configured")
	}
	return enqueueRefusedReadSpanPlacements(ctx, w.Store)
}

// enqueueRefusedReadSpanPlacements queues the placement of every Book with a
// span refused as too_coarse, each asking the placement to retry the refusals.
// The jobs and their queue rows are one transaction, so a crash never leaves a
// listed Book unqueued.
func enqueueRefusedReadSpanPlacements(ctx context.Context, store refusedReadSpanCatchUpStore) (err error) {
	targets, err := store.ListBooksWithRefusedReadSpans(ctx)
	if err != nil || len(targets) == 0 {
		return err
	}
	client, err := readSpanPlacementInserter()
	if err != nil {
		return fmt.Errorf("create Read span refusal inserter: %w", err)
	}
	tx, err := store.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Read span refusal catch-up: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	for _, target := range targets {
		args := ReadSpanPlacementArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision, RetryTooCoarse: true}
		if _, err := client.InsertTx(ctx, tx, args, nil); err != nil {
			return fmt.Errorf("enqueue refused Read span placement for Book %s: %w", target.BookID, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Read span refusal catch-up: %w", err)
	}
	return nil
}

// AddRefusedReadSpanPlacementCatchUpWorker registers the one-time refusal
// catch-up worker and returns it.
func AddRefusedReadSpanPlacementCatchUpWorker(workers *river.Workers, store analysisStore) *RefusedReadSpanPlacementCatchUpWorker {
	worker := &RefusedReadSpanPlacementCatchUpWorker{Store: store}
	if err := river.AddWorkerSafely(workers, worker); err != nil {
		log.Printf("mouseion: register Read span refusal catch-up worker: %v", err)
	}
	return worker
}
