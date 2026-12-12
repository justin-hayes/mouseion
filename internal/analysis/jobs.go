// Package analysis implements the durable, owner-scoped analysis job API.
package analysis

import (
	"context"
	"crypto/sha256"
	"database/sql"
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
	"github.com/justin-hayes/mouseion/internal/jobstop"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/selection"
	"github.com/justin-hayes/mouseion/internal/sourcecheck"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

const (
	Queue = "analysis"
	// PreparationCatchUpQueue is the one durable switchover job that prepares
	// every Book in Reading without a current analysis.
	PreparationCatchUpQueue = "prepare_books_in_reading"
	// ClassicalGenerationCatchUpKind is the Device-file sweep that runs at
	// every startup. It shares the serial classical queue with preparation.
	ClassicalGenerationCatchUpKind = "generate_classical_library_files_in_reading"
	jobTimeoutEnv                  = "MOUSEION_ANALYSIS_JOB_TIMEOUT"
	defaultJobTimeout              = 30 * time.Minute
)

var (
	ErrEPUBRequired                 = errors.New("analysis requires an EPUB source")
	ErrDependencyParsingUnavailable = errors.New("NLP service is misconfigured: dependency parsing is unavailable")
)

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
	var riverJobID int64
	err := tx.QueryRow(ctx, `SELECT job.id FROM river_job job JOIN analysis_run_attempts attempt ON attempt.river_job_id=job.id AND attempt.run_id=$2::uuid AND attempt.state IN ('queued','running') WHERE job.kind=$1 AND job.args->>'run_id'=$2::text AND job.state IN ('available','pending','running','retryable','scheduled') ORDER BY job.id DESC LIMIT 1`, (JobArgs{}).Kind(), runID).Scan(&riverJobID)
	if err == nil {
		return riverJobID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM analysis_runs WHERE id=$1 FOR UPDATE`, runID).Scan(&state); err != nil {
		return 0, err
	}
	if state != "queued" && state != "completed" {
		if state == "running" && failOrphaned {
			_, err = tx.Exec(ctx, `UPDATE analysis_runs SET state='failed',failure_code=$2,updated_at=now(),completed_at=now() WHERE id=$1 AND state='running'`, runID, domain.BookPreparationCodeAnalysisInterrupted)
			if err == nil {
				_, err = tx.Exec(ctx, `UPDATE analysis_run_attempts SET state='failed',failure_code=$2,finalized_at=now() WHERE run_id=$1 AND state IN ('queued','running')`, runID, domain.BookPreparationCodeAnalysisInterrupted)
			}
			return 0, err
		}
		return 0, nil
	}
	var attempt int
	if err := tx.QueryRow(ctx, `UPDATE analysis_runs SET attempt_count=attempt_count+1,updated_at=now() WHERE id=$1 RETURNING attempt_count`, runID).Scan(&attempt); err != nil {
		return 0, err
	}
	args.RunID, args.Attempt = runID, attempt
	inserted, err := s.client.InsertTx(ctx, tx, args, &river.InsertOpts{Queue: Queue, MaxAttempts: 1})
	if err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO analysis_run_attempts(run_id,owner_id,source_material_id,attempt_number,river_job_id,state) VALUES($1,$2,$3,$4,$5,'queued')`, runID, args.OwnerID, args.SourceMaterialID, attempt, inserted.Job.ID); err != nil {
		return 0, err
	}
	return inserted.Job.ID, nil
}

const noNewerAnalysisRun = `NOT EXISTS (
	SELECT 1 FROM analysis_runs newer
	LEFT JOIN analysis_jobs candidate_job ON candidate_job.owner_id=r.owner_id AND candidate_job.analysis_run_id=r.id
	LEFT JOIN analysis_jobs newer_job ON newer_job.owner_id=newer.owner_id AND newer_job.analysis_run_id=newer.id
	WHERE newer.owner_id=r.owner_id AND newer.source_material_id=r.source_material_id
	  AND newer.content_revision_id=r.content_revision_id AND newer.snapshot_id=r.snapshot_id
	  AND ((candidate_job.display_number IS NOT NULL AND newer_job.display_number > candidate_job.display_number)
	    OR (candidate_job.display_number IS NULL AND newer.created_at > r.created_at))
)`

