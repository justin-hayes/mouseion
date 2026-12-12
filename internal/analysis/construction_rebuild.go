package analysis

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/constructions"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// ConstructionRebuildArgs names one analysis run whose Construction occurrences
// are rebuilt from its stored syntax.
type ConstructionRebuildArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	RunID   string `json:"run_id" river:"unique"`
	// DetectorVersion is the version the rebuild targets. A new version is a new
	// unique key, so a bump queues work even when an older job was retained.
	DetectorVersion int `json:"detector_version" river:"unique"`
}

func (ConstructionRebuildArgs) Kind() string { return "rebuild_construction_occurrences" }

// InsertOpts makes a queued rebuild of one owner's run unique, so repeated
// startup scans never queue it twice while it is waiting or running.
func (ConstructionRebuildArgs) InsertOpts() river.InsertOpts {
	// Finished jobs are not part of the key: only waiting or running work dedupes.
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning,
		rivertype.JobStateRetryable, rivertype.JobStateScheduled,
	}}}
}

// ConstructionRebuildWorker rebuilds one run's Construction occurrences after a
// detector-version bump. It changes nothing but construction_occurrences and
// construction_run_markers: the frozen parse, Browse counts, decks and decisions
// are never read for writing.
type ConstructionRebuildWorker struct {
	river.WorkerDefaults[ConstructionRebuildArgs]
	Pool  *pgxpool.Pool
	store analysisStore
}

// AddConstructionRebuildWorker registers the Construction rebuild worker over
// the store the composition root opened.
func AddConstructionRebuildWorker(workers *river.Workers, store analysisStore) *ConstructionRebuildWorker {
	worker := &ConstructionRebuildWorker{store: store}
	river.AddWorker(workers, worker)
	return worker
}

// constructionRebuildStore is the persistence the Construction rebuild needs:
// the row-locking read and the reconciliation list, both inside the caller's
// transaction. The rebuild still begins, commits and rolls back its own
// transaction.
type constructionRebuildStore interface {
	ConstructionRebuildVersionTx(ctx context.Context, tx pgx.Tx, owner, run string) (version int, eligible bool, err error)
	ListConstructionRebuildTargetsTx(ctx context.Context, tx pgx.Tx, detectorVersion int) ([]persistence.ConstructionRebuildTarget, error)
}

// analysisStore returns the store the worker uses: the one the composition root
// supplied, or a store over Pool when a test constructs the worker directly.
func (w *ConstructionRebuildWorker) analysisStore() analysisStore {
	if w.store != nil {
		return w.store
	}
	return persistence.NewStore(w.Pool)
}

func (w *ConstructionRebuildWorker) Work(ctx context.Context, job *river.Job[ConstructionRebuildArgs]) (err error) {
	a := job.Args
	store := w.analysisStore()
	tx, err := store.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Construction rebuild: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	version, eligible, err := store.ConstructionRebuildVersionTx(ctx, tx, a.OwnerID, a.RunID)
	if err != nil {
		return err
	}
	if !eligible {
		return nil // the run is gone, unfinished, or stores no AGDT syntax
	}
	if version >= constructions.AGDTDetectorVersion {
		return nil // already current: a repeat changes nothing
	}
	if err = persistence.BuildConstructionOccurrencesTx(ctx, tx, a.OwnerID, a.RunID); err != nil {
		return fmt.Errorf("rebuild Construction occurrences: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("publish rebuilt Construction occurrences: %w", err)
	}
	return nil
}

// EnqueueMissingConstructionRebuilds places one durable job per completed
// native_agdt run, of any owner and whether current, pinned or superseded,
// whose marker is missing or older than the shipped detector version. The
// uniqueness fields make startup reconciliation safe to repeat.
func (s *Service) EnqueueMissingConstructionRebuilds(ctx context.Context) (err error) {
	if s == nil || s.store == nil || s.client == nil {
		return errors.New("analysis: Construction rebuild service is not configured")
	}
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Construction rebuild scheduling: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	targets, err := s.store.ListConstructionRebuildTargetsTx(ctx, tx, constructions.AGDTDetectorVersion)
	if err != nil {
		return err
	}
	for _, target := range targets {
		a := ConstructionRebuildArgs{OwnerID: target.OwnerID, RunID: target.RunID, DetectorVersion: constructions.AGDTDetectorVersion}
		if _, err = s.client.InsertTx(ctx, tx, a, &river.InsertOpts{Queue: ClassicalPreparationQueue, MaxAttempts: 10}); err != nil {
			return fmt.Errorf("enqueue Construction rebuild for run %s: %w", a.RunID, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Construction rebuild scheduling: %w", err)
	}
	return nil
}
