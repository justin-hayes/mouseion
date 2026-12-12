package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// AnalysisSubmissionInputs is the immutable source data a submission turns into
// River job arguments. An empty ContentRevisionID or SnapshotID means the source
// has no extracted snapshot to analyse.
type AnalysisSubmissionInputs struct {
	OwnerID           string
	SourceMaterialID  string
	Language          string
	SourceIdentifier  string
	Title             string
	ContentRevisionID string
	ContentHash       string
	SnapshotID        string
	MediaType         string
	BookID            string
}

// AnalysisRunMatch is the newest run for a submission's immutable identity.
// Found is false when no run matches.
type AnalysisRunMatch struct {
	RunID string
	State string
	Found bool
}

// AnalysisRunHandle is the status handle recorded when a run was created.
type AnalysisRunHandle struct {
	RiverJobID    int64
	DisplayNumber int64
}

// AnalysisRunState is one run's durable state, with its latest attempt when it
// has one.
type AnalysisRunState struct {
	State        string
	FailureCode  string
	CorpusID     string
	AttemptCount int
	Attempt      *AnalysisRunAttempt
}

// AnalysisRunAttempt is one run attempt's durable state.
type AnalysisRunAttempt struct {
	Number      int
	RiverJobID  int64
	State       string
	FailureCode string
}

// AnalysisAttempt is one queued attempt to record against a run.
type AnalysisAttempt struct {
	RunID            string
	OwnerID          string
	SourceMaterialID string
	AttemptNumber    int
	RiverJobID       int64
}

// NewAnalysisRun is the immutable identity of a run a submission creates.
type NewAnalysisRun struct {
	OwnerID           string
	SourceMaterialID  string
	ContentRevisionID string
	SnapshotID        string
	AnalyzerName      string
	AnalyzerVersion   string
	ConfigIdentity    string
}

// NewAnalysisJob records the River job that runs a newly created run.
type NewAnalysisJob struct {
	RiverJobID       int64
	OwnerID          string
	SourceMaterialID string
	ContentHash      string
	AnalysisRunID    string
}

// AnalysisJobStatusRow is one analysis handle as status reads it inside its
// snapshot.
type AnalysisJobStatusRow struct {
	RiverJobID       int64
	DisplayNumber    int64
	SourceMaterialID string
	Progress         int
	CorpusID         string
	CreatedAt        time.Time
	AnalysisRunID    string
}

// AnalysisRunArguments is the immutable identity and source fields a fresh
// attempt's River job needs.
type AnalysisRunArguments struct {
	RunID             string
	AttemptCount      int
	OwnerID           string
	SourceMaterialID  string
	Language          string
	SourceIdentifier  string
	Title             string
	ContentHash       string
	ContentRevisionID string
	SnapshotID        string
	ConfigIdentity    string
}

// BeginReadOnly opens the repeatable-read, read-only transaction a status read
// uses, so its several statements see one snapshot.
func (s *PostgresStore) BeginReadOnly(ctx context.Context) (pgx.Tx, error) {
	return s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
}

// LockOwnerAnalysisTx serializes analysis submissions, retries, cancellations
// and publication for one learner with a transaction-scoped advisory lock on
// the caller's transaction (ADR 0010). The lock key is the owner namespace the
// analysis service has always used.
func (s *PostgresStore) LockOwnerAnalysisTx(ctx context.Context, tx pgx.Tx, owner string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, owner)
	return err
}