func analysisNeedsPublication(ctx context.Context, tx pgx.Tx, ownerID, runID string) (bool, error) {
	var needsPublication bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM source_materials s
		JOIN analysis_runs r ON r.owner_id=s.owner_id AND r.source_material_id=s.id
		JOIN corpora c ON c.owner_id=r.owner_id AND c.id=r.corpus_id AND c.analysis_run_id=r.id AND c.status='complete'
		JOIN books b ON b.owner_id=s.owner_id AND b.id=s.book_id
		LEFT JOIN current_analysis_identity current ON current.owner_id=b.owner_id AND current.book_id=b.id AND current.analysis_run_id=r.id
		WHERE r.owner_id=$1 AND r.id=$2
		  AND s.current_content_revision_id=r.content_revision_id AND s.current_snapshot_id=r.snapshot_id
		  AND current.analysis_run_id IS NULL
		  AND `+noNewerAnalysisRun+`
	)`, ownerID, runID).Scan(&needsPublication)
	return needsPublication, err
}

func (s *Service) retryCompletedPublicationTx(ctx context.Context, tx pgx.Tx, args JobArgs, ownerID, runID string, id, display int64) (domain.AnalysisJobHandle, bool, error) {
	needsPublication, err := analysisNeedsPublication(ctx, tx, ownerID, runID)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, fmt.Errorf("check completed analysis publication: %w", err)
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

func completePublicationAttempt(ctx context.Context, tx pgx.Tx, runID string, riverJobID int64) error {
	_, err := tx.Exec(ctx, `UPDATE analysis_run_attempts SET state='completed',failure_code=NULL,finalized_at=now() WHERE run_id=$1 AND river_job_id=$2 AND state IN ('queued','running')`, runID, riverJobID)
	return err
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("begin analysis submission: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, owner); err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("lock analysis submission: %w", err)
	}
	if err := admitToReadBookAnalysis(ctx, tx, owner, bookID); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	args, err := loadSubmissionInputs(ctx, tx, owner, bookID, sourceID)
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

// admitToReadBookAnalysis locks the optional Book and rejects the submission
// when the Book does not exist. The Book row lock is shared with current-reading
// transitions, so the check and job insertion linearize with a concurrent
// start.
func admitToReadBookAnalysis(ctx context.Context, tx pgx.Tx, owner, bookID string) error {
	if bookID == "" {
		return nil
	}
	var lockedBook string
	err := tx.QueryRow(ctx, `SELECT id::text FROM books WHERE owner_id=$1 AND id=$2 FOR UPDATE`, owner, bookID).Scan(&lockedBook)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return fmt.Errorf("lock Book in Reading for analysis: %w", err)
	}
	return nil
}

// loadSubmissionInputs loads the immutable EPUB source and its extracted-unit
// snapshot and resolves the main-text decision into the River job arguments.
func loadSubmissionInputs(ctx context.Context, tx pgx.Tx, owner, bookID, sourceID string) (JobArgs, error) {
	var args JobArgs
	var revisionID, snapshotID, mediaType string
	var sourceBookID string
	err := tx.QueryRow(ctx, `SELECT s.owner_id,s.id,s.language,s.source_identifier,s.title,
		COALESCE(r.revision_id::text,''),CASE WHEN r.digest_version=1 THEN r.content_digest ELSE s.content_hash END,
		COALESCE(s.current_snapshot_id::text,''),s.media_type,COALESCE(s.book_id::text,'')
		FROM source_materials s
		LEFT JOIN source_content_revisions r ON r.owner_id=s.owner_id AND r.source_material_id=s.id AND r.revision_id=s.current_content_revision_id
		WHERE s.owner_id=$1 AND s.id=$2`, owner, sourceID).
		Scan(&args.OwnerID, &args.SourceMaterialID, &args.Language, &args.SourceIdentifier, &args.Title, &revisionID, &args.ContentHash, &snapshotID, &mediaType, &sourceBookID)
	if errors.Is(err, pgx.ErrNoRows) {
		return JobArgs{}, domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return JobArgs{}, fmt.Errorf("load EPUB for analysis: %w", err)
	}
	if bookID != "" && sourceBookID != bookID {
		return JobArgs{}, domain.ErrAnalysisJobNotFound
	}
	if mediaType != "application/epub+zip" {
		return JobArgs{}, ErrEPUBRequired
	}
	if revisionID == "" || snapshotID == "" {
		return JobArgs{}, domain.ErrExtractedUnitsUnavailable
	}
	args.ContentRevisionID, args.SnapshotID = revisionID, snapshotID
	allUnits, err := loadSnapshotUnits(ctx, tx, owner, sourceID, revisionID, snapshotID)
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
	var runID, state string
	err := tx.QueryRow(ctx, `SELECT id::text,state FROM analysis_runs WHERE owner_id=$1 AND content_revision_id=$2 AND snapshot_id=$3 AND analyzer_name=$4 AND analyzer_version=$5 AND config_identity=$6 ORDER BY created_at DESC,id DESC LIMIT 1 FOR UPDATE`, owner, args.ContentRevisionID, args.SnapshotID, args.AnalyzerName, args.AnalyzerVersion, args.ConfigIdentity).Scan(&runID, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AnalysisJobHandle{}, false, nil
	}
	if err != nil {
		return domain.AnalysisJobHandle{}, false, fmt.Errorf("check existing analysis: %w", err)
	}
	if state == "completed" && target != nil {
		matches, err := completedRunMatches(ctx, tx, owner, runID, *target)
		if err != nil || !matches {
			return domain.AnalysisJobHandle{}, false, err
		}
	}
	var id, display int64
	if err = tx.QueryRow(ctx, `SELECT river_job_id,display_number FROM analysis_jobs WHERE owner_id=$1 AND analysis_run_id=$2`, owner, runID).Scan(&id, &display); err != nil {
		return domain.AnalysisJobHandle{}, false, fmt.Errorf("load existing analysis handle: %w", err)
	}
	switch state {
	case "queued", "running":
		return s.resumeOrRequeueExistingRun(ctx, tx, owner, args, runID, state, id, display)
	case "completed":
		retry, shouldRetry, retryErr := s.retryCompletedPublicationTx(ctx, tx, args, owner, runID, id, display)
		if retryErr != nil {
			return domain.AnalysisJobHandle{}, false, retryErr
		}
		if shouldRetry {
			return retry, true, nil
		}
	case "failed", "cancelled":
		return s.requeueExistingRun(ctx, tx, owner, args, runID, state, id, display)
	}
	return domain.AnalysisJobHandle{ID: id, JobID: id, DisplayNumber: display, RunID: runID}, true, nil
}

// resumeOrRequeueExistingRun resumes a queued or running run. A running run
// whose River work was gone has failed its orphaned attempt; it is restarted
// from that failed state, as Retry does.
func (s *Service) resumeOrRequeueExistingRun(ctx context.Context, tx pgx.Tx, owner string, args JobArgs, runID, state string, id, display int64) (domain.AnalysisJobHandle, bool, error) {
	resumed, err := s.resumeExistingRun(ctx, tx, args, runID, state)
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	if !resumed {
		return s.requeueExistingRun(ctx, tx, owner, args, runID, "failed", id, display)
	}
	return domain.AnalysisJobHandle{ID: id, JobID: id, DisplayNumber: display, RunID: runID}, true, nil
}

// resumeExistingRun attaches the submission to a queued or running run. A
// queued run resumes in place, with a fresh attempt when its River work is
// gone. A running run with live River work keeps it; one whose work is gone
// fails its orphaned attempt and reports resumed=false so the caller requeues
// it.
func (s *Service) resumeExistingRun(ctx context.Context, tx pgx.Tx, args JobArgs, runID, state string) (resumed bool, err error) {
	args.RunID = runID
	jobID, err := s.ensureAttemptTx(ctx, tx, args, runID, state == "running")
	if err != nil {
		return false, err
	}
	return state != "running" || jobID != 0, nil
}

// requeueExistingRun resets a failed or cancelled run to queued, enqueues a
// fresh attempt, and records the retry in operational history.
func (s *Service) requeueExistingRun(ctx context.Context, tx pgx.Tx, owner string, args JobArgs, runID, state string, id, display int64) (domain.AnalysisJobHandle, bool, error) {
	if _, err := tx.Exec(ctx, `UPDATE analysis_runs SET state='queued',failure_code=NULL,started_at=NULL,completed_at=NULL,updated_at=now() WHERE owner_id=$1 AND id=$2`, owner, runID); err != nil {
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
	if _, err = tx.Exec(ctx, `INSERT INTO processing_history(owner_id,operation,status,details) VALUES($1,'analysis','queued',$2)`, owner, details); err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	return domain.AnalysisJobHandle{ID: id, JobID: jobID, DisplayNumber: display, RunID: runID}, true, nil
}

// createAnalysisRun creates the immutable run for the submission's snapshot,
// enqueues its River job, and records the display handle and first attempt.
func (s *Service) createAnalysisRun(ctx context.Context, tx pgx.Tx, owner string, args JobArgs) (domain.AnalysisJobHandle, error) {
	var runID string
	if err := tx.QueryRow(ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,attempt_count) VALUES($1,$2,$3,$4,$5,$6,$7,'queued',1) RETURNING id::text`, owner, args.SourceMaterialID, args.ContentRevisionID, args.SnapshotID, args.AnalyzerName, args.AnalyzerVersion, args.ConfigIdentity).Scan(&runID); err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("create analysis run: %w", err)
	}
	args.RunID, args.Attempt = runID, 1
	inserted, err := s.client.InsertTx(ctx, tx, args, &river.InsertOpts{Queue: Queue, MaxAttempts: 1})
	if err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("enqueue analysis: %w", err)
	}
	var display int64
	if err := tx.QueryRow(ctx, `INSERT INTO analysis_jobs(river_job_id,owner_id,source_material_id,content_hash,analysis_run_id,display_number) VALUES($1,$2,$3,$4,$5::uuid,(SELECT COALESCE(MAX(display_number),0)+1 FROM analysis_jobs WHERE owner_id=$2)) RETURNING display_number`, inserted.Job.ID, owner, args.SourceMaterialID, args.ContentHash, runID).Scan(&display); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO analysis_run_attempts(run_id,owner_id,source_material_id,attempt_number,river_job_id,state) VALUES($1,$2,$3,1,$4,'queued')`, runID, owner, args.SourceMaterialID, inserted.Job.ID); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	return domain.AnalysisJobHandle{ID: inserted.Job.ID, JobID: inserted.Job.ID, DisplayNumber: display, RunID: runID}, nil
}

// Get reads the handle, its run and the run's attempt from one snapshot, so a
// worker committing between the reads cannot pair an earlier handle progress
// with a later run state.
func (s *Service) Get(ctx context.Context, owner string, id int64) (_ domain.AnalysisJobStatus, err error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("begin analysis status read: %w", err)
	}
	defer func() {
		if rollbackErr := txcleanup.Rollback(ctx, tx); rollbackErr != nil {
			err = errors.Join(err, rollbackErr)
		}
	}()
	var status domain.AnalysisJobStatus
	var runID string
	err = tx.QueryRow(ctx, `SELECT river_job_id,display_number,source_material_id::text,progress,COALESCE(corpus_id::text,''),created_at,COALESCE(analysis_run_id::text,'') FROM analysis_jobs WHERE owner_id=$1 AND river_job_id=$2`, owner, id).
		Scan(&status.ID, &status.DisplayNumber, &status.SourceMaterialID, &status.Progress, &status.CorpusID, &status.CreatedAt, &runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AnalysisJobStatus{}, domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("get analysis handle: %w", err)
	}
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
	State        string
	FailureCode  string
	CorpusID     string
	AttemptCount int
	Attempt      *analysisRunAttempt
}

type analysisRunAttempt struct {
	Number      int
	JobID       int64
	State       string
	Error       string
	FailureCode string
}

// loadRunState reads the durable state of one analysis run through q. The
// unlocked read projects what status reports and loads the latest attempt,
// which status resolves against the live River job. The locked read takes the
// run row lock used by cancellation and retry and keeps their existing
// single-column statement, so Attempt stays nil.
func (s *Service) loadRunState(ctx context.Context, q analysisQueryer, owner, runID string, lock bool) (analysisRunState, error) {
	var run analysisRunState
	if lock {
		if err := q.QueryRow(ctx, `SELECT state FROM analysis_runs WHERE owner_id=$1 AND id=$2 FOR UPDATE`, owner, runID).Scan(&run.State); err != nil {
			return analysisRunState{}, err
		}
		return run, nil
	}
	if err := q.QueryRow(ctx, `SELECT state,COALESCE(failure_code,''),COALESCE(corpus_id::text,''),attempt_count FROM analysis_runs WHERE owner_id=$1 AND id=$2`, owner, runID).
		Scan(&run.State, &run.FailureCode, &run.CorpusID, &run.AttemptCount); err != nil {
		return analysisRunState{}, fmt.Errorf("get snapshot analysis run: %w", err)
	}
	attempt := analysisRunAttempt{}
	err := q.QueryRow(ctx, `SELECT attempt_number,river_job_id,state,COALESCE(failure_code,'') FROM analysis_run_attempts WHERE run_id=$1 ORDER BY attempt_number DESC LIMIT 1`, runID).
		Scan(&attempt.Number, &attempt.JobID, &attempt.State, &attempt.FailureCode)
	if err == nil {
		run.Attempt = &attempt
		return run, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return analysisRunState{}, fmt.Errorf("get analysis attempt: %w", err)
	}
	return run, nil
}

// snapshotJobStatus projects the durable run state of a snapshot-bound analysis
// onto a status.
func (s *Service) snapshotJobStatus(ctx context.Context, q analysisQueryer, owner string, status domain.AnalysisJobStatus, runID string) (domain.AnalysisJobStatus, error) {
	run, err := s.loadRunState(ctx, q, owner, runID, false)
	if err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	status.RunID = runID
	status.Lifecycle = domain.JobLifecycleForRiverState(run.State)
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
	if attempt.State == "failed" && attempt.FailureCode != "" {
		status.FailureCode = domain.BookPreparationCode(attempt.FailureCode)
	}
	status.FinalizedAt = nil
	if run.State == "completed" {
		applyFinalizationStatus(&status, attempt)
	}
	if run.State == "completed" || run.State == "failed" || run.State == "cancelled" {
		if err := q.QueryRow(ctx, `SELECT finalized_at FROM analysis_run_attempts WHERE run_id=$1 AND attempt_number=$2`, runID, attempt.Number).Scan(&status.FinalizedAt); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return domain.AnalysisJobStatus{}, fmt.Errorf("get analysis finalization time: %w", err)
		}
	}
	return status, nil
}

// resolveFinalizationAttempt returns the finalization attempt with its
// effective state: a still-running attempt whose River job River has already
// discarded becomes failed (carrying River's last error), and one River has
// cancelled becomes cancelled. A live or unreadable River job leaves the
// durable attempt unchanged.
func (s *Service) resolveFinalizationAttempt(ctx context.Context, runState string, attempt analysisRunAttempt) analysisRunAttempt {
	if runState != "completed" || attempt.State != "running" || s.client == nil {
		return attempt
	}
	row, err := s.client.JobGet(ctx, attempt.JobID)
	if err != nil {
		return attempt
	}
	switch row.State {
	case rivertype.JobStateDiscarded:
		attempt.State = "failed"
	case rivertype.JobStateCancelled:
		attempt.State = "cancelled"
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
	case "queued", "running":
		status.Lifecycle = domain.JobLifecycleRunning
		status.State = domain.AnalysisJobStateAvailable
		if attempt.State == "running" {
			status.State = domain.AnalysisJobStateRunning
		}
	case "failed":
		status.Lifecycle = domain.JobLifecycleFailed
		status.State = domain.AnalysisJobStateDiscarded
		if attempt.FailureCode != "" {
			status.FailureCode = domain.BookPreparationCode(attempt.FailureCode)
		}
		if attempt.Error != "" {
			status.Error = attempt.Error
		}
	case "cancelled":
		status.Lifecycle = domain.JobLifecycleCancelled
		status.State = domain.AnalysisJobStateCancelled
	case "completed":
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

	var result domain.CompletedAnalysis
	var completedAt *time.Time
	var sourceCreatedAt, corpusCreatedAt, artifactCreatedAt time.Time
	var analyzableTokenCount, distinctLemmaCount, sentenceCount, normalizedTokenCount, emptySentenceCount, p90SentenceTokenCount, longSentenceCount *int64
	var medianSentenceTokenCount *float64
	var artifactHash, artifactLanguage, artifactSchemaVersion, artifactProfile, artifactNormalizationVersion, artifactAnalyzerName, artifactAnalyzerVersion string
	var sourceDigest, sourceRevisionID string
	var sourceDigestVersion int
	var snapshotID sql.NullString

	err := s.pool.QueryRow(ctx, `SELECT r.id::text,r.owner_id::text,r.source_material_id::text,r.snapshot_id::text,
		r.analyzer_name,r.analyzer_version,r.config_identity,r.completed_at,
		j.river_job_id,j.display_number,
		s.language,s.source_identifier,s.title,s.media_type,rev.content_digest,rev.revision_id::text,rev.digest_version,s.created_at,
		c.id::text,c.artifact_hash,c.status,c.analyzable_token_count,c.distinct_lemma_count,c.sentence_count,c.normalized_token_count,c.empty_sentence_count,c.median_sentence_token_count,c.p90_sentence_token_count,c.long_sentence_count,c.created_at,
		a.language,a.schema_version,a.normalization_profile,a.normalization_version,a.analyzer_name,a.analyzer_version,a.created_at
		FROM analysis_runs r
		JOIN analysis_jobs j ON j.owner_id=r.owner_id AND j.analysis_run_id=r.id AND j.source_material_id=r.source_material_id
		JOIN source_materials s ON s.owner_id=r.owner_id AND s.id=r.source_material_id
		JOIN source_content_revisions rev ON rev.owner_id=r.owner_id AND rev.source_material_id=r.source_material_id AND rev.revision_id=r.content_revision_id
		JOIN corpora c ON c.owner_id=r.owner_id AND c.id=r.corpus_id AND c.source_material_id=r.source_material_id AND c.analysis_run_id=r.id AND c.status='complete'
		JOIN normalized_corpus_artifacts a ON a.content_hash=c.artifact_hash
		WHERE r.owner_id=$1 AND r.source_material_id=$2::uuid AND r.id=$3::uuid AND r.state='completed'`, owner, sourceID, runID).
		Scan(&result.RunID, &result.OwnerID, &result.SourceMaterialID, &snapshotID,
			&result.AnalyzerName, &result.AnalyzerVersion, &result.ConfigIdentity, &completedAt,
			&result.JobID, &result.DisplayNumber,
			&result.Source.Language, &result.Source.SourceIdentifier, &result.Source.Title, &result.Source.MediaType, &sourceDigest, &sourceRevisionID, &sourceDigestVersion, &sourceCreatedAt,
			&result.Corpus.ID, &artifactHash, &result.Corpus.Status, &analyzableTokenCount, &distinctLemmaCount, &sentenceCount, &normalizedTokenCount, &emptySentenceCount, &medianSentenceTokenCount, &p90SentenceTokenCount, &longSentenceCount, &corpusCreatedAt,
			&artifactLanguage, &artifactSchemaVersion, &artifactProfile, &artifactNormalizationVersion, &artifactAnalyzerName, &artifactAnalyzerVersion, &artifactCreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CompletedAnalysis{}, domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return domain.CompletedAnalysis{}, fmt.Errorf("get completed analysis: %w", err)
	}
	result.CompletedAt = completedAt
	result.SnapshotID = snapshotID.String
	result.Source.ID = result.SourceMaterialID
	result.Source.OwnerID = result.OwnerID
	result.Source.ContentHash = sourceDigest
	result.Source.ContentDigest = sourceDigest
	result.Source.ContentRevisionID = sourceRevisionID
	result.Source.ContentDigestVersion = sourceDigestVersion
	result.Source.CreatedAt = sourceCreatedAt
	result.Corpus.OwnerID = result.OwnerID
	result.Corpus.SourceMaterialID = result.SourceMaterialID
	result.Corpus.ArtifactHash = artifactHash
	result.Corpus.AnalysisRunID = result.RunID
	result.Corpus.CreatedAt = corpusCreatedAt
	result.Artifact = domain.NormalizedArtifact{ContentHash: artifactHash, Language: artifactLanguage, SchemaVersion: artifactSchemaVersion, NormalizationProfile: artifactProfile, NormalizationVersion: artifactNormalizationVersion, AnalyzerName: artifactAnalyzerName, AnalyzerVersion: artifactAnalyzerVersion, CreatedAt: artifactCreatedAt}
	if analyzableTokenCount != nil && distinctLemmaCount != nil {
		result.Corpus.Statistics = &domain.AnalysisStatistics{AnalyzableTokenCount: *analyzableTokenCount, DistinctLemmaCount: *distinctLemmaCount}
		if sentenceCount != nil && normalizedTokenCount != nil && emptySentenceCount != nil && medianSentenceTokenCount != nil && p90SentenceTokenCount != nil && longSentenceCount != nil {
			result.Corpus.Statistics.TextProfile = &domain.TextProfile{SentenceCount: *sentenceCount, NormalizedTokenCount: *normalizedTokenCount, EmptySentenceCount: *emptySentenceCount, MedianSentenceTokenCount: *medianSentenceTokenCount, P90SentenceTokenCount: *p90SentenceTokenCount, LongSentenceCount: *longSentenceCount}
		}
	}

	return result, nil
}

// analysisStageForRunState derives the Book preparation stage a failure
// belongs to. The stage is never stored: an active or failed run is at analysis,
// and a completed run is at finalize.
func analysisStageForRunState(state string) domain.BookPreparationStage {
	if state == "completed" {
		return domain.BookPreparationStageFinalize
	}
	return domain.BookPreparationStageAnalysis
}

func logicalJobState(state string) domain.AnalysisJobState {
	switch state {
	case "queued":
		return domain.AnalysisJobStateAvailable
	case "running":
		return domain.AnalysisJobStateRunning
	case "completed":
		return domain.AnalysisJobStateCompleted
	case "cancelled":
		return domain.AnalysisJobStateCancelled
	case "failed":
		return domain.AnalysisJobStateDiscarded
	default:
		return domain.AnalysisJobStateAvailable
	}
}

func (s *Service) Result(ctx context.Context, owner string, id int64) (domain.Corpus, error) {
	status, err := s.Get(ctx, owner, id)
	if err != nil {
		return domain.Corpus{}, err
	}
	if status.State != domain.AnalysisJobStateCompleted || status.CorpusID == "" {
		return domain.Corpus{}, fmt.Errorf("analysis job %d has no result", id)
	}
	var corpus domain.Corpus
	var analyzableTokenCount, distinctLemmaCount, sentenceCount, normalizedTokenCount, emptySentenceCount, p90SentenceTokenCount, longSentenceCount *int64
	var medianSentenceTokenCount *float64
	err = s.pool.QueryRow(ctx, `SELECT id,owner_id,source_material_id,artifact_hash,COALESCE(analysis_run_id::text,''),status,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count,created_at FROM corpora WHERE owner_id=$1 AND id=$2`, owner, status.CorpusID).
		Scan(&corpus.ID, &corpus.OwnerID, &corpus.SourceMaterialID, &corpus.ArtifactHash, &corpus.AnalysisRunID, &corpus.Status, &analyzableTokenCount, &distinctLemmaCount, &sentenceCount, &normalizedTokenCount, &emptySentenceCount, &medianSentenceTokenCount, &p90SentenceTokenCount, &longSentenceCount, &corpus.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Corpus{}, domain.ErrAnalysisJobNotFound
	}
	if err == nil && analyzableTokenCount != nil && distinctLemmaCount != nil {
		corpus.Statistics = &domain.AnalysisStatistics{AnalyzableTokenCount: *analyzableTokenCount, DistinctLemmaCount: *distinctLemmaCount}
		if sentenceCount != nil && normalizedTokenCount != nil && emptySentenceCount != nil && medianSentenceTokenCount != nil && p90SentenceTokenCount != nil && longSentenceCount != nil {
			corpus.Statistics.TextProfile = &domain.TextProfile{SentenceCount: *sentenceCount, NormalizedTokenCount: *normalizedTokenCount, EmptySentenceCount: *emptySentenceCount, MedianSentenceTokenCount: *medianSentenceTokenCount, P90SentenceTokenCount: *p90SentenceTokenCount, LongSentenceCount: *longSentenceCount}
		}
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
	tx, txErr := s.pool.Begin(ctx)
	if txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if _, txErr = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, owner); txErr != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("lock analysis cancellation: %w", txErr)
	}
	run, txErr := s.loadRunState(ctx, tx, owner, status.RunID, true)
	if txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	if run.State == "completed" {
		return s.cancelCompletedFinalization(ctx, tx, owner, id, status)
	}
	return s.cancelActiveRun(ctx, tx, owner, id, status)
}

// cancelCompletedFinalization cancels the live finalization attempt of a
// completed run, leaving the immutable corpus in place.
func (s *Service) cancelCompletedFinalization(ctx context.Context, tx pgx.Tx, owner string, id int64, status domain.AnalysisJobStatus) (domain.AnalysisJobStatus, error) {
	var riverJobID int64
	txErr := tx.QueryRow(ctx, `SELECT river_job_id FROM analysis_run_attempts WHERE run_id=$1 AND state IN ('queued','running') ORDER BY attempt_number DESC LIMIT 1 FOR UPDATE`, status.RunID).Scan(&riverJobID)
	if errors.Is(txErr, pgx.ErrNoRows) {
		if txErr := tx.Commit(ctx); txErr != nil {
			return domain.AnalysisJobStatus{}, txErr
		}
		return s.Get(ctx, owner, id)
	}
	if txErr != nil {
		return domain.AnalysisJobStatus{}, fmt.Errorf("find live finalization attempt: %w", txErr)
	}
	if _, txErr = tx.Exec(ctx, `UPDATE analysis_run_attempts SET state='cancelled',failure_code=NULL,finalized_at=now() WHERE run_id=$1 AND river_job_id=$2 AND state IN ('queued','running')`, status.RunID, riverJobID); txErr != nil {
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
	updated, txErr := tx.Exec(ctx, `UPDATE analysis_runs SET state='cancelled',failure_code=NULL,updated_at=now(),completed_at=now() WHERE owner_id=$1 AND id=$2 AND state IN ('queued','running')`, owner, status.RunID)
	if txErr != nil {
		return domain.AnalysisJobStatus{}, txErr
	}
	if updated.RowsAffected() == 0 {
		if txErr := tx.Commit(ctx); txErr != nil {
			return domain.AnalysisJobStatus{}, txErr
		}
		return s.Get(ctx, owner, id)
	}
	if _, txErr = tx.Exec(ctx, `UPDATE analysis_run_attempts SET state='cancelled',failure_code=NULL,finalized_at=now() WHERE run_id=$1 AND state IN ('queued','running')`, status.RunID); txErr != nil {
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, owner); err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("lock analysis retry: %w", err)
	}
	run, err := s.loadRunState(ctx, tx, owner, status.RunID, true)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	state := run.State
	if state == "queued" || state == "running" {
		handle, orphaned, pendingErr := s.retryPendingRun(ctx, tx, owner, id, status, state)
		if pendingErr != nil {
			return domain.AnalysisJobHandle{}, pendingErr
		}
		if !orphaned {
			return handle, nil
		}
		state = "failed"
	}
	if state == "completed" {
		return s.retryCompletedRun(ctx, tx, owner, id, status)
	}
	if state != "failed" && state != "cancelled" {
		return domain.AnalysisJobHandle{}, fmt.Errorf("analysis run is not retryable from %s", state)
	}
	return s.requeueRun(ctx, tx, owner, id, status, state)
}

// retryPendingRun resumes a queued run, or a running run that still has live
// River work. It reports orphaned=true when a running run's worker is gone and
// the run was failed, so the caller requeues it from the failed state.
func (s *Service) retryPendingRun(ctx context.Context, tx pgx.Tx, owner string, id int64, status domain.AnalysisJobStatus, state string) (domain.AnalysisJobHandle, bool, error) {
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
	if state == "running" {
		_, err := tx.Exec(ctx, `UPDATE analysis_runs SET state='failed',failure_code=$3,updated_at=now(),completed_at=now() WHERE owner_id=$1 AND id=$2`, owner, status.RunID, domain.BookPreparationCodeAnalysisInterrupted)
		if err != nil {
			return domain.AnalysisJobHandle{}, false, err
		}
		_, err = tx.Exec(ctx, `UPDATE analysis_run_attempts SET state='failed',failure_code=$2,finalized_at=now() WHERE run_id=$1 AND state IN ('queued','running')`, status.RunID, domain.BookPreparationCodeAnalysisInterrupted)
		if err != nil {
			return domain.AnalysisJobHandle{}, false, err
		}
		return domain.AnalysisJobHandle{}, true, nil
	}
	args, err := snapshotArgsTx(ctx, tx, owner, status.RunID)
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
	args, err := snapshotArgsTx(ctx, tx, owner, status.RunID)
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
func (s *Service) requeueRun(ctx context.Context, tx pgx.Tx, owner string, id int64, status domain.AnalysisJobStatus, state string) (domain.AnalysisJobHandle, error) {
	if _, err := tx.Exec(ctx, `UPDATE analysis_runs SET state='queued',failure_code=NULL,started_at=NULL,completed_at=NULL,updated_at=now() WHERE owner_id=$1 AND id=$2`, owner, status.RunID); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	args, err := snapshotArgsTx(ctx, tx, owner, status.RunID)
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
	if _, err = tx.Exec(ctx, `INSERT INTO processing_history(owner_id,operation,status,details) VALUES($1,'analysis','queued',$2)`, owner, details); err != nil {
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	run, err := s.loadRunState(ctx, tx, owner, status.RunID, true)
	if err != nil {
		return domain.AnalysisJobStatus{}, err
	}
	switch run.State {
	case "queued":
		err = s.reconcileQueuedRun(ctx, tx, owner, status.RunID)
	case "running":
		err = s.reconcileRunningRun(ctx, tx, owner, status.RunID)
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
	args, err := snapshotArgsTx(ctx, tx, owner, runID)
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
	if err := failOrphanedRunningRun(ctx, tx, owner, runID); err != nil && !errors.Is(err, errOrphanedRunUpdateDeferred) {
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
func failOrphanedRunningRun(ctx context.Context, tx pgx.Tx, owner, runID string) error {
	if _, err := tx.Exec(ctx, `UPDATE analysis_runs SET state='failed',failure_code=$3,updated_at=now(),completed_at=now() WHERE owner_id=$1 AND id=$2`, owner, runID, domain.BookPreparationCodeAnalysisInterrupted); err != nil {
		return errOrphanedRunUpdateDeferred
	}
	_, err := tx.Exec(ctx, `UPDATE analysis_run_attempts SET state='failed',failure_code=$2,finalized_at=now() WHERE run_id=$1 AND state IN ('queued','running')`, runID, domain.BookPreparationCodeAnalysisInterrupted)
	return err
}

func (s *Service) liveJobID(ctx context.Context, owner, runID string) (int64, error) {
	return s.liveJobIDTx(ctx, s.pool, owner, runID)
}

type analysisQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *Service) liveJobIDTx(ctx context.Context, q analysisQueryer, owner, runID string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM river_job WHERE kind=$1 AND args->>'owner_id'=$2 AND args->>'run_id'=$3 AND state IN ('available','pending','running','retryable','scheduled') ORDER BY id DESC LIMIT 1`, (JobArgs{}).Kind(), owner, runID).Scan(&id)
	return id, err
}

