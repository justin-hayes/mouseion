//go:build integration

package analysis

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The tests below drive the analysis jobs service's failure branches through
// durable state and database faults, so the wrapped errors and their named
// steps stay covered without a mock of the transaction.

// failingJobGetClient fails a River job read. The legacy status path must
// surface the read failure rather than report a zero status.
type failingJobGetClient struct {
	*river.Client[pgx.Tx]
	err error
}

func (c *failingJobGetClient) JobGet(context.Context, int64) (*rivertype.JobRow, error) {
	return nil, c.err
}

func holdAdvisoryLock(t *testing.T, ctx context.Context, pool *pgxpool.Pool, key string) {
	t.Helper()
	conn, err := pool.Acquire(ctx)
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 191))`, key)
	require.NoError(t, err)
	t.Cleanup(func() {
		//nolint:errcheck,gosec // best-effort session cleanup at test teardown.
		conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1, 191))`, key)
		conn.Release()
	})
}

func holdRowLock(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	conn, err := pool.Acquire(ctx)
	require.NoError(t, err)
	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, query, args...)
	require.NoError(t, err)
	t.Cleanup(func() {
		//nolint:errcheck,gosec // the lock is released with the test database.
		tx.Rollback(context.Background())
		conn.Release()
	})
}

func renameTable(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) {
	t.Helper()
	hidden := table + "_unavailable"
	_, err := pool.Exec(ctx, fmt.Sprintf(`ALTER TABLE %s RENAME TO %s`, table, hidden))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, restoreErr := pool.Exec(context.Background(), fmt.Sprintf(`ALTER TABLE %s RENAME TO %s`, hidden, table))
		require.NoError(t, restoreErr)
	})
}

func renameColumn(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table, column string) {
	t.Helper()
	hidden := column + "_unavailable"
	_, err := pool.Exec(ctx, fmt.Sprintf(`ALTER TABLE %s RENAME COLUMN %s TO %s`, table, column, hidden))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, restoreErr := pool.Exec(context.Background(), fmt.Sprintf(`ALTER TABLE %s RENAME COLUMN %s TO %s`, table, hidden, column))
		require.NoError(t, restoreErr)
	})
}

// rejectWrites installs a trigger that aborts the named write, so the caller's
// named step reports the failure.
func rejectWrites(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name, operation, table, message string) {
	t.Helper()
	_, err := pool.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION '%[2]s'; END $$; CREATE TRIGGER %[1]s_trg BEFORE %[3]s ON %[4]s FOR EACH ROW EXECUTE FUNCTION %[1]s()`, name, message, operation, table))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, dropErr := pool.Exec(context.Background(), fmt.Sprintf(`DROP TRIGGER %s_trg ON %s; DROP FUNCTION %s()`, name, table, name))
		require.NoError(t, dropErr)
	})
}

// rejectAtCommit installs a deferred constraint trigger, so the transaction
// succeeds statement by statement and fails when it commits.
func rejectAtCommit(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name, operation, table, message string) {
	t.Helper()
	_, err := pool.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION '%[2]s'; END $$; CREATE CONSTRAINT TRIGGER %[1]s_trg AFTER %[3]s ON %[4]s DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION %[1]s()`, name, message, operation, table))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, dropErr := pool.Exec(context.Background(), fmt.Sprintf(`DROP TRIGGER %s_trg ON %s; DROP FUNCTION %s()`, name, table, name))
		require.NoError(t, dropErr)
	})
}

type analysisErrorHarness struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	store   *persistence.PostgresStore
	owner   string
	client  *river.Client[pgx.Tx]
	service *Service
}

func newAnalysisErrorHarness(t *testing.T) *analysisErrorHarness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	t.Cleanup(cancel)
	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "analysis error store", store.Close)
	owner, err := store.CreateUser(ctx, "analysis-error-paths")
	require.NoError(t, err)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	return &analysisErrorHarness{
		ctx: ctx, pool: pool, store: store, owner: owner.ID,
		client: client, service: NewService(pool, client),
	}
}

func (h *analysisErrorHarness) source(t *testing.T, identifier string) domain.SourceMaterial {
	t.Helper()
	source, err := putAnalysisSource(h.ctx, h.store, h.owner, identifier, identifier, "Guten Tag.", "sha256:"+identifier)
	require.NoError(t, err)
	return source
}

