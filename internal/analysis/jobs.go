// Package analysis implements the durable, owner-scoped analysis job API.
package analysis

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/jobqueue"
	"github.com/justin-hayes/mouseion/internal/jobstop"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/selection"
	"github.com/justin-hayes/mouseion/internal/sourcecheck"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

const (
	Queue             = "analysis"
	jobTimeoutEnv     = "MOUSEION_ANALYSIS_JOB_TIMEOUT"
	defaultJobTimeout = 30 * time.Minute
)

var ErrDependencyParsingUnavailable = errors.New("NLP service is misconfigured: dependency parsing is unavailable")

type JobArgs struct {
	RunID             string `json:"run_id,omitempty" river:"unique"`
	Attempt           int    `json:"attempt,omitempty"`
	OwnerID           string `json:"owner_id" river:"unique"`
	SourceMaterialID  string `json:"source_material_id"`
	ContentHash       string `json:"content_hash" river:"unique"`
	Language          string `json:"language"`
	Text              string `json:"text"`
	SourceIdentifier  string `json:"source_identifier"`
	Title             string `json:"title"`
	AnalysisIdentity  string `json:"analysis_identity,omitempty" river:"unique"`
	ContentRevisionID string `json:"content_revision_id,omitempty"`
	SnapshotID        string `json:"snapshot_id,omitempty"`
	AnalyzerName      string `json:"analyzer_name,omitempty"`
	AnalyzerVersion   string `json:"analyzer_version,omitempty"`
	ConfigIdentity    string `json:"config_identity,omitempty"`
}

func (JobArgs) Kind() string { return "analyze_corpus" }

const (
	snapshotAnalyzerName = "mouseion-snapshot-analyzer"
	// Version 3 identifies lemma-boundary cleanup so an existing immutable run
	// is not silently reused after normalization.
	snapshotAnalyzerVersion = "3"
	snapshotConfigIdentity  = "selection-default-v1"
	mainTextConfigIdentity  = "selection-maintext-landmarks-v1"
	// distributorConfigIdentity identifies a run whose scope excludes Project
	// Gutenberg Distributor text (ADR 0108).
	distributorConfigIdentity = "selection-distributor-gutenberg-v1"
	// mainTextDistributorConfigIdentity identifies a run where landmark and
	// Distributor rules both exclude something.
	mainTextDistributorConfigIdentity = "selection-maintext-landmarks-distributor-gutenberg-v1"
	// conventionConfigIdentity identifies a run where a recognised Markup
	// convention's Ancillary text declaration excludes something (ADR 0203 §5).
	conventionConfigIdentity = "selection-convention-v1"
	// mainTextConventionConfigIdentity identifies a run where landmark and
	// convention Ancillary rules both exclude something.
	mainTextConventionConfigIdentity = "selection-maintext-landmarks-convention-v1"
	// conventionDistributorConfigIdentity identifies a run where convention
	// Ancillary and Distributor rules both exclude something.
	conventionDistributorConfigIdentity = "selection-convention-distributor-gutenberg-v1"
	// mainTextConventionDistributorConfigIdentity identifies a run where
	// landmark, convention Ancillary and Distributor rules all exclude
	// something.
	mainTextConventionDistributorConfigIdentity = "selection-maintext-landmarks-convention-distributor-gutenberg-v1"
)

type Service struct {
	pool                     *pgxpool.Pool
	store                    analysisStore
	client                   riverClient
	acquisitionInserter      jobInserter
	findLiveJob              func(context.Context, string, string) (int64, error)
	capabilities             analyzer.CapabilityProvider
	classicalStore           ClassicalPreparationStore
	classicalGenerationStore ClassicalGenerationSubmissionStore
}

type riverClient interface {
	InsertTx(context.Context, pgx.Tx, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error)
	JobGet(context.Context, int64) (*rivertype.JobRow, error)
	JobCancel(context.Context, int64) (*rivertype.JobRow, error)
}