func snapshotArgsTx(ctx context.Context, q analysisQueryer, owner, runID string) (JobArgs, error) {
	var args JobArgs
	err := q.QueryRow(ctx, `SELECT r.id::text,r.attempt_count,r.owner_id::text,r.source_material_id::text,
		s.language,s.source_identifier,s.title,rev.content_digest,rev.revision_id::text,r.snapshot_id::text,r.config_identity
		FROM analysis_runs r JOIN source_materials s ON s.owner_id=r.owner_id AND s.id=r.source_material_id
		JOIN source_content_revisions rev ON rev.owner_id=r.owner_id AND rev.source_material_id=r.source_material_id AND rev.revision_id=r.content_revision_id
		WHERE r.owner_id=$1 AND r.id=$2`, owner, runID).Scan(&args.RunID, &args.Attempt, &args.OwnerID, &args.SourceMaterialID, &args.Language, &args.SourceIdentifier, &args.Title, &args.ContentHash, &args.ContentRevisionID, &args.SnapshotID, &args.ConfigIdentity)
	args.AnalyzerName, args.AnalyzerVersion = snapshotAnalyzerName, snapshotAnalyzerVersion
	if args.ConfigIdentity == "" {
		args.ConfigIdentity = snapshotConfigIdentity
	}
	return args, err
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
		default:
			// The remaining domain job states are transient; keep waiting until the job settles or the context is cancelled.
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
	Pool          *pgxpool.Pool
	store         analysisStore
	Analyzer      analyzer.Analyzer
	Capabilities  analyzer.CapabilityProvider
	MaxChunkChars int
}