func (h *analysisErrorHarness) submit(t *testing.T, identifier string) domain.AnalysisJobHandle {
	t.Helper()
	handle, err := h.service.SubmitAnalysis(h.ctx, h.owner, h.source(t, identifier).ID)
	require.NoError(t, err)
	return handle
}

func TestAnalysisSubmissionErrorPaths(t *testing.T) {
	t.Parallel()
	h := newAnalysisErrorHarness(t)

	t.Run("begin fails", func(t *testing.T) {
		source := h.source(t, "submit-begin")
		cancelled, cancel := context.WithCancel(h.ctx)
		cancel()
		_, err := h.service.SubmitAnalysis(cancelled, h.owner, source.ID)
		require.Error(t, err)
		require.NotErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})

	t.Run("advisory lock failure", func(t *testing.T) {
		source := h.source(t, "submit-lock")
		holdAdvisoryLock(t, h.ctx, h.pool, h.owner)
		callCtx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
		defer cancel()
		_, err := h.service.SubmitAnalysis(callCtx, h.owner, source.ID)
		require.ErrorContains(t, err, "lock analysis submission")
	})

	t.Run("completed publication check failure", func(t *testing.T) {
		handle := h.submit(t, "submit-publication")
		_, err := h.pool.Exec(h.ctx, `UPDATE analysis_runs SET state='completed',completed_at=now() WHERE owner_id=$1 AND id=$2`, h.owner, handle.RunID)
		require.NoError(t, err)
		renameTable(t, h.ctx, h.pool, "books")
		_, err = h.service.SubmitAnalysis(h.ctx, h.owner, h.source(t, "submit-publication").ID)
		require.ErrorContains(t, err, "check completed analysis publication")
	})

	t.Run("existing run check failure", func(t *testing.T) {
		source := h.source(t, "submit-existing-check")
		renameColumn(t, h.ctx, h.pool, "analysis_runs", "config_identity")
		_, err := h.service.SubmitAnalysis(h.ctx, h.owner, source.ID)
		require.ErrorContains(t, err, "check existing analysis")
	})

	t.Run("commit failure", func(t *testing.T) {
		source := h.source(t, "submit-commit")
		rejectAtCommit(t, h.ctx, h.pool, "reject_submit_commit", "INSERT", "analysis_runs", "simulated analysis commit failure")
		_, err := h.service.SubmitAnalysis(h.ctx, h.owner, source.ID)
		require.ErrorContains(t, err, "simulated analysis commit failure")
	})
}

func TestAnalysisStatusErrorPaths(t *testing.T) {
	t.Parallel()
	h := newAnalysisErrorHarness(t)

	t.Run("begin fails", func(t *testing.T) {
		handle := h.submit(t, "status-begin")
		cancelled, cancel := context.WithCancel(h.ctx)
		cancel()
		_, err := h.service.Get(cancelled, h.owner, handle.ID)
		require.Error(t, err)
	})

	t.Run("handle read fails", func(t *testing.T) {
		handle := h.submit(t, "status-handle")
		renameTable(t, h.ctx, h.pool, "analysis_jobs")
		_, err := h.service.Get(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "get analysis handle")
	})

	t.Run("attempt read fails", func(t *testing.T) {
		handle := h.submit(t, "status-attempt")
		renameTable(t, h.ctx, h.pool, "analysis_run_attempts")
		_, err := h.service.Get(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "get analysis attempt")
	})

	t.Run("finalization time read fails", func(t *testing.T) {
		handle := h.submit(t, "status-finalized")
		_, err := h.pool.Exec(h.ctx, `UPDATE analysis_runs SET state='failed',completed_at=now() WHERE owner_id=$1 AND id=$2`, h.owner, handle.RunID)
		require.NoError(t, err)
		_, err = h.pool.Exec(h.ctx, `UPDATE analysis_run_attempts SET state='failed',finalized_at=now() WHERE run_id=$1`, handle.RunID)
		require.NoError(t, err)
		renameColumn(t, h.ctx, h.pool, "analysis_run_attempts", "finalized_at")
		_, err = h.service.Get(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "get analysis finalization time")
	})

	t.Run("legacy River read fails", func(t *testing.T) {
		source := h.source(t, "status-legacy")
		job, err := h.client.Insert(h.ctx, JobArgs{OwnerID: h.owner, SourceMaterialID: source.ID, ContentHash: source.ContentHash, Language: "de"}, &river.InsertOpts{Queue: Queue, MaxAttempts: 1})
		require.NoError(t, err)
		_, err = h.pool.Exec(h.ctx, `INSERT INTO analysis_jobs(river_job_id,owner_id,source_material_id,content_hash,display_number) VALUES($1,$2,$3,$4,(SELECT COALESCE(MAX(display_number),0)+1 FROM analysis_jobs WHERE owner_id=$2))`, job.Job.ID, h.owner, source.ID, source.ContentHash)
		require.NoError(t, err)
		failing := NewService(h.pool, &failingJobGetClient{Client: h.client, err: errors.New("River read unavailable")})
		_, err = failing.Get(h.ctx, h.owner, job.Job.ID)
		require.ErrorContains(t, err, "get River job")
	})
}

