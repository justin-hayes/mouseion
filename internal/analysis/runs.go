package analysis

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
)

// analysisRunStore is the persistence analysis run submission, status and
// control need: every statement the service runs for a run, its attempts and
// its processing history. The service still owns the transaction and the River
// enqueue. *persistence.PostgresStore satisfies it.
type analysisRunStore interface { //nolint:interfacebloat // one seam over the run lifecycle this ticket converts
	// BeginReadOnly opens the repeatable-read, read-only snapshot a status read
	// uses across its several statements.
	BeginReadOnly(ctx context.Context) (pgx.Tx, error)

	LockOwnerAnalysisTx(ctx context.Context, tx pgx.Tx, owner string) error
	AdmitBookForAnalysisTx(ctx context.Context, tx pgx.Tx, owner, bookID string) error
	AnalysisSubmissionInputsTx(ctx context.Context, tx pgx.Tx, owner, sourceID string) (persistence.AnalysisSubmissionInputs, error)
	AnalysisRunForSubmissionTx(ctx context.Context, tx pgx.Tx, owner string, identity persistence.NewAnalysisRun) (persistence.AnalysisRunMatch, error)
	AnalysisRunHandleTx(ctx context.Context, tx pgx.Tx, owner, runID string) (persistence.AnalysisRunHandle, error)
	LiveAttemptJobTx(ctx context.Context, tx pgx.Tx, kind, runID string) (int64, error)
	LockAnalysisRunStateTx(ctx context.Context, tx pgx.Tx, owner, runID string) (string, error)
	FailAnalysisRunTx(ctx context.Context, tx pgx.Tx, owner, runID, failureCode string) error
	FailOpenAnalysisAttemptsTx(ctx context.Context, tx pgx.Tx, runID, failureCode string) error
	IncrementAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, runID string) (int, error)
	InsertAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, attempt persistence.AnalysisAttempt) error
	AnalysisRunStateTx(ctx context.Context, tx pgx.Tx, owner, runID string) (persistence.AnalysisRunState, error)
	AnalysisRunAttemptFinalizedAtTx(ctx context.Context, tx pgx.Tx, runID string, attemptNumber int) (*time.Time, error)
	AnalysisJobStatusRowTx(ctx context.Context, tx pgx.Tx, owner string, riverJobID int64) (persistence.AnalysisJobStatusRow, error)
	GetCompletedAnalysis(ctx context.Context, owner, sourceID, runID string) (domain.CompletedAnalysis, error)
	GetCorpus(ctx context.Context, owner, id string) (domain.Corpus, error)
	LiveFinalizationAttemptTx(ctx context.Context, tx pgx.Tx, runID string) (int64, error)
	CancelAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, runID string, riverJobID int64) error
	CancelAnalysisRunTx(ctx context.Context, tx pgx.Tx, owner, runID string) (bool, error)
	CancelOpenAnalysisAttemptsTx(ctx context.Context, tx pgx.Tx, runID string) error
	ResetAnalysisRunQueuedTx(ctx context.Context, tx pgx.Tx, owner, runID string) error
	RecordAnalysisRequeuedHistoryTx(ctx context.Context, tx pgx.Tx, owner string, details []byte) error
	CreateAnalysisRunTx(ctx context.Context, tx pgx.Tx, run persistence.NewAnalysisRun) (string, error)
	CreateAnalysisJobTx(ctx context.Context, tx pgx.Tx, job persistence.NewAnalysisJob) (int64, error)
	LiveAnalysisJobIDTx(ctx context.Context, tx pgx.Tx, kind, owner, runID string) (int64, error)
	LiveAnalysisJobID(ctx context.Context, kind, owner, runID string) (int64, error)
	AnalysisRunArgumentsTx(ctx context.Context, tx pgx.Tx, owner, runID string) (persistence.AnalysisRunArguments, error)
}