// jobInserter is the River enqueue seam the service and the classical
// preparation worker share to start a separate job.
type jobInserter interface {
	Insert(context.Context, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

func (s *Service) ensureAttemptTx(ctx context.Context, tx pgx.Tx, args JobArgs, runID string, failOrphaned bool) (int64, error) {
	riverJobID, err := s.store.LiveAttemptJobTx(ctx, tx, (JobArgs{}).Kind(), runID)
	if err == nil {
		return riverJobID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	stored, err := s.store.LockAnalysisRunStateTx(ctx, tx, args.OwnerID, runID)
	if err != nil {
		return 0, err
	}
	state, err := domain.ParseJobLifecycleState(stored)
	if err != nil {
		return 0, err
	}
	if state != domain.JobLifecycleQueued && state != domain.JobLifecycleCompleted {
		return 0, s.failOrphanedAnalysisAttempt(ctx, tx, args.OwnerID, runID, state == domain.JobLifecycleRunning && failOrphaned)
	}
	attempt, err := s.store.IncrementAnalysisRunAttemptTx(ctx, tx, runID)
	if err != nil {
		return 0, err
	}
	args.RunID, args.Attempt = runID, attempt
	inserted, err := s.client.InsertTx(ctx, tx, args, &river.InsertOpts{Queue: Queue, MaxAttempts: 1})
	if err != nil {
		return 0, err
	}
	if err := s.store.InsertAnalysisRunAttemptTx(ctx, tx, persistence.AnalysisAttempt{
		RunID: runID, OwnerID: args.OwnerID, SourceMaterialID: args.SourceMaterialID,
		AttemptNumber: attempt, RiverJobID: inserted.Job.ID,
	}); err != nil {
		return 0, err
	}
	return inserted.Job.ID, nil
}

// failOrphanedAnalysisAttempt fails a running run whose River work is gone when
// the caller asked to fail orphaned attempts, and its open attempts with it.
func (s *Service) failOrphanedAnalysisAttempt(ctx context.Context, tx pgx.Tx, owner, runID string, fail bool) error {
	if !fail {
		return nil
	}
	if err := s.store.FailAnalysisRunTx(ctx, tx, owner, runID, string(domain.BookPreparationCodeAnalysisInterrupted)); err != nil {
		return err
	}
	return s.store.FailOpenAnalysisAttemptsTx(ctx, tx, runID, string(domain.BookPreparationCodeAnalysisInterrupted))
}

func (s *Service) retryCompletedPublicationTx(ctx context.Context, tx pgx.Tx, args JobArgs, ownerID, runID string, id, display int64) (domain.AnalysisJobHandle, bool, error) {
	needsPublication, err := s.store.AnalysisNeedsPublicationTx(ctx, tx, ownerID, runID)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	if !needsPublication {
		return domain.AnalysisJobHandle{}, false, nil
	}
	args.RunID = runID
	jobID, err := s.ensureAttemptTx(ctx, tx, args, runID, false)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	return domain.AnalysisJobHandle{ID: id, JobID: jobID, DisplayNumber: display, RunID: runID}, true, nil
}

func NewService(pool *pgxpool.Pool, client riverClient) *Service {
	service := &Service{pool: pool, client: client}
	if pool != nil {
		service.store = persistence.NewStore(pool)
	}
	if inserter, ok := client.(jobInserter); ok {
		service.acquisitionInserter = inserter
	}
	service.findLiveJob = service.liveJobID
	return service
}

// SubmitAnalysis atomically records one snapshot-bound analysis run and inserts
// its River job. The worker reloads the immutable extracted snapshot.
func (s *Service) SubmitAnalysis(ctx context.Context, owner, sourceID string) (result domain.AnalysisJobHandle, err error) {
	return s.submitAnalysis(ctx, owner, "", sourceID)
}

// SubmitReadingBookAnalysis submits an analysis attempt for one of the
// learner's Books. Preparation follows the Book, not the To Read bucket (ADR
// 0153). The Book row lock is shared with current-reading transitions, so the
// check and job insertion linearize with a concurrent start.
func (s *Service) SubmitReadingBookAnalysis(ctx context.Context, owner, bookID, sourceID string) (result domain.AnalysisJobHandle, err error) {
	if strings.TrimSpace(bookID) == "" {
		return domain.AnalysisJobHandle{}, errors.New("analysis Book is required")
	}
	return s.submitAnalysis(ctx, owner, bookID, sourceID)
}

func (s *Service) submitAnalysis(ctx context.Context, owner, bookID, sourceID string) (result domain.AnalysisJobHandle, err error) {
	if s == nil || s.pool == nil || s.client == nil || strings.TrimSpace(owner) == "" || strings.TrimSpace(sourceID) == "" {
		return domain.AnalysisJobHandle{}, errors.New("analysis owner and source are required")
	}
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("begin analysis submission: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err = s.store.LockAnalysisOwnerTx(ctx, tx, owner); err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("lock analysis submission: %w", err)
	}
	if err := admitToReadBookAnalysis(ctx, s.store, tx, owner, bookID); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	args, err := s.loadSubmissionInputs(ctx, tx, owner, bookID, sourceID)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	result, handled, err := s.submitExistingRun(ctx, tx, owner, args, nil)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if !handled {
		result, err = s.createAnalysisRun(ctx, tx, owner, args)
		if err != nil {
			return domain.AnalysisJobHandle{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	return result, nil
}

// loadSubmissionInputs loads the immutable EPUB source and its extracted-unit
// snapshot and resolves the main-text decision into the River job arguments.
func (s *Service) loadSubmissionInputs(ctx context.Context, tx pgx.Tx, owner, bookID, sourceID string) (JobArgs, error) {
	inputs, err := s.store.AnalysisSubmissionInputsTx(ctx, tx, owner, sourceID)
	if err != nil {
		return JobArgs{}, err
	}
	if bookID != "" && inputs.BookID != bookID {
		return JobArgs{}, domain.ErrAnalysisJobNotFound
	}
	if inputs.MediaType != "application/epub+zip" {
		return JobArgs{}, domain.ErrEPUBRequired
	}
	if inputs.ContentRevisionID == "" || inputs.SnapshotID == "" {
		return JobArgs{}, domain.ErrExtractedUnitsUnavailable
	}
	args := JobArgs{
		OwnerID: inputs.OwnerID, SourceMaterialID: inputs.SourceMaterialID, Language: inputs.Language,
		SourceIdentifier: inputs.SourceIdentifier, Title: inputs.Title, ContentHash: inputs.ContentHash,
		ContentRevisionID: inputs.ContentRevisionID, SnapshotID: inputs.SnapshotID,
	}
	allUnits, err := loadSnapshotUnitsTx(ctx, s.store, tx, owner, sourceID, inputs.ContentRevisionID, inputs.SnapshotID)
	if err != nil {
		return JobArgs{}, fmt.Errorf("load extracted EPUB units: %w", err)
	}
	decision := identifyMainText(allUnits)
	args.AnalyzerName, args.AnalyzerVersion = snapshotAnalyzerName, snapshotAnalyzerVersion
	args.ConfigIdentity = snapshotConfigIdentityFor(decision)
	return args, nil
}

// submitExistingRun attaches the submission to the newest run for its snapshot
// identity. The identity includes the exact extracted snapshot, so a source
// structure adoption under the same content revision never reuses the earlier
// snapshot's run. Queued or running runs ensure an attempt; a completed run
// retries publication; a failed or cancelled run is requeued with history. It
// reports handled=false when no run exists, so the caller creates one.
//
// An Analysis update passes its target Analysis pipeline identity: a completed
// run whose artifact records another normalization identity is then not
// reused, so the update creates a new run (ADR 0107). Runs that have not
// completed carry no identity yet and run under the current pipeline, so
// double submit and retry still converge on one run. Ordinary submissions
// pass nil and never start an update.
func (s *Service) submitExistingRun(ctx context.Context, tx pgx.Tx, owner string, args JobArgs, target *domain.AnalysisPipelineIdentity) (domain.AnalysisJobHandle, bool, error) {
	match, err := s.store.AnalysisRunForSubmissionTx(ctx, tx, owner, persistence.NewAnalysisRun{
		ContentRevisionID: args.ContentRevisionID, SnapshotID: args.SnapshotID,
		AnalyzerName: args.AnalyzerName, AnalyzerVersion: args.AnalyzerVersion, ConfigIdentity: args.ConfigIdentity,
	})
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	if !match.Found {
		return domain.AnalysisJobHandle{}, false, nil
	}
	runID := match.RunID
	state, err := domain.ParseJobLifecycleState(match.State)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	if state == domain.JobLifecycleCompleted && target != nil {
		matches, err := s.store.CompletedAnalysisRunMatchesTx(ctx, tx, owner, runID, *target)
		if err != nil || !matches {
			return domain.AnalysisJobHandle{}, false, err
		}
	}
	handle, err := s.store.AnalysisRunHandleTx(ctx, tx, owner, runID)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	id, display := handle.RiverJobID, handle.DisplayNumber
	switch state {
	case domain.JobLifecycleQueued, domain.JobLifecycleRunning:
		return s.resumeOrRequeueExistingRun(ctx, tx, owner, args, runID, state, id, display)
	case domain.JobLifecycleCompleted:
		retry, shouldRetry, retryErr := s.retryCompletedPublicationTx(ctx, tx, args, owner, runID, id, display)
		if retryErr != nil {
			return domain.AnalysisJobHandle{}, false, retryErr
		}
		if shouldRetry {
			return retry, true, nil
		}
	case domain.JobLifecycleFailed, domain.JobLifecycleCancelled:
		return s.requeueExistingRun(ctx, tx, owner, args, runID, state, id, display)
	}
	return domain.AnalysisJobHandle{ID: id, JobID: id, DisplayNumber: display, RunID: runID}, true, nil
}

// resumeOrRequeueExistingRun resumes a queued or running run. A running run
// whose River work was gone has failed its orphaned attempt; it is restarted
// from that failed state, as Retry does.
func (s *Service) resumeOrRequeueExistingRun(ctx context.Context, tx pgx.Tx, owner string, args JobArgs, runID string, state domain.JobLifecycleState, id, display int64) (domain.AnalysisJobHandle, bool, error) {
	resumed, err := s.resumeExistingRun(ctx, tx, args, runID, state)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	if !resumed {
		return s.requeueExistingRun(ctx, tx, owner, args, runID, domain.JobLifecycleFailed, id, display)
	}
	return domain.AnalysisJobHandle{ID: id, JobID: id, DisplayNumber: display, RunID: runID}, true, nil
}

// resumeExistingRun attaches the submission to a queued or running run. A
// queued run resumes in place, with a fresh attempt when its River work is
// gone. A running run with live River work keeps it; one whose work is gone
// fails its orphaned attempt and reports resumed=false so the caller requeues
// it.
func (s *Service) resumeExistingRun(ctx context.Context, tx pgx.Tx, args JobArgs, runID string, state domain.JobLifecycleState) (resumed bool, err error) {
	args.RunID = runID
	jobID, err := s.ensureAttemptTx(ctx, tx, args, runID, state == domain.JobLifecycleRunning)
	if err != nil {
		return false, err
	}
	return state != domain.JobLifecycleRunning || jobID != 0, nil
}

// requeueExistingRun resets a failed or cancelled run to queued, enqueues a
// fresh attempt, and records the retry in operational history.
func (s *Service) requeueExistingRun(ctx context.Context, tx pgx.Tx, owner string, args JobArgs, runID string, state domain.JobLifecycleState, id, display int64) (domain.AnalysisJobHandle, bool, error) {
	if err := s.store.ResetAnalysisRunQueuedTx(ctx, tx, owner, runID); err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	args.RunID = runID
	jobID, err := s.ensureAttemptTx(ctx, tx, args, runID, false)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	details, err := json.Marshal(map[string]any{"run_id": runID, "from": state})
	if err != nil {
		return domain.AnalysisJobHandle{}, false, fmt.Errorf("encode analysis retry history: %w", err)
	}
	if err := s.store.RecordAnalysisRequeuedHistoryTx(ctx, tx, owner, details); err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	return domain.AnalysisJobHandle{ID: id, JobID: jobID, DisplayNumber: display, RunID: runID}, true, nil
}

// createAnalysisRun creates the immutable run for the submission's snapshot,
// enqueues its River job, and records the display handle and first attempt.
func (s *Service) createAnalysisRun(ctx context.Context, tx pgx.Tx, owner string, args JobArgs) (domain.AnalysisJobHandle, error) {
	runID, err := s.store.CreateAnalysisRunTx(ctx, tx, persistence.NewAnalysisRun{
		OwnerID: owner, SourceMaterialID: args.SourceMaterialID, ContentRevisionID: args.ContentRevisionID,
		SnapshotID: args.SnapshotID, AnalyzerName: args.AnalyzerName, AnalyzerVersion: args.AnalyzerVersion,
		ConfigIdentity: args.ConfigIdentity,
	})
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	args.RunID, args.Attempt = runID, 1
	inserted, err := s.client.InsertTx(ctx, tx, args, &river.InsertOpts{Queue: Queue, MaxAttempts: 1})
	if err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("enqueue analysis: %w", err)
	}
	display, err := s.store.CreateAnalysisJobTx(ctx, tx, persistence.NewAnalysisJob{
		RiverJobID: inserted.Job.ID, OwnerID: owner, SourceMaterialID: args.SourceMaterialID,
		ContentHash: args.ContentHash, AnalysisRunID: runID,
	})
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if err := s.store.InsertAnalysisRunAttemptTx(ctx, tx, persistence.AnalysisAttempt{
		RunID: runID, OwnerID: owner, SourceMaterialID: args.SourceMaterialID, AttemptNumber: 1, RiverJobID: inserted.Job.ID,
	}); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	return domain.AnalysisJobHandle{ID: inserted.Job.ID, JobID: inserted.Job.ID, DisplayNumber: display, RunID: runID}, nil
}

// Get reads the handle, its run and the run's attempt from one snapshot, so a
// worker committing between the reads cannot pair an earlier handle progress
// with a later run state.
func (s *Service) Get(ctx context.Context, owner string, id int64) (_ domain.AnalysisJobStatus, err error) {
	tx, err := s.store.BeginReadOnly(ctx)
	if err != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("begin analysis status read: %w", err)
	}
	defer func() {
		if rollbackErr := txcleanup.Rollback(ctx, tx); rollbackErr != nil {
			err = errors.Join(err, rollbackErr)
		}
	}()
	row, err := s.store.AnalysisJobStatusRowTx(ctx, tx, owner, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AnalysisJobStatus{}, domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("get analysis handle: %w", err)
	}
	status := domain.AnalysisJobStatus{
		ID: row.RiverJobID, DisplayNumber: row.DisplayNumber, SourceMaterialID: row.SourceMaterialID,
		Progress: row.Progress, CorpusID: row.CorpusID, CreatedAt: row.CreatedAt,
	}
	runID := row.AnalysisRunID
	if runID == "" {
		return s.legacyJobStatus(ctx, status, id)
	}
	return s.snapshotJobStatus(ctx, tx, owner, status, runID)
}

// analysisRunState is the durable state of one analysis run, read by status,
// cancellation and retry through loadRunState. It carries the run's state,
// failure code, corpus and attempt count, and the latest run attempt when there
// is one.
type analysisRunState struct {
	State        domain.JobLifecycleState
	FailureCode  string
	CorpusID     string
	AttemptCount int
	Attempt      *analysisRunAttempt
}

type analysisRunAttempt struct {
	Number      int
	JobID       int64
	State       domain.JobLifecycleState
	Error       string
	FailureCode string
}

// loadRunState reads the durable state of one analysis run through the store.
// The unlocked read projects what status reports and loads the latest attempt,
// which status resolves against the live River job. The locked read takes the
// run row lock used by cancellation and retry and keeps their existing
// single-column statement, so Attempt stays nil.
func (s *Service) loadRunState(ctx context.Context, tx pgx.Tx, owner, runID string, lock bool) (analysisRunState, error) {
	if lock {
		stored, err := s.store.LockAnalysisRunStateTx(ctx, tx, owner, runID)
		if err != nil {
			return analysisRunState{}, err
		}
		state, err := domain.ParseJobLifecycleState(stored)
		if err != nil {
			return analysisRunState{}, err
		}
		return analysisRunState{State: state}, nil
	}
	stored, err := s.store.AnalysisRunStateTx(ctx, tx, owner, runID)
	if err != nil {
		return analysisRunState{}, err
	}
	state, err := domain.ParseJobLifecycleState(stored.State)
	if err != nil {
		return analysisRunState{}, err
	}
	run := analysisRunState{
		State: state, FailureCode: stored.FailureCode, CorpusID: stored.CorpusID, AttemptCount: stored.AttemptCount,
	}
	if stored.Attempt != nil {
		attemptState, err := domain.ParseJobLifecycleState(stored.Attempt.State)
		if err != nil {
			return analysisRunState{}, err
		}
		run.Attempt = &analysisRunAttempt{
			Number: stored.Attempt.Number, JobID: stored.Attempt.RiverJobID,
			State: attemptState, FailureCode: stored.Attempt.FailureCode,
		}
	}
	return run, nil
}

// snapshotJobStatus projects the durable run state of a snapshot-bound analysis
// onto a status.
func (s *Service) snapshotJobStatus(ctx context.Context, tx pgx.Tx, owner string, status domain.AnalysisJobStatus, runID string) (domain.AnalysisJobStatus, error) {
	run, err := s.loadRunState(ctx, tx, owner, runID, false)
	if err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	status.RunID = runID
	status.Lifecycle = run.State
	status.State = logicalJobState(run.State)
	status.CorpusID = run.CorpusID
	status.AttemptCount = run.AttemptCount
	status.Attempt = run.AttemptCount
	status.FailureCode = domain.BookPreparationCode(run.FailureCode)
	status.Stage = analysisStageForRunState(run.State)
	if run.Attempt == nil {
		return status, nil
	}
	attempt := s.resolveFinalizationAttempt(ctx, run.State, *run.Attempt)
	status.Attempt = attempt.Number
	if attempt.State == domain.JobLifecycleFailed && attempt.FailureCode != "" {
		status.FailureCode = domain.BookPreparationCode(attempt.FailureCode)
	}
	status.FinalizedAt = nil
	if run.State == domain.JobLifecycleCompleted {
		applyFinalizationStatus(&status, attempt)
	}
	if run.State == domain.JobLifecycleCompleted || run.State == domain.JobLifecycleFailed || run.State == domain.JobLifecycleCancelled {
		finalizedAt, err := s.store.AnalysisRunAttemptFinalizedAtTx(ctx, tx, runID, attempt.Number)
		if err != nil {
			return domain.AnalysisJobStatus{}, err
		}
		status.FinalizedAt = finalizedAt
	}
	return status, nil
}

// resolveFinalizationAttempt returns the finalization attempt with its
// effective state: a still-running attempt whose River job River has already
// discarded becomes failed (carrying River's last error), and one River has
// cancelled becomes cancelled. A live or unreadable River job leaves the
// durable attempt unchanged.
func (s *Service) resolveFinalizationAttempt(ctx context.Context, runState domain.JobLifecycleState, attempt analysisRunAttempt) analysisRunAttempt {
	if runState != domain.JobLifecycleCompleted || attempt.State != domain.JobLifecycleRunning || s.client == nil {
		return attempt
	}
	row, err := s.client.JobGet(ctx, attempt.JobID)
	if err != nil {
		return attempt
	}
	// River's job state is an open upstream enum; a live or unreadable job leaves the attempt unchanged.
	//exhaustive:ignore
	switch row.State {
	case rivertype.JobStateDiscarded:
		attempt.State = domain.JobLifecycleFailed
	case rivertype.JobStateCancelled:
		attempt.State = domain.JobLifecycleCancelled
	default:
		return attempt
	}
	if len(row.Errors) > 0 {
		attempt.Error = row.Errors[len(row.Errors)-1].Error
	}
	return attempt
}

// applyFinalizationStatus maps a completed run's finalization attempt onto the
// status. Finalize is the stage after analysis publishes; the attempt decides
// whether that stage is queued or running (both Running), failed, cancelled or
// completed.
func applyFinalizationStatus(status *domain.AnalysisJobStatus, attempt analysisRunAttempt) {
	status.Stage = domain.BookPreparationStageFinalize
	switch attempt.State {
	case domain.JobLifecycleQueued, domain.JobLifecycleRunning:
		status.Lifecycle = domain.JobLifecycleRunning
		status.State = domain.AnalysisJobStateAvailable
		if attempt.State == domain.JobLifecycleRunning {
			status.State = domain.AnalysisJobStateRunning
		}
	case domain.JobLifecycleFailed:
		status.Lifecycle = domain.JobLifecycleFailed
		status.State = domain.AnalysisJobStateDiscarded
		if attempt.FailureCode != "" {
			status.FailureCode = domain.BookPreparationCode(attempt.FailureCode)
		}
		if attempt.Error != "" {
			status.Error = attempt.Error
		}
	case domain.JobLifecycleCancelled:
		status.Lifecycle = domain.JobLifecycleCancelled
		status.State = domain.AnalysisJobStateCancelled
	case domain.JobLifecycleCompleted:
		status.Lifecycle = domain.JobLifecycleCompleted
		status.State = domain.AnalysisJobStateCompleted
	}
}

// legacyJobStatus projects an analysis handle without a snapshot run from the
// live River job.
func (s *Service) legacyJobStatus(ctx context.Context, status domain.AnalysisJobStatus, id int64) (domain.AnalysisJobStatus, error) {
	row, err := s.client.JobGet(ctx, id)
	if err != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("get River job: %w", err)
	}
	status.State, status.Attempt, status.FinalizedAt = domain.AnalysisJobState(row.State), row.Attempt, row.FinalizedAt
	status.Lifecycle = domain.JobLifecycleForRiverState(string(row.State))
	status.Stage = domain.BookPreparationStageAnalysis
	if status.Error == "" && len(row.Errors) > 0 {
		status.Error = row.Errors[len(row.Errors)-1].Error
	}
	return status, nil
}

// GetCompletedAnalysis returns a completed snapshot analysis only when every
// identity in the source, scope, run, corpus, artifact, and job chain agrees.
// All absent, foreign-owner, mismatched-book, and non-completed cases return
// domain.ErrAnalysisJobNotFound so callers do not disclose which part of the
// chain differed.
func (s *Service) GetCompletedAnalysis(ctx context.Context, owner, sourceID, runID string) (domain.CompletedAnalysis, error) {
	if s == nil || s.pool == nil || strings.TrimSpace(owner) == "" {
		return domain.CompletedAnalysis{}, domain.ErrAnalysisJobNotFound
	}
	if _, err := uuid.Parse(strings.TrimSpace(sourceID)); err != nil {
		return domain.CompletedAnalysis{}, domain.ErrAnalysisJobNotFound
	}
	if _, err := uuid.Parse(strings.TrimSpace(runID)); err != nil {
		return domain.CompletedAnalysis{}, domain.ErrAnalysisJobNotFound
	}

	result, err := s.store.GetCompletedAnalysis(ctx, owner, sourceID, runID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.CompletedAnalysis{}, domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return domain.CompletedAnalysis{}, fmt.Errorf("get completed analysis: %w", err)
	}
	return result, nil
}

// analysisStageForRunState derives the Book preparation stage a failure
// belongs to. The stage is never stored: an active or failed run is at analysis,
// and a completed run is at finalize.
func analysisStageForRunState(state domain.JobLifecycleState) domain.BookPreparationStage {
	if state == domain.JobLifecycleCompleted {
		return domain.BookPreparationStageFinalize
	}
	return domain.BookPreparationStageAnalysis
}

func logicalJobState(state domain.JobLifecycleState) domain.AnalysisJobState {
	switch state {
	case domain.JobLifecycleQueued:
		return domain.AnalysisJobStateAvailable
	case domain.JobLifecycleRunning:
		return domain.AnalysisJobStateRunning
	case domain.JobLifecycleCompleted:
		return domain.AnalysisJobStateCompleted
	case domain.JobLifecycleCancelled:
		return domain.AnalysisJobStateCancelled
	case domain.JobLifecycleFailed:
		return domain.AnalysisJobStateDiscarded
	}
	return domain.AnalysisJobStateAvailable
}

func (s *Service) Result(ctx context.Context, owner string, id int64) (domain.Corpus, error) {
	status, err := s.Get(ctx, owner, id)
	if err != nil {
		return domain.Corpus{}, err
	}
	if status.State != domain.AnalysisJobStateCompleted || status.CorpusID == "" {
		return domain.Corpus{}, fmt.Errorf("analysis job %d has no result", id)
	}
	corpus, err := s.store.GetCorpus(ctx, owner, status.CorpusID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Corpus{}, domain.ErrAnalysisJobNotFound
	}
	return corpus, err
}

func (s *Service) Cancel(ctx context.Context, owner string, id int64) (domain.AnalysisJobStatus, error) {
	status, err := s.Get(ctx, owner, id)
	if err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	if status.RunID == "" {
		return s.cancelLegacyJob(ctx, owner, id)
	}
	return s.cancelSnapshotRun(ctx, owner, id, status)
}

// cancelLegacyJob cancels a handle without a snapshot run through River.
func (s *Service) cancelLegacyJob(ctx context.Context, owner string, id int64) (domain.AnalysisJobStatus, error) {
	if _, err := s.client.JobCancel(ctx, id); err != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("cancel analysis job: %w", err)
	}
	return s.Get(ctx, owner, id)
}

// cancelSnapshotRun cancels the snapshot run behind a handle. The advisory lock
// and the run row lock serialize cancellation with retry and publication.
func (s *Service) cancelSnapshotRun(ctx context.Context, owner string, id int64, status domain.AnalysisJobStatus) (result domain.AnalysisJobStatus, err error) {
	tx, txErr := s.store.Begin(ctx)
	if txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if txErr = s.store.LockAnalysisOwnerTx(ctx, tx, owner); txErr != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("lock analysis cancellation: %w", txErr)
	}
	run, txErr := s.loadRunState(ctx, tx, owner, status.RunID, true)
	if txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	if run.State == domain.JobLifecycleCompleted {
		return s.cancelCompletedFinalization(ctx, tx, owner, id, status)
	}
	return s.cancelActiveRun(ctx, tx, owner, id, status)
}

// cancelCompletedFinalization cancels the live finalization attempt of a
// completed run, leaving the immutable corpus in place.
func (s *Service) cancelCompletedFinalization(ctx context.Context, tx pgx.Tx, owner string, id int64, status domain.AnalysisJobStatus) (domain.AnalysisJobStatus, error) {
	riverJobID, txErr := s.store.LiveFinalizationAttemptTx(ctx, tx, status.RunID)
	if errors.Is(txErr, pgx.ErrNoRows) {
		if txErr := tx.Commit(ctx); txErr != nil {
			return domain.AnalysisJobStatus{}, txErr
		}
		return s.Get(ctx, owner, id)
	}
	if txErr != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("find live finalization attempt: %w", txErr)
	}
	if txErr := s.store.CancelAnalysisRunAttemptTx(ctx, tx, status.RunID, riverJobID); txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	if txErr := tx.Commit(ctx); txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	if s.client != nil {
		if _, cancelErr := s.client.JobCancel(ctx, riverJobID); cancelErr != nil {
			log.Printf("analysis finalization cancellation cleanup failed: owner=%s run_id=%s job_id=%d: %v", owner, status.RunID, riverJobID, cancelErr)
		}
	}
	return s.Get(ctx, owner, id)
}