// analysisStore returns the store the worker uses: the one the composition root
// supplied, or a store over Pool when a test constructs the worker directly.
func (w *Worker) analysisStore() analysisStore {
	if w.store != nil {
		return w.store
	}
	return persistence.NewStore(w.Pool)
}

type snapshotUnit struct {
	SnapshotID, UnitID, ManifestID, Title, SourceHref, ResolvedHref, Text string
	Order                                                                 int
	StartOffset, EndOffset                                                uint64
	LandmarkTypes                                                         []string
}

type queryRower interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type snapshotUnitQueryer interface {
	queryRower
	QueryRow(context.Context, string, ...any) pgx.Row
}

func loadSnapshotUnits(ctx context.Context, q queryRower, owner, sourceID, revisionID, snapshotID string) ([]snapshotUnit, error) {
	return loadSnapshotUnitsWithText(ctx, q, owner, sourceID, revisionID, snapshotID, true)
}

// loadSnapshotUnitsForSelection loads the units the selection rules need. The
// text scan is skipped for snapshots without a pg-header unit, because only a
// Project Gutenberg snapshot can recognise Distributor text (ADR 0108).
func loadSnapshotUnitsForSelection(ctx context.Context, q snapshotUnitQueryer, owner, sourceID, revisionID, snapshotID string) ([]snapshotUnit, error) {
	hasHeader, err := snapshotHasGutenbergHeader(ctx, q, owner, sourceID, revisionID, snapshotID)
	if err != nil {
		return nil, err
	}
	return loadSnapshotUnitsWithText(ctx, q, owner, sourceID, revisionID, snapshotID, hasHeader)
}

