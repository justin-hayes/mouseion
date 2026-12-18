package analysis

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// PositionAnchorQueue is the River queue of Position anchoring. It re-reads a
// Book's EPUB, so it never holds up analysis or a kosync request.
const PositionAnchorQueue = "position_anchor"

// PositionAnchorArgs queues the anchoring of one Book's Device Position reports
// to the sentence of its current analysis (#2928). The job reads the Book's
// reports and analysis itself, so its result never depends on when it was queued.
type PositionAnchorArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	BookID  string `json:"book_id" river:"unique"`
	// Revision is how many of the Book's reports were waiting, the newest of
	// them and the analysis they wait for. It only keys uniqueness: a report that
	// arrives while a job runs is a new key, so the running job, which may have
	// listed its reports already, never absorbs it.
	Revision string `json:"revision" river:"unique"`
	// PlanStudy is set by a trigger that moved the Book's Reading position, so
	// the plan runs after the anchor it must read. A push at the stored position
	// leaves it false.
	PlanStudy bool `json:"plan_study,omitempty"`
	// CatchUp retries a report from the Book's current generated classical
	// Library file that anchored only to its unit, which happens when the file's
	// bytes were missing. Only the startup catch-up sets it.
	CatchUp bool `json:"catch_up,omitempty" river:"unique"`
}

func (PositionAnchorArgs) Kind() string { return "resolve_position_anchors" }

// InsertOpts makes the anchoring unique per Book and revision while it waits or
// runs, so a burst of identical triggers is one job; each new report is a job of
// its own, which is harmless as the job is idempotent.
func (PositionAnchorArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: PositionAnchorQueue, MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveJobStates}}
}

// PositionAnchorWorker anchors a Book's Position reports. It is idempotent: a
// report whose anchor is for the current analysis is left alone, and a retry after a failure
// repeats only what was not stored.
type PositionAnchorWorker struct {
	river.WorkerDefaults[PositionAnchorArgs]
	Store positionAnchorStore
	Files libraryFileReader
	// clock reports the time the anchoring stamps each stored anchor's
	// resolved_at with and the Study planner trigger it queues. The server sets
	// it to the wall clock; a test sets a fixed clock so it can assert the
	// time-dependent output. It is required, so only NewPositionAnchorWorker
	// sets it.
	clock func() time.Time
}

// NewPositionAnchorWorker returns the Position anchoring worker over the store,
// the Library file store a generated classical file's bytes are read from,
// and the clock it stamps anchors and planner triggers with.
func NewPositionAnchorWorker(store positionAnchorStore, files libraryFileReader, clock func() time.Time) *PositionAnchorWorker {
	return &PositionAnchorWorker{Store: store, Files: files, clock: clock}
}

// positionAnchorStore is the persistence Position anchoring needs: the
// anchoring on the worker's pool transaction and the reconciliation read that
// schedules it.
type positionAnchorStore interface {
	planningTriggerStore

	ResolveBookPositionAnchorsWithPlanning(ctx context.Context, owner, book string, catchUp bool, now time.Time, locators persistence.PositionAnchoringLocators, enqueue persistence.StudyPlanningEnqueuer) error
	ListBooksWithReportsToAnchor(ctx context.Context) ([]persistence.PositionAnchorTarget, error)
}

// libraryFileReader reads a generated classical Book's Library file bytes.
type libraryFileReader interface {
	Read(ctx context.Context, sha string) ([]byte, error)
}

func (w *PositionAnchorWorker) Work(ctx context.Context, job *river.Job[PositionAnchorArgs]) error {
	var enqueue persistence.StudyPlanningEnqueuer
	if job.Args.PlanStudy {
		// The plan is inserted after the anchors, in the same transaction, so it
		// never runs before the position it must read (spec #3261).
		enqueue = func(ctx context.Context, tx pgx.Tx, owner, language string) error {
			return study.EnqueueCoalescedPlanningTx(ctx, w.Store, tx, owner, language, w.clock)
		}
	}
	return w.Store.ResolveBookPositionAnchorsWithPlanning(ctx, job.Args.OwnerID, job.Args.BookID, job.Args.CatchUp, w.clock(), w.locators(), enqueue)
}

// locators are how the job reads a report's file: the EPUB locator, the
// classical locator over a generated file's bytes, and the Library file store
// those bytes come from. A worker with no store leaves a classical Book's
// reports at unit precision.
func (w *PositionAnchorWorker) locators() persistence.PositionAnchoringLocators {
	return persistence.PositionAnchoringLocators{
		Place:           epub.PlacePosition,
		PlaceClassical:  epub.PlaceClassicalPosition,
		ReadLibraryFile: w.Files.Read,
	}
}

// AddPositionAnchorWorker registers the Position anchoring worker with the
// Library file store a generated classical file's bytes are read from and the
// clock its anchors are stamped with and its planner trigger reads, and
// returns it. The server passes the wall clock; a test passes a fixed one.
func AddPositionAnchorWorker(workers *river.Workers, store analysisStore, files libraryFileReader, clock func() time.Time) *PositionAnchorWorker {
	worker := NewPositionAnchorWorker(store, files, clock)
	if err := river.AddWorkerSafely(workers, worker); err != nil {
		log.Printf("mouseion: register position anchor worker: %v", err)
	}
	return worker
}

// positionAnchorInserter is the insert-only River client that queues the
// anchoring from inside another transaction. It has no workers.
var positionAnchorInserter = sync.OnceValues(func() (*river.Client[pgx.Tx], error) {
	return river.NewClient(riverpgxv5.New(nil), &river.Config{})
})

// EnqueuePositionAnchorsTx queues the anchoring of the Book's Position reports
// in the caller's transaction, when it has any without an anchor against its
// current analysis. A push calls it after the report it adds; planStudy tells
// the anchoring job whether a placed anchor should queue Study planning.
func EnqueuePositionAnchorsTx(ctx context.Context, tx pgx.Tx, owner, book string, planStudy bool) error {
	target, pending, err := persistence.BookPositionAnchorTargetTx(ctx, tx, owner, book)
	if err != nil || !pending {
		return err
	}
	client, err := positionAnchorInserter()
	if err != nil {
		return fmt.Errorf("create position anchor inserter: %w", err)
	}
	if _, err := client.InsertTx(ctx, tx, PositionAnchorArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision, PlanStudy: planStudy}, nil); err != nil {
		return fmt.Errorf("enqueue position anchoring for Book %s: %w", book, err)
	}
	return nil
}

// EnqueueMissingPositionAnchors queues the anchoring of every Book with a report
// that has no anchor, or with one from its current generated classical Library
// file that names only its unit. It catches up what no hook queued: an enqueue
// lost to a crash, reports that arrived before the Book was analysed, and a file
// whose bytes were missing when the report was anchored. Repeating it is safe.
func (s *Service) EnqueueMissingPositionAnchors(ctx context.Context) error {
	if s == nil || s.store == nil || s.client == nil {
		return errors.New("analysis: position anchor service is not configured")
	}
	targets, err := s.store.ListBooksWithReportsToAnchor(ctx)
	if err != nil {
		return err
	}
	jobs := make([]catchUpJob, 0, len(targets))
	for _, target := range targets {
		jobs = append(jobs, catchUpJob{bookID: target.BookID, args: PositionAnchorArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision, PlanStudy: true, CatchUp: true}})
	}
	return s.enqueueCatchUp(ctx, "position anchoring", jobs)
}