// cancelActiveRun cancels a queued or running run and its live attempts, then
// clears the River work best-effort after the durable cancellation commits.
func (s *Service) cancelActiveRun(ctx context.Context, tx pgx.Tx, owner string, id int64, status domain.AnalysisJobStatus) (domain.AnalysisJobStatus, error) {
	updated, txErr := s.store.CancelAnalysisRunTx(ctx, tx, owner, status.RunID)
	if txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	if !updated {
		if txErr := tx.Commit(ctx); txErr != nil {
			return domain.AnalysisJobStatus{}, txErr
		}
		return s.Get(ctx, owner, id)
	}
	if txErr := s.store.CancelOpenAnalysisAttemptsTx(ctx, tx, status.RunID); txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	if txErr := tx.Commit(ctx); txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	// Durable cancellation commits before River cleanup. The cancelled run
	// and attempt fence any worker that races with best-effort cleanup.
	if cleanupErr := cleanupCancelledAnalysis(ctx, owner, status.RunID, s.findLiveJob, s.client.JobCancel); cleanupErr != nil {
		log.Printf("analysis cancellation cleanup failed: owner=%s run_id=%s: %v", owner, status.RunID, cleanupErr)
	}
	status.State = domain.AnalysisJobStateCancelled
	status.Lifecycle = domain.JobLifecycleCancelled
	status.Stage = domain.BookPreparationStageAnalysis
	status.Error = ""
	status.FailureCode = domain.BookPreparationCodeNone
	status.Stage = domain.BookPreparationStageAnalysis
	return status, nil
}