const snapshotUnitsFrom = `FROM source_material_units u
	JOIN source_material_unit_snapshots snap ON snap.owner_id=u.owner_id AND snap.source_material_id=u.source_material_id AND snap.snapshot_id=u.snapshot_id AND snap.content_revision_id=$4
	WHERE u.owner_id=$1 AND u.source_material_id=$2 AND u.snapshot_id=$3 AND btrim(u.text)<>''`

func snapshotHasGutenbergHeader(ctx context.Context, q snapshotUnitQueryer, owner, sourceID, revisionID, snapshotID string) (bool, error) {
	var has bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 `+snapshotUnitsFrom+` AND u.manifest_id='pg-header')`, owner, sourceID, snapshotID, revisionID).Scan(&has); err != nil {
		return false, fmt.Errorf("find Gutenberg header unit: %w", err)
	}
	return has, nil
}

func loadSnapshotUnitsWithText(ctx context.Context, q queryRower, owner, sourceID, revisionID, snapshotID string, includeText bool) ([]snapshotUnit, error) {
	text := "''"
	if includeText {
		text = "u.text"
	}
	rows, err := q.Query(ctx, `SELECT u.snapshot_id,u.unit_id,u.unit_order,u.manifest_id,u.title,u.source_href,u.resolved_href,`+text+`,u.start_offset,u.end_offset,u.landmark_types `+snapshotUnitsFrom+`
		ORDER BY u.unit_order`, owner, sourceID, snapshotID, revisionID)
	if err != nil {
		return nil, fmt.Errorf("load extracted snapshot: %w", err)
	}
	defer rows.Close()
	var units []snapshotUnit
	lastOrder := -1
	for rows.Next() {
		var unit snapshotUnit
		var landmarkTypes []byte
		if err = rows.Scan(&unit.SnapshotID, &unit.UnitID, &unit.Order, &unit.ManifestID, &unit.Title, &unit.SourceHref, &unit.ResolvedHref, &unit.Text, &unit.StartOffset, &unit.EndOffset, &landmarkTypes); err != nil {
			return nil, fmt.Errorf("load extracted snapshot unit: %w", err)
		}
		if err = json.Unmarshal(landmarkTypes, &unit.LandmarkTypes); err != nil {
			return nil, fmt.Errorf("load extracted snapshot landmark provenance: %w", err)
		}
		if unit.UnitID == "" || unit.Order < 0 || unit.Order <= lastOrder || unit.EndOffset < unit.StartOffset {
			return nil, errors.New("extracted snapshot is invalid")
		}
		lastOrder = unit.Order
		units = append(units, unit)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("load extracted snapshot units: %w", err)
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
		provenance[i] = epub.ExtractedUnit{ID: unit.UnitID, Order: order, ManifestID: unit.ManifestID, Text: unit.Text, LandmarkTypes: unit.LandmarkTypes}
	}
	return epub.IdentifyMainText(provenance)
}

func snapshotConfigIdentityFor(decision epub.MainTextSelection) string {
	switch {
	case decision.Distributor.Excludes() && decision.LandmarkApplies:
		return mainTextDistributorConfigIdentity
	case decision.Distributor.Excludes():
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

func analysisHistoryDetails(args JobArgs, decision epub.MainTextSelection, total, selected int) ([]byte, error) {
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
func (w *Worker) beginSnapshotRun(ctx context.Context, a JobArgs, riverJobID int64) (string, error) {
	if _, err := w.Pool.Exec(ctx, `UPDATE analysis_runs SET state='running',started_at=COALESCE(started_at,now()),updated_at=now() WHERE owner_id=$1 AND id=$2 AND state='queued'`, a.OwnerID, a.RunID); err != nil {
		return "", err
	}
	if _, err := w.Pool.Exec(ctx, `UPDATE analysis_run_attempts SET state='running',started_at=COALESCE(started_at,now()) WHERE run_id=$1 AND river_job_id=$2 AND state='queued'`, a.RunID, riverJobID); err != nil {
		return "", err
	}
	var runState string
	if err := w.Pool.QueryRow(ctx, `SELECT state FROM analysis_runs WHERE owner_id=$1 AND id=$2`, a.OwnerID, a.RunID).Scan(&runState); err != nil {
		return "", err
	}
	return runState, nil
}

// recordSnapshotFailure records one failed snapshot run across the run, its
// attempt, the analysis job, and processing history. Any recording failure is
// joined onto the original work error. The run is written last: Wait and the
// status pages treat a failed run as finished, so its attempt and history must
// already be recorded when they see it.
func (w *Worker) recordSnapshotFailure(ctx context.Context, workErr error, a JobArgs, riverJobID int64) error {
	failureCtx := context.WithoutCancel(ctx)
	failureCode := analysisFailureCode(workErr)
	recordFailure := func(operation string, recordErr error) {
		if recordErr != nil {
			workErr = errors.Join(workErr, fmt.Errorf("record analysis failure in %s: %w", operation, recordErr))
		}
	}
	_, recordErr := w.Pool.Exec(failureCtx, `UPDATE analysis_run_attempts SET state=CASE WHEN state='cancelled' THEN state ELSE 'failed' END,failure_code=CASE WHEN state='cancelled' THEN failure_code ELSE $3 END,finalized_at=now() WHERE run_id=$1 AND river_job_id=$2 AND state IN ('queued','running','completed')`, a.RunID, riverJobID, failureCode)
	recordFailure("analysis attempt", recordErr)
	details, marshalErr := json.Marshal(map[string]any{"run_id": a.RunID, "attempt": a.Attempt, "failure_code": failureCode})
	if marshalErr != nil {
		recordFailure("analysis failure history encoding", marshalErr)
	} else {
		_, recordErr = w.Pool.Exec(failureCtx, `INSERT INTO processing_history(owner_id,operation,status,details,completed_at) VALUES($1,'analysis','failed',$2,now())`, a.OwnerID, details)
		recordFailure("analysis failure history", recordErr)
	}
	_, recordErr = w.Pool.Exec(failureCtx, `UPDATE analysis_runs SET state=CASE WHEN state='cancelled' THEN state ELSE 'failed' END,failure_code=CASE WHEN state='cancelled' THEN failure_code ELSE $3 END,updated_at=now(),completed_at=CASE WHEN state='cancelled' THEN completed_at ELSE now() END WHERE owner_id=$1 AND id=$2 AND state IN ('queued','running')`, a.OwnerID, a.RunID, failureCode)
	recordFailure("analysis run", recordErr)
	return workErr
}

// fetchSnapshotWork validates that the run still points at the current source
// revision, then loads and selects the units the analyzer runs on.
func (w *Worker) fetchSnapshotWork(ctx context.Context, a JobArgs) (snapshotPlan, error) {
	var valid bool
	if err := w.Pool.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM analysis_runs r JOIN source_materials s ON s.owner_id=r.owner_id AND s.id=r.source_material_id
			JOIN source_content_revisions rev ON rev.owner_id=r.owner_id AND rev.source_material_id=r.source_material_id AND rev.revision_id=r.content_revision_id
			WHERE r.id=$1 AND r.owner_id=$2 AND r.source_material_id=$3 AND r.content_revision_id=$4 AND r.snapshot_id=$5
			  AND s.current_content_revision_id=r.content_revision_id AND s.current_snapshot_id=r.snapshot_id AND rev.content_digest=$6
		)`, a.RunID, a.OwnerID, a.SourceMaterialID, a.ContentRevisionID, a.SnapshotID, a.ContentHash).Scan(&valid); err != nil {
		return snapshotPlan{}, err
	}
	if !valid {
		return snapshotPlan{}, errors.New("the source content revision is no longer current")
	}
	if err := requireDependencyParsing(ctx, w.Capabilities, a.Language); err != nil {
		return snapshotPlan{}, err
	}
	allUnits, err := loadSnapshotUnits(ctx, w.Pool, a.OwnerID, a.SourceMaterialID, a.ContentRevisionID, a.SnapshotID)
	if err != nil {
		return snapshotPlan{}, err
	}
	structure, err := persistence.LoadSnapshotStructure(ctx, w.Pool, a.OwnerID, a.SourceMaterialID, a.SnapshotID)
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
		if _, err := w.Pool.Exec(ctx, `UPDATE analysis_jobs SET progress=$2,updated_at=now() WHERE owner_id=$1 AND analysis_run_id=$3`, a.OwnerID, merge.progress(), a.RunID); err != nil {
			return err
		}
	}
	return nil
}

// persistSnapshotWork writes the analyzed corpus in one transaction. proceed is
// false when the run was cancelled or completed concurrently, so the caller
// must not finalize it.
func (w *Worker) persistSnapshotWork(ctx context.Context, a JobArgs, plan snapshotPlan, analyzed snapshotAnalysis) (proceed bool, err error) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	var runState string
	if err := tx.QueryRow(ctx, `SELECT state FROM analysis_runs WHERE owner_id=$1 AND id=$2 FOR UPDATE`, a.OwnerID, a.RunID).Scan(&runState); err != nil {
		return false, err
	}
	if runState == "cancelled" || runState == "completed" {
		return false, nil
	}
	if err := insertCorpusArtifact(ctx, tx, analyzed.artifact); err != nil {
		return false, err
	}
	if err := insertSharedLemmas(ctx, tx, analyzed.lemmas); err != nil {
		return false, err
	}
	corpusID, err := insertCompletedCorpus(ctx, tx, a, analyzed)
	if err != nil {
		return false, err
	}
	if err := persistNormalizedCorpus(ctx, tx, a.OwnerID, analyzed.result.Language, a.RunID, corpusID, analyzed.result); err != nil {
		return false, err
	}
	if err := completeSnapshotRun(ctx, tx, a, plan, analyzed.result.NativeTagScheme, analyzed.result.Analysis.NamedEntityLabels, corpusID); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// insertCorpusArtifact records the normalized artifact identity, ignoring an