// AdmitBookForAnalysisTx locks the optional Book of a submission and reports
// domain.ErrAnalysisJobNotFound when it does not exist. The Book row lock is
// shared with current-reading transitions, so admission and the run write
// linearize with a concurrent start.
func (s *PostgresStore) AdmitBookForAnalysisTx(ctx context.Context, tx pgx.Tx, owner, bookID string) error {
	_, err := sqlcgen.New(tx).LockAnalysisBook(ctx, sqlcgen.LockAnalysisBookParams{OwnerID: owner, BookID: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return fmt.Errorf("lock Book in Reading for analysis: %w", err)
	}
	return nil
}

// AnalysisSubmissionInputsTx loads the immutable source fields a submission
// turns into River job arguments. A missing source is
// domain.ErrAnalysisJobNotFound.
func (s *PostgresStore) AnalysisSubmissionInputsTx(ctx context.Context, tx pgx.Tx, owner, sourceID string) (AnalysisSubmissionInputs, error) {
	row, err := sqlcgen.New(tx).AnalysisSubmissionInputs(ctx, sqlcgen.AnalysisSubmissionInputsParams{
		OwnerID: owner, SourceMaterialID: sourceID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return AnalysisSubmissionInputs{}, domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return AnalysisSubmissionInputs{}, fmt.Errorf("load analysis submission inputs: %w", err)
	}
	return AnalysisSubmissionInputs{
		OwnerID: row.OwnerID, SourceMaterialID: row.SourceMaterialID, Language: row.Language,
		SourceIdentifier: row.SourceIdentifier, Title: row.Title, ContentRevisionID: row.ContentRevisionID,
		ContentHash: row.ContentHash, SnapshotID: row.SnapshotID, MediaType: row.MediaType, BookID: row.BookID,
	}, nil
}

// AnalysisRunForSubmissionTx locks and returns the newest run for a submission
// identity. It reports Found=false when none exists.
func (s *PostgresStore) AnalysisRunForSubmissionTx(ctx context.Context, tx pgx.Tx, owner string, identity NewAnalysisRun) (AnalysisRunMatch, error) {
	row, err := sqlcgen.New(tx).AnalysisRunForSubmission(ctx, sqlcgen.AnalysisRunForSubmissionParams{
		OwnerID: owner, ContentRevisionID: identity.ContentRevisionID, SnapshotID: identity.SnapshotID,
		AnalyzerName: identity.AnalyzerName, AnalyzerVersion: identity.AnalyzerVersion, ConfigIdentity: identity.ConfigIdentity,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return AnalysisRunMatch{}, nil
	}
	if err != nil {
		return AnalysisRunMatch{}, fmt.Errorf("check existing analysis: %w", err)
	}
	return AnalysisRunMatch{RunID: row.RunID, State: row.State, Found: true}, nil
}

// AnalysisRunHandleTx reads the status handle recorded for a run.
func (s *PostgresStore) AnalysisRunHandleTx(ctx context.Context, tx pgx.Tx, owner, runID string) (AnalysisRunHandle, error) {
	row, err := sqlcgen.New(tx).AnalysisRunHandle(ctx, sqlcgen.AnalysisRunHandleParams{OwnerID: owner, AnalysisRunID: runID})
	if err != nil {
		return AnalysisRunHandle{}, fmt.Errorf("load existing analysis handle: %w", err)
	}
	return AnalysisRunHandle{RiverJobID: row.RiverJobID, DisplayNumber: row.DisplayNumber}, nil
}

// LiveAttemptJobTx returns the newest live River job that still has an open
// attempt for the run. River owns river_job's schema, so sqlc cannot check this
// statement.
func (s *PostgresStore) LiveAttemptJobTx(ctx context.Context, tx pgx.Tx, kind, runID string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT job.id FROM river_job job JOIN analysis_run_attempts attempt ON attempt.river_job_id=job.id AND attempt.run_id=$2::uuid AND attempt.state IN ('queued','running') WHERE job.kind=$1 AND job.args->>'run_id'=$2::text AND job.state IN ('available','pending','running','retryable','scheduled') ORDER BY job.id DESC LIMIT 1`, kind, runID).Scan(&id)
	return id, err
}

// LockAnalysisRunStateTx locks one run and returns its state.
func (s *PostgresStore) LockAnalysisRunStateTx(ctx context.Context, tx pgx.Tx, owner, runID string) (string, error) {
	return sqlcgen.New(tx).AnalysisRunStateForUpdate(ctx, sqlcgen.AnalysisRunStateForUpdateParams{OwnerID: owner, RunID: runID})
}

// FailAnalysisRunTx marks a run failed with the stable Book preparation code.
func (s *PostgresStore) FailAnalysisRunTx(ctx context.Context, tx pgx.Tx, owner, runID, failureCode string) error {
	if err := sqlcgen.New(tx).FailAnalysisRun(ctx, sqlcgen.FailAnalysisRunParams{FailureCode: failureCode, OwnerID: owner, RunID: runID}); err != nil {
		return fmt.Errorf("fail analysis run: %w", err)
	}
	return nil
}

// FailOpenAnalysisAttemptsTx fails every attempt still open for a failed run.
func (s *PostgresStore) FailOpenAnalysisAttemptsTx(ctx context.Context, tx pgx.Tx, runID, failureCode string) error {
	if err := sqlcgen.New(tx).FailOpenAnalysisAttempts(ctx, sqlcgen.FailOpenAnalysisAttemptsParams{FailureCode: failureCode, RunID: runID}); err != nil {
		return fmt.Errorf("fail analysis attempts: %w", err)
	}
	return nil
}

// IncrementAnalysisRunAttemptTx starts a fresh attempt and returns its number.
func (s *PostgresStore) IncrementAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, runID string) (int, error) {
	attempt, err := sqlcgen.New(tx).IncrementAnalysisRunAttempt(ctx, runID)
	if err != nil {
		return 0, fmt.Errorf("increment analysis attempt: %w", err)
	}
	return attempt, nil
}

// InsertAnalysisRunAttemptTx records one queued attempt against its River job.
func (s *PostgresStore) InsertAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, attempt AnalysisAttempt) error {
	if err := sqlcgen.New(tx).InsertAnalysisRunAttempt(ctx, sqlcgen.InsertAnalysisRunAttemptParams{
		RunID: attempt.RunID, OwnerID: attempt.OwnerID, SourceMaterialID: attempt.SourceMaterialID,
		AttemptNumber: attempt.AttemptNumber, RiverJobID: attempt.RiverJobID,
	}); err != nil {
		return fmt.Errorf("record analysis attempt: %w", err)
	}
	return nil
}

// AnalysisRunStateTx reads a run's durable state and, when one exists, its
// latest attempt.
func (s *PostgresStore) AnalysisRunStateTx(ctx context.Context, tx pgx.Tx, owner, runID string) (AnalysisRunState, error) {
	q := sqlcgen.New(tx)
	row, err := q.AnalysisRunState(ctx, sqlcgen.AnalysisRunStateParams{OwnerID: owner, RunID: runID})
	if err != nil {
		return AnalysisRunState{}, fmt.Errorf("get analysis run: %w", err)
	}
	run := AnalysisRunState{State: row.State, FailureCode: row.FailureCode, CorpusID: row.CorpusID, AttemptCount: row.AttemptCount}
	attempt, err := q.LatestAnalysisRunAttempt(ctx, runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return run, nil
	}
	if err != nil {
		return AnalysisRunState{}, fmt.Errorf("get analysis attempt: %w", err)
	}
	run.Attempt = &AnalysisRunAttempt{Number: attempt.AttemptNumber, RiverJobID: attempt.RiverJobID, State: attempt.State, FailureCode: attempt.FailureCode}
	return run, nil
}

// AnalysisRunAttemptFinalizedAtTx reads when a run's reported attempt
// finalized, or nil while it has not.
func (s *PostgresStore) AnalysisRunAttemptFinalizedAtTx(ctx context.Context, tx pgx.Tx, runID string, attemptNumber int) (*time.Time, error) {
	finalizedAt, err := sqlcgen.New(tx).AnalysisRunAttemptFinalizedAt(ctx, sqlcgen.AnalysisRunAttemptFinalizedAtParams{RunID: runID, AttemptNumber: attemptNumber})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // a missing attempt row means no finalization time yet
	}
	if err != nil {
		return nil, fmt.Errorf("get analysis finalization time: %w", err)
	}
	return pgTimePtr(finalizedAt), nil
}

// AnalysisJobStatusRowTx reads one analysis handle inside a status snapshot.
func (s *PostgresStore) AnalysisJobStatusRowTx(ctx context.Context, tx pgx.Tx, owner string, riverJobID int64) (AnalysisJobStatusRow, error) {
	row, err := sqlcgen.New(tx).AnalysisJobStatusRow(ctx, sqlcgen.AnalysisJobStatusRowParams{OwnerID: owner, RiverJobID: riverJobID})
	if err != nil {
		return AnalysisJobStatusRow{}, err
	}
	return AnalysisJobStatusRow{
		RiverJobID: row.RiverJobID, DisplayNumber: row.DisplayNumber, SourceMaterialID: row.SourceMaterialID,
		Progress: row.Progress, CorpusID: row.CorpusID, CreatedAt: row.CreatedAt, AnalysisRunID: row.AnalysisRunID,
	}, nil
}

// GetCompletedAnalysis reads the immutable, book-bound result of a completed
// run, only while every identity in its source, scope, run, corpus, artifact
// and job chain agrees. A missing or mismatched chain is domain.ErrNotFound.
func (s *PostgresStore) GetCompletedAnalysis(ctx context.Context, owner, sourceID, runID string) (domain.CompletedAnalysis, error) {
	row, err := s.queries().GetCompletedAnalysis(ctx, sqlcgen.GetCompletedAnalysisParams{
		OwnerID: owner, SourceMaterialID: sourceID, RunID: runID,
	})
	if err != nil {
		return domain.CompletedAnalysis{}, missing(err)
	}
	result := domain.CompletedAnalysis{
		RunID: row.RunID, OwnerID: row.RunOwnerID, SourceMaterialID: row.RunSourceMaterialID,
		SnapshotID: row.SnapshotID, AnalyzerName: row.RunAnalyzerName, AnalyzerVersion: row.RunAnalyzerVersion,
		ConfigIdentity: row.ConfigIdentity, CompletedAt: pgTimePtr(row.CompletedAt),
		JobID: row.RiverJobID, DisplayNumber: row.DisplayNumber,
	}
	result.Source = domain.SourceMaterial{
		ID: row.RunSourceMaterialID, OwnerID: row.RunOwnerID, Language: row.SourceLanguage,
		SourceIdentifier: row.SourceIdentifier, Title: row.SourceTitle, MediaType: row.MediaType,
		ContentHash: row.SourceContentDigest, ContentDigest: row.SourceContentDigest,
		ContentRevisionID: row.SourceRevisionID, ContentDigestVersion: row.SourceDigestVersion,
		CreatedAt: row.SourceCreatedAt,
	}
	result.Corpus = domain.Corpus{
		ID: row.CorpusID, OwnerID: row.RunOwnerID, SourceMaterialID: row.RunSourceMaterialID,
		ArtifactHash: row.ArtifactHash, AnalysisRunID: row.RunID, Status: row.CorpusStatus,
		CreatedAt: row.CorpusCreatedAt,
	}
	result.Artifact = domain.NormalizedArtifact{
		ContentHash: row.ArtifactHash, Language: row.ArtifactLanguage, SchemaVersion: row.ArtifactSchemaVersion,
		NormalizationProfile: row.NormalizationProfile, NormalizationVersion: row.NormalizationVersion,
		AnalyzerName: row.ArtifactAnalyzerName, AnalyzerVersion: row.ArtifactAnalyzerVersion, CreatedAt: row.ArtifactCreatedAt,
	}
	if row.AnalyzableTokenCount.Valid && row.DistinctLemmaCount.Valid {
		result.Corpus.Statistics = &domain.AnalysisStatistics{
			AnalyzableTokenCount: row.AnalyzableTokenCount.Int64,
			DistinctLemmaCount:   row.DistinctLemmaCount.Int64,
		}
		if row.SentenceCount.Valid && row.NormalizedTokenCount.Valid && row.EmptySentenceCount.Valid &&
			row.MedianSentenceTokenCount.Valid && row.P90SentenceTokenCount.Valid && row.LongSentenceCount.Valid {
			result.Corpus.Statistics.TextProfile = &domain.TextProfile{
				SentenceCount:            row.SentenceCount.Int64,
				NormalizedTokenCount:     row.NormalizedTokenCount.Int64,
				EmptySentenceCount:       row.EmptySentenceCount.Int64,
				MedianSentenceTokenCount: row.MedianSentenceTokenCount.Float64,
				P90SentenceTokenCount:    row.P90SentenceTokenCount.Int64,
				LongSentenceCount:        row.LongSentenceCount.Int64,
			}
		}
	}
	return result, nil
}

// LiveFinalizationAttemptTx returns the live finalization attempt of a
// completed run, locked for cancellation. pgx.ErrNoRows means it has none.
func (s *PostgresStore) LiveFinalizationAttemptTx(ctx context.Context, tx pgx.Tx, runID string) (int64, error) {
	return sqlcgen.New(tx).LiveFinalizationAttempt(ctx, runID)
}

// CancelAnalysisRunAttemptTx cancels one live attempt of a completed run.
func (s *PostgresStore) CancelAnalysisRunAttemptTx(ctx context.Context, tx pgx.Tx, runID string, riverJobID int64) error {
	if err := sqlcgen.New(tx).CancelAnalysisRunAttempt(ctx, sqlcgen.CancelAnalysisRunAttemptParams{RunID: runID, RiverJobID: riverJobID}); err != nil {
		return fmt.Errorf("cancel analysis finalization attempt: %w", err)
	}
	return nil
}

// CancelAnalysisRunTx cancels a queued or running run and reports whether one
// was still active to cancel.
func (s *PostgresStore) CancelAnalysisRunTx(ctx context.Context, tx pgx.Tx, owner, runID string) (bool, error) {
	updated, err := sqlcgen.New(tx).CancelAnalysisRun(ctx, sqlcgen.CancelAnalysisRunParams{OwnerID: owner, RunID: runID})
	if err != nil {
		return false, fmt.Errorf("cancel analysis run: %w", err)
	}
	return updated > 0, nil
}

// CancelOpenAnalysisAttemptsTx cancels every attempt still open for a
// cancelled run.
func (s *PostgresStore) CancelOpenAnalysisAttemptsTx(ctx context.Context, tx pgx.Tx, runID string) error {
	if err := sqlcgen.New(tx).CancelOpenAnalysisAttempts(ctx, runID); err != nil {
		return fmt.Errorf("cancel analysis attempts: %w", err)
	}
	return nil
}

// ResetAnalysisRunQueuedTx resets a failed or cancelled run for a fresh
// attempt.
func (s *PostgresStore) ResetAnalysisRunQueuedTx(ctx context.Context, tx pgx.Tx, owner, runID string) error {
	if err := sqlcgen.New(tx).ResetAnalysisRunQueued(ctx, sqlcgen.ResetAnalysisRunQueuedParams{OwnerID: owner, RunID: runID}); err != nil {
		return fmt.Errorf("reset analysis run: %w", err)
	}
	return nil
}

// RecordAnalysisRequeuedHistoryTx records a retry in operational history.
func (s *PostgresStore) RecordAnalysisRequeuedHistoryTx(ctx context.Context, tx pgx.Tx, owner string, details []byte) error {
	if err := sqlcgen.New(tx).RecordAnalysisRequeuedHistory(ctx, sqlcgen.RecordAnalysisRequeuedHistoryParams{OwnerID: owner, Details: details}); err != nil {
		return fmt.Errorf("record analysis retry history: %w", err)
	}
	return nil
}

// CreateAnalysisRunTx creates the immutable run for a submission and returns
// its ID.
func (s *PostgresStore) CreateAnalysisRunTx(ctx context.Context, tx pgx.Tx, run NewAnalysisRun) (string, error) {
	runID, err := sqlcgen.New(tx).CreateAnalysisRun(ctx, sqlcgen.CreateAnalysisRunParams{
		OwnerID: run.OwnerID, SourceMaterialID: run.SourceMaterialID, ContentRevisionID: run.ContentRevisionID,
		SnapshotID: run.SnapshotID, AnalyzerName: run.AnalyzerName, AnalyzerVersion: run.AnalyzerVersion,
		ConfigIdentity: run.ConfigIdentity,
	})
	if err != nil {
		return "", fmt.Errorf("create analysis run: %w", err)
	}
	return runID, nil
}

// CreateAnalysisJobTx records a run's River job as the owner's next display
// handle and returns the display number.
func (s *PostgresStore) CreateAnalysisJobTx(ctx context.Context, tx pgx.Tx, job NewAnalysisJob) (int64, error) {
	display, err := sqlcgen.New(tx).CreateAnalysisJob(ctx, sqlcgen.CreateAnalysisJobParams{
		RiverJobID: job.RiverJobID, OwnerID: job.OwnerID, SourceMaterialID: job.SourceMaterialID,
		ContentHash: job.ContentHash, AnalysisRunID: job.AnalysisRunID,
	})
	if err != nil {
		return 0, fmt.Errorf("record analysis job: %w", err)
	}
	return display, nil
}

// LiveAnalysisJobIDTx returns the newest live River job for a run. River owns
// river_job's schema, so sqlc cannot check this statement.
func (s *PostgresStore) LiveAnalysisJobIDTx(ctx context.Context, tx pgx.Tx, kind, owner, runID string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM river_job WHERE kind=$1 AND args->>'owner_id'=$2 AND args->>'run_id'=$3 AND state IN ('available','pending','running','retryable','scheduled') ORDER BY id DESC LIMIT 1`, kind, owner, runID).Scan(&id)
	return id, err
}

// LiveAnalysisJobID is LiveAnalysisJobIDTx on the store's pool, for the
// best-effort River cleanup that runs after the durable cancellation commits.
func (s *PostgresStore) LiveAnalysisJobID(ctx context.Context, kind, owner, runID string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM river_job WHERE kind=$1 AND args->>'owner_id'=$2 AND args->>'run_id'=$3 AND state IN ('available','pending','running','retryable','scheduled') ORDER BY id DESC LIMIT 1`, kind, owner, runID).Scan(&id)
	return id, err
}

// AnalysisRunArgumentsTx loads the immutable identity and source fields a fresh
// attempt's River job needs.
func (s *PostgresStore) AnalysisRunArgumentsTx(ctx context.Context, tx pgx.Tx, owner, runID string) (AnalysisRunArguments, error) {
	row, err := sqlcgen.New(tx).AnalysisRunArguments(ctx, sqlcgen.AnalysisRunArgumentsParams{OwnerID: owner, RunID: runID})
	if err != nil {
		return AnalysisRunArguments{}, fmt.Errorf("load analysis run arguments: %w", err)
	}
	return AnalysisRunArguments{
		RunID: row.RunID, AttemptCount: row.AttemptCount, OwnerID: row.OwnerID,
		SourceMaterialID: row.SourceMaterialID, Language: row.Language, SourceIdentifier: row.SourceIdentifier,
		Title: row.Title, ContentHash: row.ContentDigest, ContentRevisionID: row.ContentRevisionID,
		SnapshotID: row.SnapshotID, ConfigIdentity: row.ConfigIdentity,
	}, nil
}