func cleanupCancelledAnalysis(ctx context.Context, owner, runID string, findLiveJob func(context.Context, string, string) (int64, error), cancelJob func(context.Context, int64) (*rivertype.JobRow, error)) error {
	jobID, err := findLiveJob(ctx, owner, runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find analysis job to cancel: %w", err)
	}
	if _, err = cancelJob(ctx, jobID); err != nil {
		return fmt.Errorf("cancel analysis job: %w", err)
	}
	return nil
}

// Retry starts a new execution attempt for a failed or cancelled snapshot run.
// The logical run identity and status URL remain stable across attempts.
func (s *Service) Retry(ctx context.Context, owner string, id int64) (result domain.AnalysisJobHandle, err error) {
	status, err := s.Get(ctx, owner, id)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if status.RunID == "" {
		return domain.AnalysisJobHandle{}, errors.New("legacy analysis jobs cannot be retried through the snapshot lifecycle")
	}
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err = s.store.LockAnalysisOwnerTx(ctx, tx, owner); err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("lock analysis retry: %w", err)
	}
	run, err := s.loadRunState(ctx, tx, owner, status.RunID, true)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	state := run.State
	if state.Active() {
		handle, orphaned, pendingErr := s.retryPendingRun(ctx, tx, owner, id, status, state)
		if pendingErr != nil {
			return domain.AnalysisJobHandle{}, pendingErr
		}
		if !orphaned {
			return handle, nil
		}
		state = domain.JobLifecycleFailed
	}
	if state == domain.JobLifecycleCompleted {
		return s.retryCompletedRun(ctx, tx, owner, id, status)
	}
	if !state.Retryable() {
		return domain.AnalysisJobHandle{}, fmt.Errorf("analysis run is not retryable from %s", state)
	}
	return s.requeueRun(ctx, tx, owner, id, status, state)
}

// retryPendingRun resumes a queued run, or a running run that still has live
// River work. It reports orphaned=true when a running run's worker is gone and
// the run was failed, so the caller requeues it from the failed state.
func (s *Service) retryPendingRun(ctx context.Context, tx pgx.Tx, owner string, id int64, status domain.AnalysisJobStatus, state domain.JobLifecycleState) (domain.AnalysisJobHandle, bool, error) {
	jobID, jobErr := s.liveJobIDTx(ctx, tx, owner, status.RunID)
	if jobErr == nil {
		if err := tx.Commit(ctx); err != nil {
			return domain.AnalysisJobHandle{}, false, err
		}
		return domain.AnalysisJobHandle{ID: id, JobID: jobID, DisplayNumber: status.DisplayNumber, RunID: status.RunID}, false, nil
	}
	if !errors.Is(jobErr, pgx.ErrNoRows) {
		return domain.AnalysisJobHandle{}, false, jobErr
	}
	if state == domain.JobLifecycleRunning {
		if err := s.store.FailAnalysisRunTx(ctx, tx, owner, status.RunID, string(domain.BookPreparationCodeAnalysisInterrupted)); err != nil {
			return domain.AnalysisJobHandle{}, false, err
		}
		if err := s.store.FailOpenAnalysisAttemptsTx(ctx, tx, status.RunID, string(domain.BookPreparationCodeAnalysisInterrupted)); err != nil {
			return domain.AnalysisJobHandle{}, false, err
		}
		return domain.AnalysisJobHandle{}, true, nil
	}
	args, err := s.snapshotArgsTx(ctx, tx, owner, status.RunID)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	jobID, err = s.ensureAttemptTx(ctx, tx, args, status.RunID, false)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	return domain.AnalysisJobHandle{ID: id, JobID: jobID, DisplayNumber: status.DisplayNumber, RunID: status.RunID}, false, nil
}

// retryCompletedRun replays the publication of a completed run whose corpus is
// still the current evidence, or reports that no retry is needed.
func (s *Service) retryCompletedRun(ctx context.Context, tx pgx.Tx, owner string, id int64, status domain.AnalysisJobStatus) (domain.AnalysisJobHandle, error) {
	args, err := s.snapshotArgsTx(ctx, tx, owner, status.RunID)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	retry, shouldRetry, err := s.retryCompletedPublicationTx(ctx, tx, args, owner, status.RunID, id, status.DisplayNumber)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if !shouldRetry {
		return domain.AnalysisJobHandle{}, errors.New("analysis publication does not need retry")
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	return retry, nil
}

// requeueRun resets a failed or cancelled run to queued, enqueues a fresh
// attempt, and records the retry in operational history.
func (s *Service) requeueRun(ctx context.Context, tx pgx.Tx, owner string, id int64, status domain.AnalysisJobStatus, state domain.JobLifecycleState) (domain.AnalysisJobHandle, error) {
	if err := s.store.ResetAnalysisRunQueuedTx(ctx, tx, owner, status.RunID); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	args, err := s.snapshotArgsTx(ctx, tx, owner, status.RunID)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	jobID, err := s.ensureAttemptTx(ctx, tx, args, status.RunID, false)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	details, marshalErr := json.Marshal(map[string]any{"run_id": status.RunID, "from": state})
	if marshalErr != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("encode analysis retry history: %w", marshalErr)
	}
	if err := s.store.RecordAnalysisRequeuedHistoryTx(ctx, tx, owner, details); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	return domain.AnalysisJobHandle{ID: id, JobID: jobID, DisplayNumber: status.DisplayNumber, RunID: status.RunID}, nil
}