// artifact that already has the same content hash.
func insertCorpusArtifact(ctx context.Context, tx pgx.Tx, artifact domain.NormalizedArtifact) error {
	_, err := tx.Exec(ctx, `INSERT INTO normalized_corpus_artifacts(content_hash,language,schema_version,normalization_profile,normalization_version,analyzer_name,analyzer_version) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(content_hash) DO NOTHING`, artifact.ContentHash, artifact.Language, artifact.SchemaVersion, artifact.NormalizationProfile, artifact.NormalizationVersion, artifact.AnalyzerName, artifact.AnalyzerVersion)
	return err
}

// insertSharedLemmas upserts the analyzed shared lemmas.
func insertSharedLemmas(ctx context.Context, tx pgx.Tx, lemmas []domain.SharedLemma) error {
	for _, lemma := range lemmas {
		if _, err := tx.Exec(ctx, `INSERT INTO shared_lemmas(content_hash,language,canonical_lemma,upos,morphology,frequency) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(content_hash,canonical_lemma,upos,morphology) DO UPDATE SET frequency=excluded.frequency`, lemma.ContentHash, lemma.Language, lemma.CanonicalLemma, lemma.UPOS, lemma.Morphology, lemma.Frequency); err != nil {
			return err
		}
	}
	return nil
}

// insertCompletedCorpus inserts the completed corpus row, or loads the existing
// one when this run already persisted it.
func insertCompletedCorpus(ctx context.Context, tx pgx.Tx, a JobArgs, analyzed snapshotAnalysis) (string, error) {
	profile := analyzed.statistics.TextProfile
	var corpusID string
	err := tx.QueryRow(ctx, `INSERT INTO corpora(owner_id,source_material_id,artifact_hash,analysis_run_id,status,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count)
		VALUES($1,$2,$3,$4::uuid,'complete',$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT(owner_id,analysis_run_id) WHERE analysis_run_id IS NOT NULL DO NOTHING RETURNING id::text`, a.OwnerID, a.SourceMaterialID, analyzed.artifact.ContentHash, a.RunID, analyzed.statistics.AnalyzableTokenCount, analyzed.statistics.DistinctLemmaCount, profile.SentenceCount, profile.NormalizedTokenCount, profile.EmptySentenceCount, profile.MedianSentenceTokenCount, profile.P90SentenceTokenCount, profile.LongSentenceCount).Scan(&corpusID)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.QueryRow(ctx, `SELECT id::text FROM corpora WHERE owner_id=$1 AND analysis_run_id=$2`, a.OwnerID, a.RunID).Scan(&corpusID); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	return corpusID, nil
}

// completeSnapshotRun records the completion history, completes the run and job,
// and takes the source Book lock before the caller commits.
func completeSnapshotRun(ctx context.Context, tx pgx.Tx, a JobArgs, plan snapshotPlan, nativeTagScheme string, namedEntityLabels []string, corpusID string) error {
	labels := append([]string{}, namedEntityLabels...)
	slices.Sort(labels)
	labels = slices.Compact(labels)
	details, err := analysisHistoryDetails(a, plan.decision, plan.totalUnits, plan.selectedUnits)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO processing_history(owner_id,corpus_id,operation,status,details,completed_at) VALUES($1,$2,'analysis','complete',$3,now())`, a.OwnerID, corpusID, details); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE analysis_runs SET state='completed',corpus_id=$3::uuid,failure_code=NULL,updated_at=now(),completed_at=now(),native_tag_scheme=$4,named_entity_labels=$5 WHERE owner_id=$1 AND id=$2 AND state<>'cancelled'`, a.OwnerID, a.RunID, corpusID, nullText(nativeTagScheme), labels); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE analysis_jobs SET corpus_id=$3::uuid,progress=100,updated_at=now() WHERE owner_id=$1 AND analysis_run_id=$2`, a.OwnerID, a.RunID, corpusID); err != nil {
		return err
	}
	// The run lock is acquired before the owner/book lock for every snapshot
	// completion. The book lock serializes replacement of one book's pointer.
	var bookID string
	if err = tx.QueryRow(ctx, `SELECT b.id::text FROM books b JOIN source_materials s ON s.owner_id=b.owner_id AND s.book_id=b.id AND s.owner_id=$1 AND s.id=$2 WHERE b.owner_id=$1 FOR UPDATE OF b`, a.OwnerID, a.SourceMaterialID).Scan(&bookID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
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
	if runState == "cancelled" {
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
	if runState == "completed" {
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
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin analysis publication: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, a.OwnerID); err != nil {
		return fmt.Errorf("lock analysis publication: %w", err)
	}
	runState, attemptState, err := lockPublicationRun(ctx, tx, a, riverJobID)
	if err != nil {
		return err
	}
	if attemptState == "cancelled" {
		return tx.Commit(ctx)
	}
	if runState != "completed" {
		return nil
	}
	bookID, found, err := lockPublicationBook(ctx, tx, a)
	if err != nil {
		return err
	}
	if !found {
		if err := completePublicationAttempt(ctx, tx, a.RunID, riverJobID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := publishEligibleAnalysis(ctx, tx, w.analysisStore(), a, bookID, 0); err != nil {
		return err
	}
	if err = completePublicationAttempt(ctx, tx, a.RunID, riverJobID); err != nil {
		return fmt.Errorf("complete analysis publication attempt: %w", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE analysis_jobs SET progress=100,updated_at=now() WHERE owner_id=$1 AND analysis_run_id=$2`, a.OwnerID, a.RunID); err != nil {
		return fmt.Errorf("complete analysis publication status: %w", err)
	}
	return tx.Commit(ctx)
}

// lockPublicationRun takes the run and attempt row locks publication needs and
// reports their states. A missing attempt leaves its state empty.
func lockPublicationRun(ctx context.Context, tx pgx.Tx, a JobArgs, riverJobID int64) (runState, attemptState string, err error) {
	if err = tx.QueryRow(ctx, `SELECT state FROM analysis_runs WHERE owner_id=$1 AND id=$2 FOR UPDATE`, a.OwnerID, a.RunID).Scan(&runState); err != nil {
		return "", "", fmt.Errorf("lock completed analysis for publication: %w", err)
	}
	if err = tx.QueryRow(ctx, `SELECT state FROM analysis_run_attempts WHERE run_id=$1 AND river_job_id=$2 FOR UPDATE`, a.RunID, riverJobID).Scan(&attemptState); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", "", fmt.Errorf("lock analysis publication attempt: %w", err)
	}
	return runState, attemptState, nil
}

// lockPublicationBook locks the Book that owns the publication's source and
// reports found=false when the source is not linked to a Book.
func lockPublicationBook(ctx context.Context, tx pgx.Tx, a JobArgs) (string, bool, error) {
	var bookID string
	err := tx.QueryRow(ctx, `SELECT b.id::text FROM books b JOIN source_materials s ON s.owner_id=b.owner_id AND s.book_id=b.id AND s.owner_id=$1 AND s.id=$2 WHERE b.owner_id=$1 FOR UPDATE OF b`, a.OwnerID, a.SourceMaterialID).Scan(&bookID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("lock Book for analysis publication: %w", err)
	}
	return bookID, true, nil
}

