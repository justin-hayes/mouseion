package analysis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
)

type BrowseCountsRebuildArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	BookID  string `json:"book_id" river:"unique"`
	RunID   string `json:"run_id" river:"unique"`
	// DecisionRevision is the occurrence-decision revision the rebuild was
	// queued for. It only keys uniqueness: the worker always builds from the
	// current decisions. A new decision is a new key, so it is never absorbed
	// by a job that is still marked running but may already have published.
	DecisionRevision string `json:"decision_revision" river:"unique"`
}

func (BrowseCountsRebuildArgs) Kind() string { return "rebuild_vocabulary_browse_counts" }

// InsertOpts makes a queued rebuild unique per Book, run and decision revision
// while it is waiting or running. Finished jobs are not part of the key, so a
// retained completed or discarded job never blocks a later rebuild.
func (BrowseCountsRebuildArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveJobStates}}
}

type BrowseCountsRebuildWorker struct {
	river.WorkerDefaults[BrowseCountsRebuildArgs]
	store browseCountStore
	// clock stamps the Study planner trigger the rebuild queues. The server
	// sets it to the wall clock; a test may fix it. It is required, so only
	// newBrowseCountsRebuildWorker sets it.
	clock func() time.Time
}

// newBrowseCountsRebuildWorker returns the Browse count rebuild worker over the
// store and the clock its planner trigger reads.
func newBrowseCountsRebuildWorker(store browseCountStore, clock func() time.Time) *BrowseCountsRebuildWorker {
	return &BrowseCountsRebuildWorker{store: store, clock: clock}
}

// AddBrowseCountsWorker registers the Browse count rebuild worker over the
// store the composition root opened and the clock its planner trigger reads.
func AddBrowseCountsWorker(workers *river.Workers, store browseCountStore, clock func() time.Time) *BrowseCountsRebuildWorker {
	worker := newBrowseCountsRebuildWorker(store, clock)
	river.AddWorker(workers, worker)
	return worker
}

// browseCountStore is the persistence the Browse count rebuild needs: the
// analysis it builds from, the identity fence, and the readiness reads that
// schedule a rebuild. The worker still begins, commits and rolls back its own
// transaction.
type browseCountStore interface {
	Begin(ctx context.Context) (pgx.Tx, error)

	LoadBrowseCountAnalysisTx(ctx context.Context, tx pgx.Tx, owner, book, run string) (persistence.BrowseCountAnalysis, error)
	BrowseCountIdentityIsCurrentTx(ctx context.Context, tx pgx.Tx, owner, book, run, corpus string) (bool, error)
	ListBrowseCountRebuildTargetsTx(ctx context.Context, tx pgx.Tx) ([]persistence.BrowseCountRebuildTarget, error)
	BrowseCountCurrentRunTx(ctx context.Context, tx pgx.Tx, owner, book string) (string, error)
	BrowseCountsAreReadyTx(ctx context.Context, tx pgx.Tx, owner, book string) (bool, error)
	BrowseCountIdiomCountsAreReadyTx(ctx context.Context, tx pgx.Tx, owner, book string) (bool, error)
}

func (w *BrowseCountsRebuildWorker) Work(ctx context.Context, job *river.Job[BrowseCountsRebuildArgs]) (err error) {
	a := job.Args
	store := w.store
	tx, err := store.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Browse count rebuild: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	analysis, err := store.LoadBrowseCountAnalysisTx(ctx, tx, a.OwnerID, a.BookID, a.RunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the queued projection became obsolete before it started
	}
	if err != nil {
		return err
	}
	if err := persistence.BuildVocabularyBrowseCountsTx(ctx, tx, a.OwnerID, a.BookID, analysis.SourceMaterialID, analysis.AnalysisRunID, analysis.CorpusID, analysis.Language); err != nil {
		return err
	}
	stillCurrent, err := store.BrowseCountIdentityIsCurrentTx(ctx, tx, a.OwnerID, a.BookID, analysis.AnalysisRunID, analysis.CorpusID)
	if err != nil {
		return err
	}
	if !stillCurrent {
		return nil // rollback the candidate; a later reconciliation queues the current identity
	}
	if err := study.EnqueuePlanningTx(ctx, tx, a.OwnerID, analysis.Language, w.clock); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("publish rebuilt Browse counts: %w", err)
	}
	return nil
}

// EnqueueMissingBrowseCountRebuilds places one durable job per current Book
// analysis whose exact projection is not ready. The uniqueness fields make
// startup reconciliation safe to repeat.
func (s *Service) EnqueueMissingBrowseCountRebuilds(ctx context.Context) (err error) {
	if s == nil || s.store == nil || s.client == nil {
		return errors.New("analysis: Browse rebuild service is not configured")
	}
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Browse rebuild scheduling: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	targets, err := s.store.ListBrowseCountRebuildTargetsTx(ctx, tx)
	if err != nil {
		return err
	}
	for _, a := range targets {
		if err := s.insertBrowseCountRebuild(ctx, tx, BrowseCountsRebuildArgs{OwnerID: a.OwnerID, BookID: a.BookID, RunID: a.AnalysisRunID}); err != nil {
			return err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Browse rebuild scheduling: %w", err)
	}
	return nil
}

// EnqueueBrowseCountRebuild schedules the exact current analysis for a Book.
// It is used after an occurrence decision invalidates that Book's readiness.
func (s *Service) EnqueueBrowseCountRebuild(ctx context.Context, ownerID, bookID string) (err error) {
	if s == nil || s.store == nil || s.client == nil {
		return errors.New("analysis: Browse rebuild service is not configured")
	}
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Browse rebuild scheduling: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	runID, err := s.store.BrowseCountCurrentRunTx(ctx, tx, ownerID, bookID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	ready, err := s.store.BrowseCountsAreReadyTx(ctx, tx, ownerID, bookID)
	if err != nil {
		return err
	}
	if !ready {
		if err := s.insertBrowseCountRebuild(ctx, tx, BrowseCountsRebuildArgs{OwnerID: ownerID, BookID: bookID, RunID: runID}); err != nil {
			return err
		}
	}
	// An Idiom match can follow a decision even when the Browse counts need no
	// rebuild, so its rebuild is queued whenever its counts are not ready.
	idiomReady, err := s.store.BrowseCountIdiomCountsAreReadyTx(ctx, tx, ownerID, bookID)
	if err != nil {
		return err
	}
	if !idiomReady {
		if err := EnqueueIdiomCountsTx(ctx, tx, ownerID, bookID, runID); err != nil {
			return err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Browse rebuild scheduling: %w", err)
	}
	return nil
}

// insertBrowseCountRebuild stamps the run's current decision revision on args
// and queues it; an identical waiting or running rebuild absorbs the insert.
func (s *Service) insertBrowseCountRebuild(ctx context.Context, tx pgx.Tx, a BrowseCountsRebuildArgs) error {
	revision, err := persistence.BrowseCountDecisionRevision(ctx, tx, a.OwnerID, a.BookID, a.RunID)
	if err != nil {
		return fmt.Errorf("read decision revision for Browse rebuild of Book %s: %w", a.BookID, err)
	}
	a.DecisionRevision = revision
	if _, err := s.client.InsertTx(ctx, tx, a, &river.InsertOpts{Queue: Queue, MaxAttempts: 10}); err != nil {
		return fmt.Errorf("enqueue Browse rebuild for Book %s: %w", a.BookID, err)
	}
	return nil
}