// Reconcile makes an orphaned queued/running run actionable. A queued run is
// re-enqueued; a running run without viable River work is failed safely.
func (s *Service) Reconcile(ctx context.Context, owner string, id int64) (result domain.AnalysisJobStatus, err error) {
	status, err := s.Get(ctx, owner, id)
	if err != nil || status.RunID == "" {
		return status, err
	}
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	run, err := s.loadRunState(ctx, tx, owner, status.RunID, true)
	if err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	switch run.State {
	case domain.JobLifecycleQueued:
		err = s.reconcileQueuedRun(ctx, tx, owner, status.RunID)
	case domain.JobLifecycleRunning:
		err = s.reconcileRunningRun(ctx, tx, owner, status.RunID)
	case domain.JobLifecycleCompleted, domain.JobLifecycleFailed, domain.JobLifecycleCancelled:
		// Completed, failed and cancelled runs are settled and need no reconcile.
	default:
		// An unrecognised state is settled and needs no reconcile.
	}
	if err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	return s.Get(ctx, owner, id)
}

// reconcileQueuedRun re-enqueues a queued run only when it has no live River
// work, loading its arguments for the fresh attempt.
func (s *Service) reconcileQueuedRun(ctx context.Context, tx pgx.Tx, owner, runID string) error {
	if _, err := s.liveJobIDTx(ctx, tx, owner, runID); !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	args, err := s.snapshotArgsTx(ctx, tx, owner, runID)
	if err != nil {
		return err
	}
	_, err = s.ensureAttemptTx(ctx, tx, args, runID, false)
	return err
}

// reconcileRunningRun fails a running run whose River work is gone. It reports
// the attempt-update failure directly, while a run-update failure is left for
// the caller's commit to report, matching the inline reconcile flow.
func (s *Service) reconcileRunningRun(ctx context.Context, tx pgx.Tx, owner, runID string) error {
	if _, err := s.liveJobIDTx(ctx, tx, owner, runID); !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err := s.failOrphanedRunningRun(ctx, tx, owner, runID); err != nil && !errors.Is(err, errOrphanedRunUpdateDeferred) {
		return err
	}
	return nil
}

// errOrphanedRunUpdateDeferred marks a failed running-run update whose aborted
// transaction the caller's commit reports. It is returned instead of the run
// update error because the inline reconcile flow discarded that error and let
// the commit surface the failure.
var errOrphanedRunUpdateDeferred = errors.New("running run update deferred to commit")

// failOrphanedRunningRun marks a running run without viable River work as
// failed and fails its open attempts.
func (s *Service) failOrphanedRunningRun(ctx context.Context, tx pgx.Tx, owner, runID string) error {
	if err := s.store.FailAnalysisRunTx(ctx, tx, owner, runID, string(domain.BookPreparationCodeAnalysisInterrupted)); err != nil {
		return errOrphanedRunUpdateDeferred
	}
	return s.store.FailOpenAnalysisAttemptsTx(ctx, tx, runID, string(domain.BookPreparationCodeAnalysisInterrupted))
}

func (s *Service) liveJobID(ctx context.Context, owner, runID string) (int64, error) {
	return s.store.LiveAnalysisJobID(ctx, (JobArgs{}).Kind(), owner, runID)
}

func (s *Service) liveJobIDTx(ctx context.Context, tx pgx.Tx, owner, runID string) (int64, error) {
	return s.store.LiveAnalysisJobIDTx(ctx, tx, (JobArgs{}).Kind(), owner, runID)
}

func (s *Service) snapshotArgsTx(ctx context.Context, tx pgx.Tx, owner, runID string) (JobArgs, error) {
	stored, err := s.store.AnalysisRunArgumentsTx(ctx, tx, owner, runID)
	if err != nil {
		return JobArgs{}, err
	}
	args := JobArgs{
		RunID: stored.RunID, Attempt: stored.AttemptCount, OwnerID: stored.OwnerID,
		SourceMaterialID: stored.SourceMaterialID, Language: stored.Language,
		SourceIdentifier: stored.SourceIdentifier, Title: stored.Title, ContentHash: stored.ContentHash,
		ContentRevisionID: stored.ContentRevisionID, SnapshotID: stored.SnapshotID,
		ConfigIdentity: stored.ConfigIdentity,
	}
	args.AnalyzerName, args.AnalyzerVersion = snapshotAnalyzerName, snapshotAnalyzerVersion
	if args.ConfigIdentity == "" {
		args.ConfigIdentity = snapshotConfigIdentity
	}
	return args, nil
}