func TestAnalysisCancelErrorPaths(t *testing.T) {
	t.Parallel()
	h := newAnalysisErrorHarness(t)

	t.Run("advisory lock failure", func(t *testing.T) {
		handle := h.submit(t, "cancel-lock")
		holdAdvisoryLock(t, h.ctx, h.pool, h.owner)
		callCtx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
		defer cancel()
		_, err := h.service.Cancel(callCtx, h.owner, handle.ID)
		require.ErrorContains(t, err, "lock analysis cancellation")
	})

	t.Run("run lock failure", func(t *testing.T) {
		handle := h.submit(t, "cancel-run-lock")
		holdRowLock(t, h.ctx, h.pool, `SELECT id FROM analysis_runs WHERE owner_id=$1 AND id=$2 FOR UPDATE`, h.owner, handle.RunID)
		callCtx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
		defer cancel()
		_, err := h.service.Cancel(callCtx, h.owner, handle.ID)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})

	t.Run("finalization attempt lock failure", func(t *testing.T) {
		handle := h.submit(t, "cancel-finalization-lock")
		_, err := h.pool.Exec(h.ctx, `UPDATE analysis_runs SET state='completed',completed_at=now() WHERE owner_id=$1 AND id=$2`, h.owner, handle.RunID)
		require.NoError(t, err)
		holdRowLock(t, h.ctx, h.pool, `SELECT id FROM analysis_run_attempts WHERE run_id=$1 AND state IN ('queued','running') FOR UPDATE`, handle.RunID)
		callCtx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
		defer cancel()
		_, err = h.service.Cancel(callCtx, h.owner, handle.ID)
		require.ErrorContains(t, err, "find live finalization attempt")
	})

	t.Run("finalization commit failure", func(t *testing.T) {
		handle := h.submit(t, "cancel-finalization-commit")
		_, err := h.pool.Exec(h.ctx, `UPDATE analysis_runs SET state='completed',completed_at=now() WHERE owner_id=$1 AND id=$2`, h.owner, handle.RunID)
		require.NoError(t, err)
		rejectAtCommit(t, h.ctx, h.pool, "reject_cancel_finalization_commit", "UPDATE", "analysis_run_attempts", "simulated finalization commit failure")
		_, err = h.service.Cancel(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "simulated finalization commit failure")
	})

	t.Run("active commit failure", func(t *testing.T) {
		handle := h.submit(t, "cancel-active-commit")
		rejectAtCommit(t, h.ctx, h.pool, "reject_cancel_active_commit", "UPDATE", "analysis_run_attempts", "simulated cancellation commit failure")
		_, err := h.service.Cancel(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "simulated cancellation commit failure")
	})
}

