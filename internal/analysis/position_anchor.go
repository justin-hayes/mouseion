package analysis

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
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
}

func (PositionAnchorArgs) Kind() string { return "resolve_position_anchors" }

// InsertOpts makes the anchoring unique per Book and revision while it waits or
// runs, so a burst of identical triggers is one job; each new report is a job of
// its own, which is harmless as the job is idempotent.
func (PositionAnchorArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: PositionAnchorQueue, MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveJobStates}}
}

// PositionAnchorWorker anchors a Book's Position reports. It is idempotent: a
// report that already has an anchor is left alone, and a retry after a failure
// repeats only what was not stored.
type PositionAnchorWorker struct {
	river.WorkerDefaults[PositionAnchorArgs]
	Pool *pgxpool.Pool
}

func (w *PositionAnchorWorker) Work(ctx context.Context, job *river.Job[PositionAnchorArgs]) error {
	return persistence.ResolveBookPositionAnchors(ctx, w.Pool, job.Args.OwnerID, job.Args.BookID, time.Now(), epub.PlacePosition)
}

// positionAnchorInserter is the insert-only River client that queues the
// anchoring from inside another transaction. It has no workers.
var positionAnchorInserter = sync.OnceValues(func() (*river.Client[pgx.Tx], error) {
	return river.NewClient(riverpgxv5.New(nil), &river.Config{})
})

// EnqueuePositionAnchorsTx queues the anchoring of the Book's Position reports
// in the caller's transaction, when it has any without an anchor against its
// current analysis. A push calls it after the report it adds.
func EnqueuePositionAnchorsTx(ctx context.Context, tx pgx.Tx, owner, book string) error {
	target, pending, err := persistence.BookPositionAnchorTargetTx(ctx, tx, owner, book)
	if err != nil || !pending {
		return err
	}
	client, err := positionAnchorInserter()
	if err != nil {
		return fmt.Errorf("create position anchor inserter: %w", err)
	}
	if _, err := client.InsertTx(ctx, tx, PositionAnchorArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision}, nil); err != nil {
		return fmt.Errorf("enqueue position anchoring for Book %s: %w", book, err)
	}
	return nil
}

// EnqueueMissingPositionAnchors queues the anchoring of every Book with a report
// that has no anchor against its current analysis. It catches up what no hook
// queued: an enqueue lost to a crash, or reports that arrived before the Book was
// analysed. Repeating it is safe.
func (s *Service) EnqueueMissingPositionAnchors(ctx context.Context) (err error) {
	if s == nil || s.pool == nil || s.client == nil {
		return errors.New("analysis: position anchor service is not configured")
	}
	targets, err := persistence.ListBooksWithReportsToAnchor(ctx, s.pool)
	if err != nil || len(targets) == 0 {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin position anchor scheduling: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	for _, target := range targets {
		if _, err := s.client.InsertTx(ctx, tx, PositionAnchorArgs{OwnerID: target.OwnerID, BookID: target.BookID, Revision: target.Revision}, nil); err != nil {
			return fmt.Errorf("enqueue position anchoring for Book %s: %w", target.BookID, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit position anchor scheduling: %w", err)
	}
	return nil
}