// publishEligibleAnalysis promotes the completed run to the Book's current
// analysis, with its Browse projection, when no newer run superseded it.
func publishEligibleAnalysis(ctx context.Context, tx pgx.Tx, store decisionCarryOverStore, a JobArgs, bookID string, riverJobID int64) error {
	var eligible bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1
		FROM analysis_runs r
		JOIN source_materials s ON s.owner_id=r.owner_id AND s.id=r.source_material_id AND s.book_id=$3
		JOIN corpora c ON c.owner_id=r.owner_id AND c.id=r.corpus_id AND c.source_material_id=r.source_material_id AND c.analysis_run_id=r.id AND c.status='complete'
		WHERE r.owner_id=$1 AND r.id=$2 AND r.state='completed'
		  AND s.current_content_revision_id=r.content_revision_id AND s.current_snapshot_id=r.snapshot_id
		  AND `+noNewerAnalysisRun+`
	)`, a.OwnerID, a.RunID, bookID).Scan(&eligible); err != nil {
		return fmt.Errorf("check completed analysis eligibility: %w", err)
	}
	if !eligible {
		return nil
	}
	var corpusID string
	if err := tx.QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, a.OwnerID, a.RunID).Scan(&corpusID); err != nil {
		return fmt.Errorf("load completed corpus for Browse projection: %w", err)
	}
	if err := carryDecisionsOntoIdenticalTokens(ctx, store, tx, a.OwnerID, bookID, a.RunID, corpusID, riverJobID); err != nil {
		return err
	}
	if err := persistence.BuildVocabularyBrowseCountsTx(ctx, tx, a.OwnerID, bookID, a.SourceMaterialID, a.RunID, corpusID, a.Language); err != nil {
		return fmt.Errorf("build Browse projection for analysis publication: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id,promoted_at)
		VALUES($1,$2,$3,$4,now())
		ON CONFLICT(owner_id,book_id) DO UPDATE SET source_material_id=excluded.source_material_id,analysis_run_id=excluded.analysis_run_id,promoted_at=excluded.promoted_at
		WHERE book_current_analyses.analysis_run_id IS DISTINCT FROM excluded.analysis_run_id`, a.OwnerID, bookID, a.SourceMaterialID, a.RunID); err != nil {
		return fmt.Errorf("publish completed analysis: %w", err)
	}
	// The Book's Idiom candidate counts are derived by their own durable job,
	// queued with the publication so it is never lost.
	if err := EnqueueIdiomCountsTx(ctx, tx, a.OwnerID, bookID, a.RunID); err != nil {
		return err
	}
	// Lookups that arrived before this analysis, or that a previous one resolved,
	// are resolved against it by their own durable job.
	if err := EnqueueLookupResolutionTx(ctx, tx, a.OwnerID, bookID); err != nil {
		return err
	}
	// Highlights that arrived before this analysis, or that a previous one
	// resolved, are resolved against it by their own durable job.
	if err := EnqueueHighlightResolutionTx(ctx, tx, a.OwnerID, bookID); err != nil {
		return err
	}
	// Position reports that arrived before this analysis, or that an earlier one
	// anchored, are anchored to its sentences by their own durable job. The job
	// re-plans Study after anchoring, since the new analysis moves positions.
	if err := EnqueuePositionAnchorsTx(ctx, tx, a.OwnerID, bookID, true); err != nil {
		return err
	}
	// Read spans that arrived before this analysis, or that an earlier one
	// placed, are placed in it by their own durable job.
	if err := EnqueueReadSpanPlacementsTx(ctx, tx, a.OwnerID, bookID); err != nil {
		return err
	}
	// A classical Book in Reading gets its device file from the cut that
	// published this analysis. The job is durable exactly when the analysis is.
	if err := EnqueueClassicalGenerationTx(ctx, tx, a.OwnerID, bookID, a.RunID); err != nil {
		return err
	}
	// The learner's withdrawn words are checked against the new analysis by
	// their own durable job: one whose evidence reappeared returns.
	if err := study.EnqueueWithdrawnReviewTx(ctx, tx, a.OwnerID, a.Language); err != nil {
		return err
	}
	// Study material is prepared as soon as the analysis is published, so the
	// first open of Study finds the first words ready.
	return study.EnqueuePlanningTx(ctx, tx, a.OwnerID, a.Language)
}

const (
	// corpusTokenParameterCount is the number of bind parameters in one
	// corpus-token INSERT row. The token batch below derives from it so the
	// batch stays under PostgreSQL's 65,535-parameter protocol limit.
	corpusTokenParameterCount               = 20
	normalizedCorpusSentenceInsertBatchSize = 500
	// unprintedNodeInsertBatchSize keeps one node INSERT (8 parameters a row)
	// under the protocol limit.
	unprintedNodeInsertBatchSize         = 65535 / 8 / 2
	normalizedCorpusTokenInsertBatchSize = 65535 / corpusTokenParameterCount
	// multiwordTokenInsertBatchSize keeps one Multiword token INSERT (9
	// parameters a row) under the protocol limit.
	multiwordTokenInsertBatchSize = 65535 / 9 / 2
	// namedEntityInsertBatchSize keeps one Named entity INSERT (7 parameters a
	// row) under the protocol limit.
	namedEntityInsertBatchSize = 65535 / 7 / 2
)

// persistNormalizedCorpus writes the normalized sentences and then the tokens
// they contain, in the caller's transaction, and refreshes their planner
// statistics.
func persistNormalizedCorpus(ctx context.Context, tx pgx.Tx, ownerID, language, runID, corpusID string, result analyzer.Result) error {
	if err := insertCorpusSentences(ctx, tx, ownerID, runID, corpusID, result.Sentences); err != nil {
		return err
	}
	// Unprinted syntax nodes go first: a token whose head is one references it.
	if err := insertCorpusUnprintedNodes(ctx, tx, ownerID, runID, corpusID, result.Sentences); err != nil {
		return err
	}
	if err := insertCorpusTokens(ctx, tx, ownerID, language, runID, corpusID, result.Sentences); err != nil {
		return err
	}
	if err := insertCorpusMultiwordTokens(ctx, tx, ownerID, runID, corpusID, result.Sentences); err != nil {
		return err
	}
	if err := insertCorpusNamedEntities(ctx, tx, ownerID, runID, corpusID, result.Sentences); err != nil {
		return err
	}
	return refreshCorpusStatistics(ctx, tx)
}

// refreshCorpusStatistics analyzes the corpus tables so queries over a corpus
// that was just written see its rows. Until autoanalyze catches up, the planner
// estimates a new run (or a first-seen language) at about one row, and the
// Browse projection read during publication can then pick a plan that runs for
// tens of minutes instead of well under a second. ANALYZE samples the caller's
// uncommitted rows, so running it inside the writing transaction is enough.
func refreshCorpusStatistics(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `ANALYZE corpus_sentences, corpus_unprinted_syntax_nodes, corpus_tokens, corpus_multiword_tokens, corpus_named_entities`); err != nil {
		return fmt.Errorf("refresh corpus planner statistics: %w", err)
	}
	return nil
}

func insertCorpusSentences(ctx context.Context, tx pgx.Tx, ownerID, runID, corpusID string, sentences []analyzer.Sentence) error {
	for start := 0; start < len(sentences); start += normalizedCorpusSentenceInsertBatchSize {
		end := min(start+normalizedCorpusSentenceInsertBatchSize, len(sentences))
		query, args, err := corpusSentenceInsert(sentences, start, end, ownerID, runID, corpusID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			return err
		}
	}
	return nil
}

// corpusSentenceInsert builds one batched corpus-sentence INSERT for the
// sentences in [start, end), including each sentence's cited sections.
func corpusSentenceInsert(sentences []analyzer.Sentence, start, end int, ownerID, runID, corpusID string) (string, []any, error) {
	var query strings.Builder
	query.WriteString(`INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset,citations) VALUES `)
	args := make([]any, 0, (end-start)*9)
	for ordinal := start; ordinal < end; ordinal++ {
		if ordinal > start {
			query.WriteString(",")
		}
		sentence := sentences[ordinal]
		startOffset, offsetErr := checked.Int64FromUint64(sentence.Location.StartOffset)
		if offsetErr != nil {
			return "", nil, fmt.Errorf("persist normalized corpus sentence %d: start offset overflows bigint: %w", ordinal, offsetErr)
		}
		endOffset, offsetErr := checked.Int64FromUint64(sentence.Location.EndOffset)
		if offsetErr != nil {
			return "", nil, fmt.Errorf("persist normalized corpus sentence %d: end offset overflows bigint: %w", ordinal, offsetErr)
		}
		citations := sentence.Citations
		if citations == nil {
			citations = []string{}
		}
		arg := len(args) + 1
		fmt.Fprintf(&query, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)", arg, arg+1, arg+2, arg+3, arg+4, arg+5, arg+6, arg+7, arg+8)
		args = append(args, ownerID, runID, corpusID, sentence.Location.SourceDocumentID, int64(ordinal), sentence.Text, startOffset, endOffset, citations)
	}
	return query.String(), args, nil
}

// corpusTokenInserter accumulates one batched corpus-token INSERT, flushing it
// when it reaches the batch size and at the end.
type corpusTokenInserter struct {
	query strings.Builder
	args  []any
	count int
}

// add validates one analyzed token and appends its row, flushing a full batch
// first.
func (b *corpusTokenInserter) add(ctx context.Context, tx pgx.Tx, ownerID, language, runID, corpusID string, sentenceOrdinal, tokenOrdinal, tokenTotal int, token analyzer.Token, nodes map[string]struct{}) error {
	if err := validateCorpusToken(sentenceOrdinal, tokenOrdinal, tokenTotal, token, nodes); err != nil {
		return err
	}
	if b.count == normalizedCorpusTokenInsertBatchSize {
		if err := b.flush(ctx, tx); err != nil {
			return err
		}
	}
	if b.count == 0 {
		b.query.WriteString(`INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword,search_key,native_tag,head_unprinted_node) VALUES `)
	} else {
		b.query.WriteString(",")
	}
	tuple, rowArgs, err := corpusTokenRow(ownerID, language, runID, corpusID, sentenceOrdinal, tokenOrdinal, len(b.args)+1, token)
	if err != nil {
		return err
	}
	b.query.WriteString(tuple)
	b.args = append(b.args, rowArgs...)
	b.count++
	return nil
}

// flush writes the accumulated tokens, if any.
func (b *corpusTokenInserter) flush(ctx context.Context, tx pgx.Tx) error {
	if b.count == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, b.query.String(), b.args...); err != nil {
		return err
	}
	b.query.Reset()
	b.args = b.args[:0]
	b.count = 0
	return nil
}

func insertCorpusTokens(ctx context.Context, tx pgx.Tx, ownerID, language, runID, corpusID string, sentences []analyzer.Sentence) error {
	var batch corpusTokenInserter
	for sentenceOrdinal, sentence := range sentences {
		nodes, err := validateUnprintedNodes(sentenceOrdinal, len(sentence.Tokens), sentence.UnprintedNodes)
		if err != nil {
			return err
		}
		for tokenOrdinal, token := range sentence.Tokens {
			if err := batch.add(ctx, tx, ownerID, language, runID, corpusID, sentenceOrdinal, tokenOrdinal, len(sentence.Tokens), token, nodes); err != nil {
				return err
			}
		}
	}
	return batch.flush(ctx, tx)
}