func TestAnalysisRetryErrorPaths(t *testing.T) {
	t.Parallel()
	h := newAnalysisErrorHarness(t)

	dropLiveWork := func(t *testing.T, handle domain.AnalysisJobHandle) {
		t.Helper()
		_, err := h.pool.Exec(h.ctx, `DELETE FROM analysis_run_attempts WHERE run_id=$1`, handle.RunID)
		require.NoError(t, err)
		_, err = h.pool.Exec(h.ctx, `DELETE FROM river_job WHERE id=$1`, handle.JobID)
		require.NoError(t, err)
	}
	setRunState := func(t *testing.T, handle domain.AnalysisJobHandle, state string) {
		t.Helper()
		_, err := h.pool.Exec(h.ctx, `UPDATE analysis_runs SET state=$1 WHERE owner_id=$2 AND id=$3`, state, h.owner, handle.RunID)
		require.NoError(t, err)
	}

	t.Run("unknown handle", func(t *testing.T) {
		_, err := h.service.Retry(h.ctx, h.owner, 999999)
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})

	t.Run("advisory lock failure", func(t *testing.T) {
		handle := h.submit(t, "retry-lock")
		holdAdvisoryLock(t, h.ctx, h.pool, h.owner)
		callCtx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
		defer cancel()
		_, err := h.service.Retry(callCtx, h.owner, handle.ID)
		require.ErrorContains(t, err, "lock analysis retry")
	})

	t.Run("run lock failure", func(t *testing.T) {
		handle := h.submit(t, "retry-run-lock")
		holdRowLock(t, h.ctx, h.pool, `SELECT id FROM analysis_runs WHERE owner_id=$1 AND id=$2 FOR UPDATE`, h.owner, handle.RunID)
		callCtx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
		defer cancel()
		_, err := h.service.Retry(callCtx, h.owner, handle.ID)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})

	t.Run("live job read failure", func(t *testing.T) {
		handle := h.submit(t, "retry-live-job-read")
		renameTable(t, h.ctx, h.pool, "river_job")
		_, err := h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "river_job")
	})

	t.Run("orphaned attempt write failure", func(t *testing.T) {
		handle := h.submit(t, "retry-orphaned-attempt")
		setRunState(t, handle, "running")
		dropLiveWork(t, handle)
		_, err := h.pool.Exec(h.ctx, `INSERT INTO analysis_run_attempts(run_id,owner_id,source_material_id,attempt_number,river_job_id,state) SELECT $1,$2,source_material_id,1,$3,'running' FROM analysis_runs WHERE id=$1`, handle.RunID, h.owner, handle.JobID)
		require.NoError(t, err)
		rejectWrites(t, h.ctx, h.pool, "reject_retry_orphan_attempt", "UPDATE", "analysis_run_attempts", "simulated orphan attempt write failure")
		_, err = h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "simulated orphan attempt write failure")
	})

	t.Run("queued commit failure", func(t *testing.T) {
		handle := h.submit(t, "retry-queued-commit")
		dropLiveWork(t, handle)
		rejectAtCommit(t, h.ctx, h.pool, "reject_retry_queued_commit", "INSERT", "analysis_run_attempts", "simulated retry commit failure")
		_, err := h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "simulated retry commit failure")
	})

	t.Run("requeue update failure", func(t *testing.T) {
		handle := h.submit(t, "retry-requeue-update")
		setRunState(t, handle, "failed")
		rejectWrites(t, h.ctx, h.pool, "reject_retry_requeue_update", "UPDATE", "analysis_runs", "simulated requeue update failure")
		_, err := h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "simulated requeue update failure")
	})

	t.Run("requeue arguments failure", func(t *testing.T) {
		handle := h.submit(t, "retry-requeue-args")
		setRunState(t, handle, "failed")
		renameTable(t, h.ctx, h.pool, "source_content_revisions")
		_, err := h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "source_content_revisions")
	})

	t.Run("requeue attempt read failure", func(t *testing.T) {
		handle := h.submit(t, "retry-requeue-attempt-read")
		setRunState(t, handle, "failed")
		renameTable(t, h.ctx, h.pool, "river_job")
		_, err := h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "river_job")
	})

	t.Run("requeue history failure", func(t *testing.T) {
		handle := h.submit(t, "retry-requeue-history")
		setRunState(t, handle, "failed")
		rejectWrites(t, h.ctx, h.pool, "reject_retry_requeue_history", "INSERT", "processing_history", "simulated requeue history failure")
		_, err := h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "simulated requeue history failure")
	})

	t.Run("requeue commit failure", func(t *testing.T) {
		handle := h.submit(t, "retry-requeue-commit")
		dropLiveWork(t, handle)
		setRunState(t, handle, "failed")
		rejectAtCommit(t, h.ctx, h.pool, "reject_retry_requeue_commit", "INSERT", "analysis_run_attempts", "simulated requeue commit failure")
		_, err := h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "simulated requeue commit failure")
	})

	t.Run("unknown stored state is reported", func(t *testing.T) {
		handle := h.submit(t, "retry-unknown-state")
		_, err := h.pool.Exec(h.ctx, `ALTER TABLE analysis_runs DROP CONSTRAINT analysis_runs_state_check`)
		require.NoError(t, err)
		t.Cleanup(func() {
			//nolint:errcheck,gosec // restore the row before the constraint so this cleanup cannot fail.
			h.pool.Exec(context.Background(), `UPDATE analysis_runs SET state='failed' WHERE state='paused'`)
			_, restoreErr := h.pool.Exec(context.Background(), `ALTER TABLE analysis_runs ADD CONSTRAINT analysis_runs_state_check CHECK (state = ANY (ARRAY['queued','running','completed','failed','cancelled']))`)
			require.NoError(t, restoreErr)
		})
		_, err = h.pool.Exec(h.ctx, `UPDATE analysis_runs SET state='paused' WHERE owner_id=$1 AND id=$2`, h.owner, handle.RunID)
		require.NoError(t, err)
		_, err = h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, `unknown job lifecycle state "paused"`)
	})

	t.Run("completed publication commit failure", func(t *testing.T) {
		source := h.source(t, "retry-completed-commit")
		book, err := h.store.CreateBook(h.ctx, domain.Book{OwnerID: h.owner, Title: "Retry publication commit", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
		require.NoError(t, err)
		require.NoError(t, h.store.LinkSourceToBook(h.ctx, h.owner, book.ID, source.ID))
		handle, err := h.service.SubmitAnalysis(h.ctx, h.owner, source.ID)
		require.NoError(t, err)
		require.NoError(t, h.store.PutArtifact(h.ctx, domain.NormalizedArtifact{ContentHash: source.ContentHash, Language: "de", SchemaVersion: "1", NormalizationProfile: "casefold", NormalizationVersion: "1", AnalyzerName: "fake", AnalyzerVersion: "1"}, nil))
		corpus, err := h.store.PutCorpus(h.ctx, h.owner, source.ID, source.ContentHash)
		require.NoError(t, err)
		_, err = h.pool.Exec(h.ctx, `UPDATE corpora SET analysis_run_id=$1,status='complete' WHERE owner_id=$2 AND id=$3`, handle.RunID, h.owner, corpus.ID)
		require.NoError(t, err)
		_, err = h.pool.Exec(h.ctx, `UPDATE analysis_runs SET state='completed',corpus_id=$1,completed_at=now() WHERE owner_id=$2 AND id=$3`, corpus.ID, h.owner, handle.RunID)
		require.NoError(t, err)
		_, err = h.pool.Exec(h.ctx, `UPDATE analysis_run_attempts SET state='failed',finalized_at=now() WHERE run_id=$1`, handle.RunID)
		require.NoError(t, err)
		_, err = h.pool.Exec(h.ctx, `UPDATE river_job SET state='discarded',finalized_at=now() WHERE id=$1`, handle.JobID)
		require.NoError(t, err)
		rejectAtCommit(t, h.ctx, h.pool, "reject_retry_completed_commit", "INSERT", "analysis_run_attempts", "simulated completed retry commit failure")
		_, err = h.service.Retry(h.ctx, h.owner, handle.ID)
		require.ErrorContains(t, err, "simulated completed retry commit failure")
	})
}

func TestAnalysisReconcileRunLockFailure(t *testing.T) {
	t.Parallel()
	h := newAnalysisErrorHarness(t)
	handle := h.submit(t, "reconcile-run-lock")
	holdRowLock(t, h.ctx, h.pool, `SELECT id FROM analysis_runs WHERE owner_id=$1 AND id=$2 FOR UPDATE`, h.owner, handle.RunID)
	callCtx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
	defer cancel()
	_, err := h.service.Reconcile(callCtx, h.owner, handle.ID)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestGetCompletedAnalysisErrorPaths(t *testing.T) {
	t.Parallel()
	h := newAnalysisErrorHarness(t)

	const missing = "00000000-0000-0000-0000-000000000001"

	t.Run("no service", func(t *testing.T) {
		var service *Service
		_, err := service.GetCompletedAnalysis(h.ctx, h.owner, missing, missing)
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})

	t.Run("invalid source identity", func(t *testing.T) {
		_, err := h.service.GetCompletedAnalysis(h.ctx, h.owner, "not-a-uuid", missing)
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})

	t.Run("invalid run identity", func(t *testing.T) {
		_, err := h.service.GetCompletedAnalysis(h.ctx, h.owner, missing, "not-a-uuid")
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})

	t.Run("unknown analysis", func(t *testing.T) {
		_, err := h.service.GetCompletedAnalysis(h.ctx, h.owner, missing, missing)
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})

	t.Run("query failure", func(t *testing.T) {
		renameTable(t, h.ctx, h.pool, "normalized_corpus_artifacts")
		_, err := h.service.GetCompletedAnalysis(h.ctx, h.owner, missing, missing)
		require.ErrorContains(t, err, "get completed analysis")
	})
}

func TestAnalysisResultMissingCorpus(t *testing.T) {
	t.Parallel()
	h := newAnalysisErrorHarness(t)
	source := h.source(t, "result-missing-corpus")
	job, err := h.client.Insert(h.ctx, JobArgs{OwnerID: h.owner, SourceMaterialID: source.ID, ContentHash: source.ContentHash, Language: "de"}, &river.InsertOpts{Queue: Queue, MaxAttempts: 1})
	require.NoError(t, err)
	_, err = h.pool.Exec(h.ctx, `UPDATE river_job SET state='completed',finalized_at=now() WHERE id=$1`, job.Job.ID)
	require.NoError(t, err)
	// The corpus foreign key makes a missing published row impossible through
	// normal writes; drop it for this case and restore it after deleting the row.
	_, err = h.pool.Exec(h.ctx, `ALTER TABLE analysis_jobs DROP CONSTRAINT analysis_jobs_owner_id_corpus_id_fkey`)
	require.NoError(t, err)
	t.Cleanup(func() {
		//nolint:errcheck,gosec // the row is gone before the constraint returns.
		h.pool.Exec(context.Background(), `DELETE FROM analysis_jobs WHERE river_job_id=$1`, job.Job.ID)
		_, restoreErr := h.pool.Exec(context.Background(), `ALTER TABLE analysis_jobs ADD CONSTRAINT analysis_jobs_owner_id_corpus_id_fkey FOREIGN KEY (owner_id, corpus_id) REFERENCES corpora(owner_id, id) ON DELETE SET NULL`)
		require.NoError(t, restoreErr)
	})
	_, err = h.pool.Exec(h.ctx, `INSERT INTO analysis_jobs(river_job_id,owner_id,source_material_id,content_hash,corpus_id,display_number) VALUES($1,$2,$3,$4,'00000000-0000-0000-0000-000000000001',(SELECT COALESCE(MAX(display_number),0)+1 FROM analysis_jobs WHERE owner_id=$2))`, job.Job.ID, h.owner, source.ID, source.ContentHash)
	require.NoError(t, err)
	_, err = h.service.Result(h.ctx, h.owner, job.Job.ID)
	require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
}

func TestAnalysisWaitErrorPaths(t *testing.T) {
	t.Parallel()
	h := newAnalysisErrorHarness(t)

	t.Run("status read failure", func(t *testing.T) {
		_, err := h.service.Wait(h.ctx, h.owner, 999999)
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})

	t.Run("context cancellation", func(t *testing.T) {
		handle := h.submit(t, "wait-context")
		callCtx, cancel := context.WithTimeout(h.ctx, 250*time.Millisecond)
		defer cancel()
		_, err := h.service.Wait(callCtx, h.owner, handle.ID)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

func TestInsertClassicalGenerationUnderLockOutcomes(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	_, pool := testutil.Postgres(t, ctx, persistence.Migrate)

	t.Run("preparation target missing", func(t *testing.T) {
		service := &Service{pool: pool, store: persistence.NewStore(pool), client: fakeRiverClient{}, classicalGenerationStore: &preparationStoreStub{generationTargetErr: domain.ErrNotFound}}
		handle, err := service.insertClassicalGeneration(ctx, "owner-1", "book-1")
		require.NoError(t, err)
		assert.True(t, handle.NotReady)
	})

	t.Run("current file already exists", func(t *testing.T) {
		service := &Service{pool: pool, store: persistence.NewStore(pool), client: fakeRiverClient{}, classicalGenerationStore: &preparationStoreStub{hasGenerated: true}}
		handle, err := service.insertClassicalGeneration(ctx, "owner-1", "book-1")
		require.NoError(t, err)
		assert.True(t, handle.Current)
	})
}

func TestAnalysisUpdateErrorPaths(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-error-paths")
	targetKey := func(version string) string {
		return domain.AnalysisUpdateTarget{AnalyzerName: snapshotAnalyzerName, AnalyzerVersion: snapshotAnalyzerVersion, NormalizationProfile: "casefold", NormalizationVersion: version}.Key()
	}
	bookAndSource := func(t *testing.T, slug string) (domain.Book, domain.SourceMaterial) {
		t.Helper()
		book, err := h.store.CreateBook(ctx, domain.Book{OwnerID: h.owner, Title: "Update " + slug, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
		require.NoError(t, err)
		source, err := putAnalysisSource(ctx, h.store, h.owner, "update-"+slug, book.Title, "Tag Guten Wort Ende", "sha256:update-"+slug)
		require.NoError(t, err)
		require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner, book.ID, source.ID))
		return book, source
	}

	t.Run("begin failure", func(t *testing.T) {
		cancelled, stop := context.WithCancel(ctx)
		stop()
		_, err := h.service.SubmitAnalysisUpdate(cancelled, h.owner, "book", "source", "run", "target")
		require.Error(t, err)
	})

	t.Run("advisory lock failure", func(t *testing.T) {
		holdAdvisoryLock(t, ctx, h.store.Pool(), h.owner)
		callCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		_, err := h.service.SubmitAnalysisUpdate(callCtx, h.owner, "book", "source", "run", "target")
		require.ErrorContains(t, err, "lock analysis update")
	})

	t.Run("missing Book", func(t *testing.T) {
		source, err := putAnalysisSource(ctx, h.store, h.owner, "update-missing-book", "Missing Book", "Tag Guten Wort Ende", "sha256:update-missing-book")
		require.NoError(t, err)
		_, err = h.service.SubmitAnalysisUpdate(ctx, h.owner, "00000000-0000-0000-0000-000000000099", source.ID, "run", "target")
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})

	t.Run("no published analysis", func(t *testing.T) {
		book, source := bookAndSource(t, "no-publication")
		_, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, "run", targetKey("1"))
		require.ErrorIs(t, err, domain.ErrAnalysisUpdateChanged)
	})

	t.Run("published analysis read failure", func(t *testing.T) {
		book, source := bookAndSource(t, "published-read")
		renameTable(t, ctx, h.store.Pool(), "occurrence_lemma_corrections")
		_, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, "run", targetKey("1"))
		require.ErrorContains(t, err, "load published analysis for update")
	})

	t.Run("existing handle failure", func(t *testing.T) {
		h.pipeline.set("1", "1")
		book, source, handle := h.analyzedToReadBook(t, ctx, "handle-missing")
		_, err := h.store.Pool().Exec(ctx, `DELETE FROM analysis_jobs WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, handle.RunID)
		require.NoError(t, err)
		_, err = h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, handle.RunID, targetKey("1"))
		require.ErrorContains(t, err, "load existing analysis handle")
	})

	t.Run("create run failure", func(t *testing.T) {
		h.pipeline.set("1", "1")
		book, source, handle := h.analyzedToReadBook(t, ctx, "create-failure")
		h.pipeline.set("2", "2")
		renameTable(t, ctx, h.store.Pool(), "analysis_run_attempts")
		_, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, handle.RunID, targetKey("2"))
		require.ErrorContains(t, err, "analysis_run_attempts")
	})

	t.Run("commit failure", func(t *testing.T) {
		h.pipeline.set("1", "1")
		book, source, handle := h.analyzedToReadBook(t, ctx, "commit-failure")
		h.pipeline.set("2", "2")
		rejectAtCommit(t, ctx, h.store.Pool(), "reject_update_commit", "INSERT", "analysis_runs", "simulated update commit failure")
		_, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, handle.RunID, targetKey("2"))
		require.ErrorContains(t, err, "simulated update commit failure")
	})
}
