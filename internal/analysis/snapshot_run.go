package analysis

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/persistence"
)

// snapshotRunStore is the persistence the snapshot analysis run lifecycle
// needs: beginning a run, ensuring its attempt, recording a failure, failing an
// orphaned running run, completing it, and reading the snapshot units and their
// text. The worker still begins, commits and rolls back its own transactions
// and enqueues its River jobs; a method that must share one of those
// transactions takes it and carries the Tx suffix. The interface is split by
// step so no block grows past a readable width.
type snapshotRunStore interface {
	snapshotRunStateStore
	snapshotRunAttemptStore
	snapshotRunCompletionStore
	snapshotUnitStore
}

// snapshotRunStateStore begins a run and records its progress and failure.
type snapshotRunStateStore interface {
	MarkAnalysisRunRunning(ctx context.Context, owner, runID string) error
	MarkAnalysisRunAttemptRunning(ctx context.Context, runID string, riverJobID int64) error
	AnalysisRunState(ctx context.Context, owner, runID string) (string, error)
	RecordAnalysisAttemptFailure(ctx context.Context, runID string, riverJobID int64, failureCode string) error
	InsertAnalysisFailureHistory(ctx context.Context, owner string, details []byte) error
	RecordAnalysisRunFailure(ctx context.Context, owner, runID, failureCode string) error
	AnalysisRunMatchesCurrentRevision(ctx context.Context, owner, runID, sourceID, contentRevisionID, snapshotID, contentDigest string) (bool, error)
	SetAnalysisJobProgress(ctx context.Context, owner, runID string, progress int) error
}

// snapshotRunAttemptStore ensures a run has one live attempt, or fails a run
// that lost its River work.
type snapshotRunAttemptStore interface {
	LockAnalysisRunStateByIDTx(ctx context.Context, tx pgx.Tx, runID string) (string, error)
	FailRunningAnalysisRunTx(ctx context.Context, tx pgx.Tx, runID, failureCode string) error
	FailOpenAnalysisRunAttemptsTx(ctx context.Context, tx pgx.Tx, runID, failureCode string) error
	IncrementAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, runID string) (int, error)
	InsertAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, runID, owner, sourceID string, attempt int, riverJobID int64) error
	LiveAnalysisAttemptJobIDTx(ctx context.Context, tx pgx.Tx, kind, runID string) (int64, bool, error)
}

// snapshotRunCompletionStore completes a run and takes the publication locks in
// the caller's transaction.
type snapshotRunCompletionStore interface {
	LockAnalysisRunStateTx(ctx context.Context, tx pgx.Tx, owner, runID string) (string, error)
	FailOrphanedAnalysisRunTx(ctx context.Context, tx pgx.Tx, owner, runID, failureCode string) error
	InsertAnalysisCompleteHistoryTx(ctx context.Context, tx pgx.Tx, owner, corpusID string, details []byte) error
	CompleteAnalysisRunTx(ctx context.Context, tx pgx.Tx, owner, runID, corpusID, nativeTagScheme string, namedEntityLabels []string) error
	CompleteAnalysisJobTx(ctx context.Context, tx pgx.Tx, owner, runID, corpusID string) error
	LockAnalysisPublicationBookTx(ctx context.Context, tx pgx.Tx, owner, sourceID string) (string, bool, error)
}

// snapshotUnitStore reads the units of the exact snapshot and content revision
// the analyzer runs on.
type snapshotUnitStore interface {
	ListSnapshotUnits(ctx context.Context, owner, sourceID, contentRevisionID, snapshotID string) ([]persistence.SnapshotUnit, error)
	ListSnapshotUnitsTx(ctx context.Context, tx pgx.Tx, owner, sourceID, contentRevisionID, snapshotID string) ([]persistence.SnapshotUnit, error)
	ListSnapshotUnitsWithoutText(ctx context.Context, owner, sourceID, contentRevisionID, snapshotID string) ([]persistence.SnapshotUnit, error)
	SnapshotHasGutenbergHeader(ctx context.Context, owner, sourceID, contentRevisionID, snapshotID string) (bool, error)
}