func (s *Service) Wait(ctx context.Context, owner string, id int64) (domain.AnalysisJobStatus, error) {
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := s.Get(ctx, owner, id)
		if err != nil {
			return domain.AnalysisJobStatus{}, err
		}
		switch status.State {
		case domain.AnalysisJobStateCompleted, domain.AnalysisJobStateCancelled, domain.AnalysisJobStateDiscarded:
			return status, nil
		case domain.AnalysisJobStateAvailable, domain.AnalysisJobStatePending, domain.AnalysisJobStateRetryable,
			domain.AnalysisJobStateRunning, domain.AnalysisJobStateScheduled:
			// The remaining domain job states are transient; keep waiting until the job settles or the context is cancelled.
		default:
			// An unrecognised state keeps waiting too.
		}
		select {
		case <-ctx.Done():
			return domain.AnalysisJobStatus{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

type Worker struct {
	river.WorkerDefaults[JobArgs]
	store         snapshotWorkerStore
	Analyzer      analyzer.Analyzer
	Capabilities  analyzer.CapabilityProvider
	MaxChunkChars int
	// clock reports the current time for the Study planner triggers a
	// publication stamps. The server sets it to the wall clock; a test may fix
	// it. It is required, so only newWorker sets it.
	clock func() time.Time
}

// newWorker returns the analysis run worker over the store and the clock its
// publication's planner triggers read. The caller sets the analyzer, the
// capabilities and the chunk size the run needs.
func newWorker(store snapshotWorkerStore, clock func() time.Time) *Worker {
	return &Worker{store: store, clock: clock}
}

// snapshotWorkerStore is the persistence one analysis run's worker needs: its
// transaction, the run lifecycle, the corpus it writes, and the publication
// that follows. It composes the narrow seams rather than holding the service's
// aggregate.
type snapshotWorkerStore interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	snapshotRunStore
	corpusWriteStore
	publicationCarryOverStore
	classicalGenerationEligibilityStore
	planningTriggerStore
	LockAnalysisRunStateTx(ctx context.Context, tx pgx.Tx, owner, runID string) (string, error)
}

// snapshotUnit is one unit of the extracted snapshot the analyzer runs on. Its
// shape is the persistence read's, so loading it needs no second copy.
type snapshotUnit = persistence.SnapshotUnit

// loadSnapshotUnits loads the exact snapshot's units with their text.
func loadSnapshotUnits(ctx context.Context, store snapshotRunStore, owner, sourceID, revisionID, snapshotID string) ([]snapshotUnit, error) {
	units, err := store.ListSnapshotUnits(ctx, owner, sourceID, revisionID, snapshotID)
	if err != nil {
		return nil, err
	}
	return validateSnapshotUnits(units)
}

// loadSnapshotUnitsTx loads the exact snapshot's units with their text in the
// caller's transaction, so submission reads them with the run it records.
func loadSnapshotUnitsTx(ctx context.Context, store snapshotRunStore, tx pgx.Tx, owner, sourceID, revisionID, snapshotID string) ([]snapshotUnit, error) {
	units, err := store.ListSnapshotUnitsTx(ctx, tx, owner, sourceID, revisionID, snapshotID)
	if err != nil {
		return nil, err
	}
	return validateSnapshotUnits(units)
}

// loadSnapshotUnitsForSelection loads the units the selection rules need. The
// text read is skipped for snapshots without a pg-header unit, because only a
// Project Gutenberg snapshot can recognise Distributor text (ADR 0108).
func loadSnapshotUnitsForSelection(ctx context.Context, store snapshotRunStore, owner, sourceID, revisionID, snapshotID string) ([]snapshotUnit, error) {
	hasHeader, err := store.SnapshotHasGutenbergHeader(ctx, owner, sourceID, revisionID, snapshotID)
	if err != nil {
		return nil, err
	}
	var units []snapshotUnit
	if hasHeader {
		units, err = store.ListSnapshotUnits(ctx, owner, sourceID, revisionID, snapshotID)
	} else {
		units, err = store.ListSnapshotUnitsWithoutText(ctx, owner, sourceID, revisionID, snapshotID)
	}
	if err != nil {
		return nil, err
	}
	return validateSnapshotUnits(units)
}

// validateSnapshotUnits rejects an extracted snapshot whose units are empty or
// out of order, and reports a snapshot with no units as unavailable.
func validateSnapshotUnits(units []snapshotUnit) ([]snapshotUnit, error) {
	lastOrder := -1
	for _, unit := range units {
		if unit.UnitID == "" || unit.Order < 0 || unit.Order <= lastOrder || unit.EndOffset < unit.StartOffset {
			return nil, errors.New("extracted snapshot is invalid")
		}
		lastOrder = unit.Order
	}
	if len(units) == 0 {
		return nil, domain.ErrExtractedUnitsUnavailable
	}
	return units, nil
}

func identifyMainText(units []snapshotUnit) epub.MainTextSelection {
	provenance := make([]epub.ExtractedUnit, len(units))
	for i, unit := range units {
		order, err := checked.Uint64FromInt(unit.Order)
		if err != nil {
			return epub.MainTextSelection{}
		}
		provenance[i] = epub.ExtractedUnit{ID: unit.UnitID, Order: order, ManifestID: unit.ManifestID, Text: unit.Text, LandmarkTypes: unit.LandmarkTypes, ConventionAncillary: unit.ConventionAncillary}
	}
	return epub.IdentifyMainText(provenance)
}

func snapshotConfigIdentityFor(decision epub.MainTextSelection) string {
	distributor := decision.Distributor.Excludes()
	convention := decision.Convention.Excludes()
	switch {
	case convention && distributor && decision.LandmarkApplies:
		return mainTextConventionDistributorConfigIdentity
	case convention && distributor:
		return conventionDistributorConfigIdentity
	case convention && decision.LandmarkApplies:
		return mainTextConventionConfigIdentity
	case convention:
		return conventionConfigIdentity
	case distributor && decision.LandmarkApplies:
		return mainTextDistributorConfigIdentity
	case distributor:
		return distributorConfigIdentity
	case decision.LandmarkApplies:
		return mainTextConfigIdentity
	default:
		return snapshotConfigIdentity
	}
}

// scopeSnapshotUnits applies the selection a run's configuration identity
// names. The identity is stored with the run, so an older run keeps the scope it
// was submitted under even if the current selection would differ.
func scopeSnapshotUnits(units []snapshotUnit, decision epub.MainTextSelection, configIdentity string) ([]snapshotUnit, []epub.UnitTextRange) {
	switch configIdentity {
	case mainTextConfigIdentity:
		if !decision.Identified {
			return units, nil
		}
		return append([]snapshotUnit(nil), units[decision.BodyMatterStart:decision.BackMatterStart]...), nil
	case distributorConfigIdentity:
		return selectedSnapshotUnits(units, unitsOutsideDistributor(units, decision)), decision.Distributor.TrimmedRanges
	case mainTextDistributorConfigIdentity:
		return selectedSnapshotUnits(units, decision.SelectedUnitIDs), decision.Distributor.TrimmedRanges
	case conventionConfigIdentity, mainTextConventionConfigIdentity:
		return selectedSnapshotUnits(units, decision.SelectedUnitIDs), nil
	case conventionDistributorConfigIdentity, mainTextConventionDistributorConfigIdentity:
		return selectedSnapshotUnits(units, decision.SelectedUnitIDs), decision.Distributor.TrimmedRanges
	default:
		return units, nil
	}
}

// unitsOutsideDistributor returns every unit id except the whole-unit
// Distributor exclusions, so a distributor-only run is independent of landmark
// selection.
func unitsOutsideDistributor(units []snapshotUnit, decision epub.MainTextSelection) []string {
	excluded := make(map[string]struct{}, len(decision.Distributor.ExcludedUnitIDs))
	for _, id := range decision.Distributor.ExcludedUnitIDs {
		excluded[id] = struct{}{}
	}
	ids := make([]string, 0, len(units))
	for _, unit := range units {
		if _, ok := excluded[unit.UnitID]; !ok {
			ids = append(ids, unit.UnitID)
		}
	}
	return ids
}

func selectedSnapshotUnits(units []snapshotUnit, selectedIDs []string) []snapshotUnit {
	selected := make(map[string]struct{}, len(selectedIDs))
	for _, id := range selectedIDs {
		selected[id] = struct{}{}
	}
	out := make([]snapshotUnit, 0, len(selectedIDs))
	for _, unit := range units {
		if _, ok := selected[unit.UnitID]; ok {
			out = append(out, unit)
		}
	}
	return out
}

func analysisHistoryDetails(args JobArgs, decision epub.MainTextSelection, matchedConvention domain.MatchedConvention, total, selected int) ([]byte, error) {
	markupConvention := ""
	if matchedConvention.Identity != "" {
		markupConvention = fmt.Sprintf("%s/%d", matchedConvention.Identity, matchedConvention.Version)
	}
	details, err := json.Marshal(map[string]any{
		"run_id":               args.RunID,
		"attempt":              args.Attempt,
		"selection_algorithm":  args.ConfigIdentity,
		"selection_identified": decision.Identified,
		"selection_applied":    decision.Applies,
		"body_matter_start":    decision.BodyMatterStart,
		"back_matter_start":    decision.BackMatterStart,
		"excluded_unit_ids":    decision.ExcludedUnitIDs,
		"selected_unit_count":  selected,
		"total_unit_count":     total,

		"distributor_recognised":        decision.Distributor.Recognised,
		"distributor_convention":        decision.Distributor.Convention,
		"distributor_trimmed_ranges":    decision.Distributor.TrimmedRanges,
		"distributor_excluded_unit_ids": decision.Distributor.ExcludedUnitIDs,

		"convention_excluded_unit_ids": decision.Convention.ExcludedUnitIDs,
		"markup_convention":            markupConvention,
	})
	return details, err
}

func (w *Worker) Work(ctx context.Context, job *river.Job[JobArgs]) (workErr error) {
	return w.workSnapshot(ctx, job)
}

// snapshotDocumentInput is one selected snapshot unit as submitted to the
// analyzer, carrying the provenance the analyzer echoes back.
type snapshotDocumentInput struct {
	id, identifier, title, text string
}

// snapshotPlan is the fetched and selected snapshot work the analyzer runs on.
type snapshotPlan struct {
	decision      epub.MainTextSelection
	trimmedText   []epub.UnitTextRange
	structure     domain.SnapshotStructure
	totalUnits    int
	selectedUnits int
	inputs        []snapshotDocumentInput
}

// snapshotAnalysis is the analyzed result plus the derived persistence inputs.
type snapshotAnalysis struct {
	result     analyzer.Result
	lemmas     []domain.SharedLemma
	statistics domain.AnalysisStatistics
	artifact   domain.NormalizedArtifact
}

// beginSnapshotRun marks the run and its attempt running and reports the run
// state so the caller can skip a run cancelled before it started.
func (w *Worker) beginSnapshotRun(ctx context.Context, a JobArgs, riverJobID int64) (domain.JobLifecycleState, error) {
	store := w.store
	if err := store.MarkAnalysisRunRunning(ctx, a.OwnerID, a.RunID); err != nil {
		return "", err
	}
	if err := store.MarkAnalysisRunAttemptRunning(ctx, a.RunID, riverJobID); err != nil {
		return "", err
	}
	stored, err := store.AnalysisRunState(ctx, a.OwnerID, a.RunID)
	if err != nil {
		return "", err
	}
	return domain.ParseJobLifecycleState(stored)
}

// recordSnapshotFailure records one failed snapshot run across the run, its
// attempt, the analysis job, and processing history. Any recording failure is
// joined onto the original work error. The run is written last: Wait and the
// status pages treat a failed run as finished, so its attempt and history must
// already be recorded when they see it.
func (w *Worker) recordSnapshotFailure(ctx context.Context, workErr error, a JobArgs, riverJobID int64) error {
	failureCtx := context.WithoutCancel(ctx)
	failureCode := string(analysisFailureCode(workErr))
	store := w.store
	recordFailure := func(operation string, recordErr error) {
		if recordErr != nil {
			workErr = errors.Join(workErr, fmt.Errorf("record analysis failure in %s: %w", operation, recordErr))
		}
	}
	recordFailure("analysis attempt", store.RecordAnalysisAttemptFailure(failureCtx, a.RunID, riverJobID, failureCode))
	details, marshalErr := json.Marshal(map[string]any{"run_id": a.RunID, "attempt": a.Attempt, "failure_code": failureCode})
	if marshalErr != nil {
		recordFailure("analysis failure history encoding", marshalErr)
	} else {
		recordFailure("analysis failure history", store.InsertAnalysisFailureHistory(failureCtx, a.OwnerID, details))
	}
	recordFailure("analysis run", store.RecordAnalysisRunFailure(failureCtx, a.OwnerID, a.RunID, failureCode))
	return workErr
}

// fetchSnapshotWork validates that the run still points at the current source
// revision, then loads and selects the units the analyzer runs on.
func (w *Worker) fetchSnapshotWork(ctx context.Context, a JobArgs) (snapshotPlan, error) {
	store := w.store
	valid, err := store.AnalysisRunMatchesCurrentRevision(ctx, a.OwnerID, a.RunID, a.SourceMaterialID, a.ContentRevisionID, a.SnapshotID, a.ContentHash)
	if err != nil {
		return snapshotPlan{}, err
	}
	if !valid {
		return snapshotPlan{}, errors.New("the source content revision is no longer current")
	}
	if err := requireDependencyParsing(ctx, w.Capabilities, a.Language); err != nil {
		return snapshotPlan{}, err
	}
	allUnits, err := loadSnapshotUnits(ctx, store, a.OwnerID, a.SourceMaterialID, a.ContentRevisionID, a.SnapshotID)
	if err != nil {
		return snapshotPlan{}, err
	}
	structure, err := store.LoadSnapshotStructure(ctx, a.OwnerID, a.SourceMaterialID, a.SnapshotID)
	if err != nil {
		return snapshotPlan{}, err
	}
	decision := identifyMainText(allUnits)
	selectedUnits, trimmedText := scopeSnapshotUnits(allUnits, decision, a.ConfigIdentity)
	inputs := make([]snapshotDocumentInput, 0, len(selectedUnits))
	for _, unit := range selectedUnits {
		identifier := unit.ResolvedHref
		if identifier == "" {
			identifier = unit.SourceHref
		}
		inputs = append(inputs, snapshotDocumentInput{id: unit.UnitID, identifier: identifier, title: unit.Title, text: unit.Text})
	}
	return snapshotPlan{decision: decision, trimmedText: trimmedText, structure: structure, totalUnits: len(allUnits), selectedUnits: len(selectedUnits), inputs: inputs}, nil
}

// snapshotChunkMerge folds analyzed chunks into the snapshot's merged result
// and tracks batch progress.
type snapshotChunkMerge struct {
	result    analyzer.Result
	total     int
	completed int
}

// merge folds one analyzed chunk into the merged result. chunkIndex is the
// chunk's index within its document, so only the first chunk contributes source
// documents. Every chunk reports the whole model label set, so the merge
// dedupes and sorts what the chunks supply.
func (m *snapshotChunkMerge) merge(chunkIndex int, chunk analyzer.Result) {
	if m.completed == 0 {
		m.result = chunk
		m.result.Sentences = nil
		m.result.SourceDocuments = nil
	} else {
		m.result.Analysis.NamedEntityLabels = mergedNamedEntityLabels(m.result.Analysis.NamedEntityLabels, chunk.Analysis.NamedEntityLabels)
	}
	m.result.Sentences = append(m.result.Sentences, chunk.Sentences...)
	if chunkIndex == 0 {
		m.result.SourceDocuments = append(m.result.SourceDocuments, chunk.SourceDocuments...)
	}
	m.completed++
}

// mergedNamedEntityLabels unions two sorted-deduplicated label sets, keeping the
// result sorted and free of duplicates.
func mergedNamedEntityLabels(current, incoming []string) []string {
	merged := append(append([]string(nil), current...), incoming...)
	slices.Sort(merged)
	return slices.Compact(merged)
}

// progress reports the analysis progress once the latest chunk completed.
func (m *snapshotChunkMerge) progress() int {
	return 10 + m.completed*80/m.total
}

// analysis derives the artifact identity, shared lemmas, and statistics from
// the merged result.
func (m *snapshotChunkMerge) analysis(a JobArgs, structure domain.SnapshotStructure) (snapshotAnalysis, error) {
	artifactHash := normalizedArtifactHash(a.ContentHash, "", a.AnalysisIdentity, a.AnalyzerName, a.AnalyzerVersion, a.ConfigIdentity, m.result)
	lemmas, err := aggregateLemmas(artifactHash, m.result)
	if err != nil {
		return snapshotAnalysis{}, fmt.Errorf("aggregate analyzed lemmas: %w", err)
	}
	cfg := selection.DefaultConfig("")
	cfg.Structure = structure
	return snapshotAnalysis{
		result:     m.result,
		lemmas:     lemmas,
		statistics: selection.AnalyzableStatistics(m.result, cfg),
		artifact:   domain.NormalizedArtifact{ContentHash: artifactHash, Language: m.result.Language, SchemaVersion: m.result.SchemaVersion, NormalizationProfile: m.result.NormalizationProfile.Name, NormalizationVersion: m.result.NormalizationProfile.Version, AnalyzerName: m.result.Analysis.AnalyzerName, AnalyzerVersion: m.result.Analysis.AnalyzerVersion},
	}, nil
}

// analyzeSnapshotWork runs the analyzer over every chunk and derives the
// artifact identity, shared lemmas, and statistics from the merged result.
func (w *Worker) analyzeSnapshotWork(ctx context.Context, a JobArgs, plan snapshotPlan) (snapshotAnalysis, error) {
	var merge snapshotChunkMerge
	for _, input := range plan.inputs {
		merge.total += len(chunkText(input.text, w.MaxChunkChars))
	}
	for _, input := range plan.inputs {
		if err := w.analyzeDocumentChunks(ctx, a, input, &merge); err != nil {
			return snapshotAnalysis{}, err
		}
	}
	dropDistributorSentences(&merge.result, plan.trimmedText)
	return merge.analysis(a, plan.structure)
}

// dropDistributorSentences removes sentences overlapping recognised Distributor
// text before tokens, lemmas, statistics, and the artifact are derived. Unit
// text and snapshot offsets are untouched, so retained source locations are
// identical to a whole-snapshot analysis (ADR 0108).
func dropDistributorSentences(result *analyzer.Result, trimmedText []epub.UnitTextRange) {
	if len(trimmedText) == 0 {
		return
	}
	byUnit := make(map[string][]epub.UnitTextRange, len(trimmedText))
	for _, trimmed := range trimmedText {
		byUnit[trimmed.UnitID] = append(byUnit[trimmed.UnitID], trimmed)
	}
	kept := result.Sentences[:0]
	for _, sentence := range result.Sentences {
		if overlapsDistributorText(sentence.Location, byUnit[sentence.Location.SourceDocumentID]) {
			continue
		}
		kept = append(kept, sentence)
	}
	result.Sentences = kept
}

func overlapsDistributorText(location analyzer.SourceLocation, trimmed []epub.UnitTextRange) bool {
	for _, span := range trimmed {
		if location.StartOffset < span.EndOffset && location.EndOffset > span.StartOffset {
			return true
		}
	}
	return false
}

// analyzeDocumentChunks analyzes and folds every chunk of one snapshot document,
// recording progress after each chunk.
func (w *Worker) analyzeDocumentChunks(ctx context.Context, a JobArgs, input snapshotDocumentInput, merge *snapshotChunkMerge) error {
	store := w.store
	chunks := chunkText(input.text, w.MaxChunkChars)
	var chunkStartOffset uint64
	for i, chunk := range chunks {
		chunkResult, err := w.Analyzer.Analyze(ctx, analyzer.AnalyzeRequest{Language: a.Language, Document: analyzer.SourceDocument{ID: input.id, SourceIdentifier: input.identifier, Title: input.title, Text: chunk}})
		if err != nil {
			return fmt.Errorf("snapshot analysis failed: %w", err)
		}
		offsetResultLocations(&chunkResult, chunkStartOffset)
		merge.merge(i, chunkResult)
		chunkStartOffset += uint64(len([]rune(chunk)))
		if err := store.SetAnalysisJobProgress(ctx, a.OwnerID, a.RunID, merge.progress()); err != nil {
			return err
		}
	}
	return nil
}

// persistSnapshotWork writes the analyzed corpus in one transaction. proceed is
// false when the run was cancelled or completed concurrently, so the caller
// must not finalize it.
func (w *Worker) persistSnapshotWork(ctx context.Context, a JobArgs, plan snapshotPlan, analyzed snapshotAnalysis) (proceed bool, err error) {
	store := w.store
	tx, err := store.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	storedState, err := store.LockAnalysisRunStateTx(ctx, tx, a.OwnerID, a.RunID)
	if err != nil {
		return false, err
	}
	runState, err := domain.ParseJobLifecycleState(storedState)
	if err != nil {
		return false, err
	}
	if runState == domain.JobLifecycleCancelled || runState == domain.JobLifecycleCompleted {
		return false, nil
	}
	if err := store.InsertCorpusArtifactTx(ctx, tx, analyzed.artifact); err != nil {
		return false, err
	}
	if err := store.UpsertSharedLemmasTx(ctx, tx, analyzed.lemmas); err != nil {
		return false, err
	}
	corpusID, err := store.InsertCompletedCorpusTx(ctx, tx, persistence.CompletedCorpus{
		OwnerID:              a.OwnerID,
		SourceMaterialID:     a.SourceMaterialID,
		ArtifactHash:         analyzed.artifact.ContentHash,
		AnalysisRunID:        a.RunID,
		AnalyzableTokenCount: analyzed.statistics.AnalyzableTokenCount,
		DistinctLemmaCount:   analyzed.statistics.DistinctLemmaCount,
		TextProfile:          *analyzed.statistics.TextProfile,
	})
	if err != nil {
		return false, err
	}
	target := persistence.CorpusWriteTarget{
		OwnerID: a.OwnerID, AnalysisRunID: a.RunID, CorpusID: corpusID, Language: analyzed.result.Language,
	}
	if err := persistNormalizedCorpus(ctx, store, tx, target, analyzed.result); err != nil {
		return false, err
	}
	if err := completeSnapshotRun(ctx, store, tx, a, plan, analyzed.result.NativeTagScheme, analyzed.result.Analysis.NamedEntityLabels, corpusID); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// completeSnapshotRun records the completion history, completes the run and job,
// and takes the source Book lock before the caller commits.
func completeSnapshotRun(ctx context.Context, store snapshotWorkerStore, tx pgx.Tx, a JobArgs, plan snapshotPlan, nativeTagScheme string, namedEntityLabels []string, corpusID string) error {
	labels := append([]string{}, namedEntityLabels...)
	slices.Sort(labels)
	labels = slices.Compact(labels)
	details, err := analysisHistoryDetails(a, plan.decision, plan.structure.MatchedConvention, plan.totalUnits, plan.selectedUnits)
	if err != nil {
		return err
	}
	if err := store.InsertAnalysisCompleteHistoryTx(ctx, tx, a.OwnerID, corpusID, details); err != nil {
		return err
	}
	if err := store.CompleteAnalysisRunTx(ctx, tx, a.OwnerID, a.RunID, corpusID, nativeTagScheme, labels); err != nil {
		return err
	}
	if err := store.CompleteAnalysisJobTx(ctx, tx, a.OwnerID, a.RunID, corpusID); err != nil {
		return err
	}
	// The run lock is acquired before the owner/book lock for every snapshot
	// completion. The book lock serializes replacement of one book's pointer.
	if _, _, err := store.LockBookForAnalysisPublicationTx(ctx, tx, a.OwnerID, a.SourceMaterialID); err != nil {
		return err
	}
	return nil
}

func (w *Worker) workSnapshot(ctx context.Context, job *river.Job[JobArgs]) (workErr error) {
	a := job.Args
	runState, err := w.beginSnapshotRun(ctx, a, job.ID)
	if err != nil {
		return err
	}
	if runState == domain.JobLifecycleCancelled {
		return nil
	}
	defer func() {
		// A job cancelled because the server is stopping is not a failed run:
		// River runs it again (jobstop.Middleware makes sure it refunds the
		// attempt), and a run recorded as failed would not. A user's cancel and
		// any other cancellation still record the failure.
		if workErr != nil && !jobstop.CancelledByClientStop(ctx) {
			workErr = w.recordSnapshotFailure(ctx, workErr, a, job.ID)
		}
	}()
	if runState == domain.JobLifecycleCompleted {
		return w.publishCompletedRun(ctx, a, job.ID)
	}
	plan, err := w.fetchSnapshotWork(ctx, a)
	if err != nil {
		return err
	}
	analyzed, err := w.analyzeSnapshotWork(ctx, a, plan)
	if err != nil {
		return err
	}
	proceed, err := w.persistSnapshotWork(ctx, a, plan, analyzed)
	if err != nil {
		return err
	}
	if !proceed {
		return nil
	}
	return w.publishCompletedRun(ctx, a, job.ID)
}

// publishCompletedRun promotes only the exact completed corpus whose source
// revision and snapshot are still current. Keeping this transaction separate
// from corpus persistence means publication can fail and replay without
// running NLP again, while an older current analysis remains untouched.
func (w *Worker) publishCompletedRun(ctx context.Context, a JobArgs, riverJobID int64) (err error) {
	store := w.store
	tx, err := store.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin analysis publication: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err := store.LockAnalysisOwnerTx(ctx, tx, a.OwnerID); err != nil {
		return err
	}
	runState, attemptState, err := lockPublicationRun(ctx, store, tx, a, riverJobID)
	if err != nil {
		return err
	}
	if attemptState == domain.JobLifecycleCancelled {
		return tx.Commit(ctx)
	}
	if runState != domain.JobLifecycleCompleted {
		return nil
	}
	bookID, found, err := lockPublicationBook(ctx, store, tx, a)
	if err != nil {
		return err
	}
	if !found {
		if err := store.CompleteAnalysisPublicationAttemptTx(ctx, tx, a.RunID, riverJobID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := publishEligibleAnalysis(ctx, store, store, tx, a, bookID, 0, w.clock); err != nil {
		return err
	}
	if err := store.CompleteAnalysisPublicationAttemptTx(ctx, tx, a.RunID, riverJobID); err != nil {
		return err
	}
	if err := store.CompleteAnalysisPublicationProgressTx(ctx, tx, a.OwnerID, a.RunID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// analysisFailureCode classifies a worker error as one of the stable analysis
// failure codes. A run found orphaned while running is classified separately as
// analysis_interrupted by the paths that record it.
func analysisFailureCode(err error) domain.BookPreparationCode {
	if errors.Is(err, ErrDependencyParsingUnavailable) {
		return domain.BookPreparationCodeDependencyParsingUnavailable
	}
	return domain.BookPreparationCodeAnalysisFailed
}

// requireDependencyParsing loads the service's capabilities and requires that
// the language can be dependency-parsed.
func requireDependencyParsing(ctx context.Context, provider analyzer.CapabilityProvider, language string) error {
	if provider == nil {
		return fmt.Errorf("%w: capability provider is not configured", ErrDependencyParsingUnavailable)
	}
	capabilities, err := provider.GetCapabilities(ctx)
	if err != nil {
		return fmt.Errorf("load NLP capabilities: %w", err)
	}
	if !capabilities.SupportsLanguage(language, analyzer.FeatureDepparse) {
		return fmt.Errorf("%w for language %q", ErrDependencyParsingUnavailable, language)
	}
	return nil
}

func normalizedArtifactHash(contentHash, scopeID, analysisIdentity, analyzerName, analyzerVersion, configIdentity string, result analyzer.Result) string {
	identity := strings.Join([]string{
		contentHash,
		scopeID,
		analysisIdentity,
		analyzerName,
		analyzerVersion,
		configIdentity,
		result.Language,
		result.SchemaVersion,
		result.NormalizationProfile.Name,
		result.NormalizationProfile.Version,
		result.Analysis.AnalyzerName,
		result.Analysis.AnalyzerVersion,
	}, "\x00")
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(identity)))
}

func offsetResultLocations(result *analyzer.Result, offset uint64) {
	if offset == 0 {
		return
	}
	for i := range result.Sentences {
		result.Sentences[i].Location.StartOffset += offset
		result.Sentences[i].Location.EndOffset += offset
		for j := range result.Sentences[i].Tokens {
			result.Sentences[i].Tokens[j].Location.StartOffset += offset
			result.Sentences[i].Tokens[j].Location.EndOffset += offset
		}
	}
}

func aggregateLemmas(hash string, result analyzer.Result) ([]domain.SharedLemma, error) {
	type entry struct {
		lemma analyzer.Token
		count int64
	}
	values := map[string]entry{}
	for _, sentence := range result.Sentences {
		for _, token := range sentence.Tokens {
			if token.Dependency == domain.SeparablePrefixDependency || !domain.IsAdmissibleLemma(result.Language, token.CanonicalLemma) {
				continue
			}
			raw, err := json.Marshal(token.Morphology)
			if err != nil {
				return nil, fmt.Errorf("marshal morphology for %s/%s: %w", token.CanonicalLemma, token.UPOS, err)
			}
			key := token.CanonicalLemma + "\x00" + string(token.UPOS) + "\x00" + string(raw)
			e := values[key]
			e.lemma = token
			e.count++
			values[key] = e
		}
	}
	out := make([]domain.SharedLemma, 0, len(values))
	for _, e := range values {
		raw, err := json.Marshal(e.lemma.Morphology)
		if err != nil {
			return nil, fmt.Errorf("marshal morphology for %s/%s: %w", e.lemma.CanonicalLemma, e.lemma.UPOS, err)
		}
		out = append(out, domain.SharedLemma{ContentHash: hash, Language: result.Language, CanonicalLemma: e.lemma.CanonicalLemma, UPOS: e.lemma.UPOS, Morphology: raw, Frequency: e.count})
	}
	return out, nil
}

// NewClient builds the analysis client over the default worker set, or over
// workerSets when one is given. The pool drives River, and the store is what
// every worker reads and writes through. Workers that need configuration beyond
// the store are registered on the set first, as AddPositionAnchorWorker,
// AddReadSpanPlacementWorker, AddIdiomCountsWorker and
// AddConstructionRebuildWorker are.
func NewClient(pool *pgxpool.Pool, store analysisStore, a analyzer.Analyzer, capabilities analyzer.CapabilityProvider, clock func() time.Time, workerSets ...*river.Workers) (*river.Client[pgx.Tx], error) {
	if pool == nil || store == nil || a == nil || capabilities == nil {
		return nil, errors.New("analysis client requires pool, store, analyzer, and capabilities")
	}
	jobTimeout, err := configuredJobTimeout()
	if err != nil {
		return nil, err
	}
	workers := river.NewWorkers()
	if len(workerSets) > 0 && workerSets[0] != nil {
		workers = workerSets[0]
	}
	worker := newWorker(store, clock)
	worker.Analyzer, worker.Capabilities = a, capabilities
	river.AddWorker(workers, worker)
	AddBrowseCountsWorker(workers, store, clock)
	river.AddWorker(workers, NewLookupResolutionWorker(store, clock))
	river.AddWorker(workers, &HighlightResolutionWorker{Store: store})
	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{Queue: {MaxWorkers: 1}, "study": {MaxWorkers: 2}, IdiomCountsQueue: {MaxWorkers: 1}, LookupResolutionQueue: {MaxWorkers: 1}, HighlightResolutionQueue: {MaxWorkers: 1}, PositionAnchorQueue: {MaxWorkers: 1}, ReadSpanPlacementQueue: {MaxWorkers: 1}, sourcecheck.Queue: {MaxWorkers: 1}, jobqueue.ClassicalPreparationQueue: {MaxWorkers: 1}, ClassicalTranslationQueue: {MaxWorkers: 1}, EPUBAcquisitionQueue: {MaxWorkers: 1}, jobqueue.PreparationCatchUpQueue: {MaxWorkers: 1}, jobqueue.ObjectCleanupQueue: {MaxWorkers: 1}}, Workers: workers, JobTimeout: jobTimeout,
		// Every job kind on this client, not only analysis, runs again after a
		// shutdown instead of spending an attempt.
		Middleware: []rivertype.Middleware{jobstop.Middleware()},
	})
}

func configuredJobTimeout() (time.Duration, error) {
	value, ok := os.LookupEnv(jobTimeoutEnv)
	if !ok {
		return defaultJobTimeout, nil
	}
	timeout, err := time.ParseDuration(value)
	if err != nil || timeout <= 0 {
		return 0, fmt.Errorf("%s must be a positive Go duration: %q", jobTimeoutEnv, value)
	}
	return timeout, nil
}