// validateCorpusToken rejects an analyzed token whose dependency or head cannot
// describe the sentence it belongs to. nodes holds the source ids of the
// sentence's unprinted syntax nodes.
func validateCorpusToken(sentenceOrdinal, tokenOrdinal, tokenTotal int, token analyzer.Token, nodes map[string]struct{}) error {
	if token.Dependency == "" {
		return fmt.Errorf("persist normalized corpus token %d in sentence %d: dependency is required", tokenOrdinal, sentenceOrdinal)
	}
	if int64(token.Head) >= int64(tokenTotal) {
		return fmt.Errorf("persist normalized corpus token %d in sentence %d: head ordinal %d is out of range", tokenOrdinal, sentenceOrdinal, token.Head)
	}
	if token.Dependency == "root" && int64(token.Head) != int64(tokenOrdinal) {
		return fmt.Errorf("persist normalized corpus token %d in sentence %d: root must be self-headed", tokenOrdinal, sentenceOrdinal)
	}
	if token.HeadUnprintedNode != "" {
		if int64(token.Head) != int64(tokenOrdinal) {
			return fmt.Errorf("persist normalized corpus token %d in sentence %d: a token headed by an unprinted node must be self-headed", tokenOrdinal, sentenceOrdinal)
		}
		if _, ok := nodes[token.HeadUnprintedNode]; !ok {
			return fmt.Errorf("persist normalized corpus token %d in sentence %d: head names no unprinted node", tokenOrdinal, sentenceOrdinal)
		}
	}
	return nil
}

// validateUnprintedNodes checks one sentence's unprinted syntax nodes and
// returns their source ids. A node needs a source id and a relation, at most one
// head, a printed head inside the sentence and an unprinted head that is one of
// the sentence's nodes.
func validateUnprintedNodes(sentenceOrdinal, tokenTotal int, nodes []analyzer.UnprintedSyntaxNode) (map[string]struct{}, error) {
	ids := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if node.SourceID == "" {
			return nil, fmt.Errorf("persist unprinted syntax node in sentence %d: source id is required", sentenceOrdinal)
		}
		if _, duplicate := ids[node.SourceID]; duplicate {
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: duplicate source id", node.SourceID, sentenceOrdinal)
		}
		ids[node.SourceID] = struct{}{}
	}
	for _, node := range nodes {
		switch {
		case node.Dependency == "":
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: dependency is required", node.SourceID, sentenceOrdinal)
		case node.HeadTokenOrdinal != nil && node.HeadUnprintedNode != "":
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: node has both a printed and an unprinted head", node.SourceID, sentenceOrdinal)
		case node.HeadTokenOrdinal != nil && int64(*node.HeadTokenOrdinal) >= int64(tokenTotal):
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: head ordinal %d is out of range", node.SourceID, sentenceOrdinal, *node.HeadTokenOrdinal)
		}
		if _, ok := ids[node.HeadUnprintedNode]; node.HeadUnprintedNode != "" && !ok {
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: head names no unprinted node", node.SourceID, sentenceOrdinal)
		}
	}
	return ids, nil
}

// insertCorpusUnprintedNodes writes every sentence's unprinted syntax nodes in
// batches. It writes nothing for a run without any.
func insertCorpusUnprintedNodes(ctx context.Context, tx pgx.Tx, ownerID, runID, corpusID string, sentences []analyzer.Sentence) error {
	var batch unprintedNodeBatch
	for sentenceOrdinal, sentence := range sentences {
		for _, node := range sentence.UnprintedNodes {
			batch.add(ownerID, runID, corpusID, sentenceOrdinal, node)
			if batch.rows == unprintedNodeInsertBatchSize {
				if err := batch.flush(ctx, tx); err != nil {
					return err
				}
			}
		}
	}
	return batch.flush(ctx, tx)
}

// unprintedNodeBatch accumulates one batched unprinted-node INSERT.
type unprintedNodeBatch struct {
	query strings.Builder
	args  []any
	rows  int
}

// add appends one node's row. A head the node does not have is a NULL.
func (b *unprintedNodeBatch) add(ownerID, runID, corpusID string, sentenceOrdinal int, node analyzer.UnprintedSyntaxNode) {
	if b.rows > 0 {
		b.query.WriteString(",")
	}
	arg := len(b.args) + 1
	fmt.Fprintf(&b.query, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)", arg, arg+1, arg+2, arg+3, arg+4, arg+5, arg+6, arg+7)
	var headToken, headNode any
	if node.HeadTokenOrdinal != nil {
		headToken = int64(*node.HeadTokenOrdinal)
	}
	if node.HeadUnprintedNode != "" {
		headNode = node.HeadUnprintedNode
	}
	b.args = append(b.args, ownerID, runID, corpusID, int64(sentenceOrdinal), node.SourceID, node.Dependency, headToken, headNode)
	b.rows++
}

// flush writes the accumulated rows, if any, and clears the batch.
func (b *unprintedNodeBatch) flush(ctx context.Context, tx pgx.Tx) error {
	if b.rows == 0 {
		return nil
	}
	statement := `INSERT INTO corpus_unprinted_syntax_nodes(owner_id,analysis_run_id,corpus_id,sentence_ordinal,source_id,dependency,head_token_ordinal,head_unprinted_node) VALUES ` + b.query.String()
	if _, err := tx.Exec(ctx, statement, b.args...); err != nil {
		return err
	}
	b.query.Reset()
	b.args = b.args[:0]
	b.rows = 0
	return nil
}

// corpusTokenRow builds the INSERT value tuple and arguments for one analyzed
// token's row: its identity and morphology, and its checked offsets. firstArg is
// the one-based parameter index the tuple starts at.
func corpusTokenRow(ownerID, language, runID, corpusID string, sentenceOrdinal, tokenOrdinal, firstArg int, token analyzer.Token) (string, []any, error) {
	morphology := token.Morphology
	if morphology == nil {
		morphology = map[string]string{}
	}
	morphologyJSON, err := json.Marshal(morphology)
	if err != nil {
		return "", nil, err
	}
	startOffset, offsetErr := checked.Int64FromUint64(token.Location.StartOffset)
	if offsetErr != nil {
		return "", nil, fmt.Errorf("persist normalized corpus token %d in sentence %d: start offset overflows bigint: %w", tokenOrdinal, sentenceOrdinal, offsetErr)
	}
	endOffset, offsetErr := checked.Int64FromUint64(token.Location.EndOffset)
	if offsetErr != nil {
		return "", nil, fmt.Errorf("persist normalized corpus token %d in sentence %d: end offset overflows bigint: %w", tokenOrdinal, sentenceOrdinal, offsetErr)
	}
	// A token headed by a printed token or the root stores NULL, not ''.
	var headUnprintedNode any
	if token.HeadUnprintedNode != "" {
		headUnprintedNode = token.HeadUnprintedNode
	}
	var tuple strings.Builder
	fmt.Fprintf(&tuple, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)", firstArg, firstArg+1, firstArg+2, firstArg+3, firstArg+4, firstArg+5, firstArg+6, firstArg+7, firstArg+8, firstArg+9, firstArg+10, firstArg+11, firstArg+12, firstArg+13, firstArg+14, firstArg+15, firstArg+16, firstArg+17, firstArg+18, firstArg+19)
	args := []any{ownerID, language, runID, corpusID, int64(sentenceOrdinal), int64(tokenOrdinal), token.Surface, token.RawLemma, token.CanonicalLemma, token.UPOS, token.Dependency, int64(token.Head), morphologyJSON, startOffset, endOffset, token.LexicalDiscriminator, token.Headword, token.SearchKey, nullText(token.NativeTag), headUnprintedNode}
	return tuple.String(), args, nil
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

// nullText stores NULL for an empty string and the string otherwise: the one
// conversion for a nullable text column whose "none" is empty in Go.
func nullText(value string) any {
	if value == "" {
		return nil
	}
	return value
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
			key := token.CanonicalLemma + "\x00" + token.UPOS + "\x00" + string(raw)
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
// workerSets when one is given. Workers that need configuration beyond the pool
// are registered on the set first, as AddPositionAnchorWorker,
// AddReadSpanPlacementWorker and AddIdiomCountsWorker are.
func NewClient(pool *pgxpool.Pool, a analyzer.Analyzer, capabilities analyzer.CapabilityProvider, workerSets ...*river.Workers) (*river.Client[pgx.Tx], error) {
	if pool == nil || a == nil || capabilities == nil {
		return nil, errors.New("analysis client requires pool, analyzer, and capabilities")
	}
	jobTimeout, err := configuredJobTimeout()
	if err != nil {
		return nil, err
	}
	workers := river.NewWorkers()
	if len(workerSets) > 0 && workerSets[0] != nil {
		workers = workerSets[0]
	}
	river.AddWorker(workers, &Worker{Pool: pool, Analyzer: a, Capabilities: capabilities})
	river.AddWorker(workers, &BrowseCountsRebuildWorker{Pool: pool})
	river.AddWorker(workers, &LookupResolutionWorker{Pool: pool})
	river.AddWorker(workers, &HighlightResolutionWorker{Pool: pool})
	river.AddWorker(workers, &ConstructionRebuildWorker{Pool: pool})
	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{Queue: {MaxWorkers: 1}, "study": {MaxWorkers: 2}, IdiomCountsQueue: {MaxWorkers: 1}, LookupResolutionQueue: {MaxWorkers: 1}, HighlightResolutionQueue: {MaxWorkers: 1}, PositionAnchorQueue: {MaxWorkers: 1}, ReadSpanPlacementQueue: {MaxWorkers: 1}, sourcecheck.Queue: {MaxWorkers: 1}, ClassicalPreparationQueue: {MaxWorkers: 1}, ClassicalTranslationQueue: {MaxWorkers: 1}, EPUBAcquisitionQueue: {MaxWorkers: 1}, PreparationCatchUpQueue: {MaxWorkers: 1}}, Workers: workers, JobTimeout: jobTimeout,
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
