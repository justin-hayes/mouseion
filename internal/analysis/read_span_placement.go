package analysis

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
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
	// Library file and every span refused as too_coarse in its current analysis,
	// not only the pending ones, so the ship-time catch-up redoes what the
	// whole-unit rule stored before slicing (#3417) and retries the
	// empty-element refusal once (#3840). Only the startup catch-up sets it.
	CatchUp bool `json:"catch_up,omitempty" river:"unique"`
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
}

// readSpanPlacementStore is the persistence Read span placement needs: the
// placement on the worker's pool transaction and the reconciliation read that
// schedules it.
type readSpanPlacementStore interface {
	planningTriggerStore

	ResolveBookReadSpansWithPlanning(ctx context.Context, owner, book string, catchUp bool, locators persistence.ReadSpanPlacementLocators, enqueue persistence.StudyPlanningEnqueuer) error
	ListBooksWithReadSpansToPlace(ctx context.Context) ([]persistence.ReadSpanPlacementTarget, error)
}

func (w *ReadSpanPlacementWorker) Work(ctx context.Context, job *river.Job[ReadSpanPlacementArgs]) error {
	enqueue := func(ctx context.Context, tx pgx.Tx, owner, language string) error {
		return study.EnqueueCoalescedPlanningTx(ctx, w.Store, tx, owner, language)
	}
	return w.Store.ResolveBookReadSpansWithPlanning(ctx, job.Args.OwnerID, job.Args.BookID, job.Args.CatchUp, w.locators(), enqueue)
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
func locateReadSpanEnd(data []byte, spineIndex uint64, xpointer string, contract int, unitText string) (int, domain.PositionPrecision, error) {
	location, err := epub.LocatePosition(data, spineIndex, xpointer, contract, unitText)
	return location.Offset, location.Precision, err
}

// locateClassicalReadSpanEnd is persistence's classical Read span placer over
// the generated file locator.
func locateClassicalReadSpanEnd(data []byte, spineIndex uint64, xpointer, sliceText string) (int, domain.PositionPrecision, error) {
	location, err := epub.LocateClassicalPosition(data, spineIndex, xpointer, sliceText)
	return location.Offset, location.Precision, err
}

// AddReadSpanPlacementWorker registers the Read span placement worker with the
// Library file volume a generated classical file's bytes are read from, and
// returns it.
func AddReadSpanPlacementWorker(workers *river.Workers, store analysisStore, files libraryfile.Dir) *ReadSpanPlacementWorker {
	worker := &ReadSpanPlacementWorker{Store: store, Files: files}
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
