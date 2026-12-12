package domain

import (
	"errors"
	"time"
)

// AnalysisJobState is River's job-state vocabulary expressed without River, so
// the analysis value types below can live in domain (ADR 0091 §1). Analysis
// converts between this type and River's job state at its boundary.
type AnalysisJobState string

const (
	AnalysisJobStateAvailable AnalysisJobState = "available"
	AnalysisJobStateCancelled AnalysisJobState = "cancelled"
	AnalysisJobStateCompleted AnalysisJobState = "completed"
	AnalysisJobStateDiscarded AnalysisJobState = "discarded"
	AnalysisJobStatePending   AnalysisJobState = "pending"
	AnalysisJobStateRetryable AnalysisJobState = "retryable"
	AnalysisJobStateRunning   AnalysisJobState = "running"
	AnalysisJobStateScheduled AnalysisJobState = "scheduled"
)

// ErrAnalysisJobNotFound refuses a status read for an analysis job the owner
// does not have. It is also returned when a submission's Book or source is
// missing (admitToReadBookAnalysis and loadSubmissionInputs in
// internal/analysis).
var ErrAnalysisJobNotFound = errors.New("analysis job: not found")

// AnalysisJobHandle identifies one analysis job submission.
type AnalysisJobHandle struct {
	ID, DisplayNumber int64
	RunID             string
	JobID             int64
}

// AnalysisJobStatus is the live projection of one analysis job.
type AnalysisJobStatus struct {
	ID               int64
	DisplayNumber    int64
	SourceMaterialID string
	State            AnalysisJobState
	Progress         int
	Error            string
	FailureCode      BookPreparationCode
	CorpusID         string
	Attempt          int
	CreatedAt        time.Time
	FinalizedAt      *time.Time
	RunID            string
	Lifecycle        JobLifecycleState
	Stage            BookPreparationStage
	AttemptCount     int
}

// CompletedAnalysis is the immutable, book-bound result used by the learner
// result page. It is deliberately resolved by analysis-run identity rather
// than by a mutable book-level latest projection.
type CompletedAnalysis struct {
	RunID            string
	OwnerID          string
	SourceMaterialID string
	SnapshotID       string
	AnalyzerName     string
	AnalyzerVersion  string
	ConfigIdentity   string
	CompletedAt      *time.Time
	JobID            int64
	DisplayNumber    int64
	Source           SourceMaterial
	Corpus           Corpus
	Artifact         NormalizedArtifact
}

// EPUBAcquisitionHandle reports the one live job a submission found or inserted.
type EPUBAcquisitionHandle struct {
	JobID int64
}

// ClassicalPreparationHandle reports the outcome of one submission. Complete
// means the published analysis already matches the current definition.
type ClassicalPreparationHandle struct {
	JobID    int64
	Queued   bool
	Complete bool
	// Terminal reports a current source refusal that must not be retried until
	// a newer definition revision arrives.
	Terminal bool
}

// ClassicalGenerationHandle reports the outcome of one ensure-once generation
// submission. Queued names the live job, including a duplicate the enqueue
// reused. NotReady means preparation has not finished; Current means the
// current content revision already has a generated file. Either way there is
// nothing to queue.
type ClassicalGenerationHandle struct {
	JobID    int64
	Queued   bool
	NotReady bool
	Current  bool
}
