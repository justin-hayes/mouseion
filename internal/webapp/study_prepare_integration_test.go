//go:build integration

package webapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"
)

// maxPreparationJobs bounds how many preparation jobs one prepare call works.
// It is generous for any fixture: the largest seeds a few dozen words, each of
// which needs at most its material job and, when a Review context is enabled,
// its context job. A job that keeps queueing more work therefore fails the test
// instead of hanging it.
const maxPreparationJobs = 200

// preparationKinds are the three Study preparation jobs the prepare step works.
// The day-rollover job is deliberately absent: its day boundary is scheduled and
// is never run early.
var preparationKinds = []string{
	(study.PlanPreparationArgs{}).Kind(),
	(study.PrepareMaterialArgs{}).Kind(),
	(study.PrepareReviewContextArgs{}).Kind(),
}

// runnablePreparationStates are the states a preparation job can be worked in.
// A retryable job and one scheduled for a retry are run at once, as the harness
// has always retried its deliberate provider failure without a backoff.
var runnablePreparationStates = []string{
	string(rivertype.JobStateAvailable),
	string(rivertype.JobStateRetryable),
	string(rivertype.JobStateScheduled),
}

// livePreparationStates are the states a Study preparation job has not settled
// in: the runnable ones and the two a worked job holds while River works it.
var livePreparationStates = []string{
	string(rivertype.JobStateAvailable),
	string(rivertype.JobStatePending),
	string(rivertype.JobStateRetryable),
	string(rivertype.JobStateScheduled),
	string(rivertype.JobStateRunning),
}

// preparationWorkers are the Study workers the prepare step runs in-process. It
// works an existing job row and applies River's state transitions through the
// driver's own SQL, so completion, retry, discard and uniqueness behave as under
// a running client, with no client started.
//
// It does not use rivertest.WorkJob: importing rivertest pulls
// go.uber.org/goleak into go.mod, which needs human review. The loop applies the
// same JobUpdateFull and JobSetStateIfRunningMany SQL that rivertest runs.
// Unlike a running client it does not recover a worker panic, handle a
// JobCancelError, or honour a worker's own NextRetry; no Study worker does those,
// and the harness fails fast instead of retrying a broken fixture.
type preparationWorkers struct {
	driver        *riverpgxv5.Driver
	plan          *study.PlanWorker
	material      *study.MaterialWorker
	reviewContext *study.ReviewContextWorker
}

// newPreparationWorkers holds the workers the harness registers with its River
// client. The harness constructs the material and Review-context workers itself
// rather than through AddMaterialWorker and AddReviewContextWorker because those
// return nothing to hold.
func newPreparationWorkers(store *persistence.PostgresStore, plan *study.PlanWorker, material *study.MaterialWorker, reviewContext *study.ReviewContextWorker) preparationWorkers {
	return preparationWorkers{
		driver:        riverpgxv5.New(store.Pool()),
		plan:          plan,
		material:      material,
		reviewContext: reviewContext,
	}
}

// prepare leaves the learner's Study material settled for language without a
// River client. It plans through the real Study service, then works each queued
// planning, material and Review-context job in River's fetch order: priority,
// then scheduled time, then ID. It works a retryable or retry-scheduled job at
// once, commits each job's transaction as a real run would, and stops when no
// preparation job is runnable. It fails the test at once with the pending-jobs
// report when a job is snoozed, when its attempts run out unexpectedly, or when
// preparation has not converged within maxPreparationJobs. It can be called
// again later in a test, after a grade, a read or a correction.
func (s *studyHarness) prepare(language string) {
	s.t.Helper()
	if err := s.prepareErr(language); err != nil {
		s.t.Fatal(err)
	}
}

// prepareErr is prepare, returning its failure to the caller so a test can
// assert the report.
func (s *studyHarness) prepareErr(language string) error {
	s.t.Helper()
	if err := s.planner.PlanPreparation(s.ctx, s.owner.ID, language); err != nil {
		return err
	}
	for worked := 0; ; worked++ {
		tx, job, ok := s.nextPreparationJob()
		if !ok {
			break
		}
		if worked >= maxPreparationJobs {
			_ = tx.Rollback(s.ctx) //nolint:errcheck // roll back the held fetch before failing the test
			return fmt.Errorf("preparation did not converge after %d jobs; still pending: %s", maxPreparationJobs, s.pendingStudyJobs())
		}
		workErr, state, err := s.workPreparationJob(tx, job)
		if err != nil {
			return err
		}
		if workErr != nil {
			if snooze, snoozed := errors.AsType[*rivertype.JobSnoozeError](workErr); snoozed {
				return fmt.Errorf("preparation job %d (%s) was snoozed for %s: %s", job.ID, job.Kind, snooze.Duration, s.pendingStudyJobs())
			}
			if state == rivertype.JobStateDiscarded {
				return fmt.Errorf("preparation job %d (%s) used its attempts: %s", job.ID, job.Kind, s.pendingStudyJobs())
			}
		}
	}
	// A job another client is running, or one parked pending, can never be
	// worked here. Report it rather than leave the test waiting.
	if report := s.pendingStudyJobs(); report != "" {
		return fmt.Errorf("preparation did not settle: %s", report)
	}
	return nil
}

// nextPreparationJob takes the next runnable Study preparation job in River's
// fetch order, holding the row in a transaction the caller commits once the
// worker has run. It reports false when none is runnable.
func (s *studyHarness) nextPreparationJob() (pgx.Tx, *rivertype.JobRow, bool) {
	s.t.Helper()
	tx, err := s.store.Pool().Begin(s.ctx)
	require.NoError(s.t, err)
	var (
		attemptedBy []string
		state       string
	)
	job := &rivertype.JobRow{}
	err = tx.QueryRow(s.ctx, `
SELECT id, attempt, COALESCE(attempted_by, '{}'), args, kind, state::text, priority, scheduled_at, max_attempts
  FROM river_job
 WHERE kind = ANY($1::text[]) AND state::text = ANY($2::text[])
 ORDER BY priority, scheduled_at, id
 LIMIT 1
 FOR UPDATE SKIP LOCKED`,
		preparationKinds, runnablePreparationStates,
	).Scan(&job.ID, &job.Attempt, &attemptedBy, &job.EncodedArgs, &job.Kind, &state, &job.Priority, &job.ScheduledAt, &job.MaxAttempts)
	if err != nil {
		require.NoError(s.t, tx.Rollback(s.ctx))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, false
		}
		require.NoError(s.t, err)
	}
	job.State = rivertype.JobState(state)
	job.AttemptedBy = attemptedBy
	return tx, job, true
}

// workPreparationJob works one job and commits the transaction that records its
// outcome. It returns the worker's error and the state River recorded, so the
// caller can report a snooze or a discard.
func (s *studyHarness) workPreparationJob(tx pgx.Tx, job *rivertype.JobRow) (workErr error, state rivertype.JobState, err error) {
	s.t.Helper()
	committed := false
	defer func() {
		if !committed {
			// The transaction is discarded; a rollback error cannot be acted on.
			_ = tx.Rollback(s.ctx) //nolint:errcheck // best-effort rollback of a discarded transaction
		}
	}()
	exec := s.preparation.driver.UnwrapExecutor(tx)
	now := time.Now()
	startedAt := now
	running, err := exec.JobUpdateFull(s.ctx, &riverdriver.JobUpdateFullParams{
		ID: job.ID, AttemptDoUpdate: true, Attempt: job.Attempt + 1,
		AttemptedAtDoUpdate: true, AttemptedAt: &now,
		AttemptedByDoUpdate: true, AttemptedBy: append(job.AttemptedBy, "study-harness"),
		StateDoUpdate: true, State: rivertype.JobStateRunning,
	})
	if err != nil {
		return nil, "", fmt.Errorf("mark preparation job %d running: %w", job.ID, err)
	}
	workErr = s.runPreparationWorker(running)
	state, err = s.recordPreparationOutcome(exec, running, startedAt, workErr)
	if err != nil {
		return nil, "", err
	}
	if err := tx.Commit(s.ctx); err != nil {
		return nil, "", fmt.Errorf("commit preparation job %d: %w", job.ID, err)
	}
	committed = true
	return workErr, state, nil
}

// runPreparationWorker runs the real worker for the job's kind.
func (s *studyHarness) runPreparationWorker(job *rivertype.JobRow) error {
	s.t.Helper()
	switch job.Kind {
	case (study.PlanPreparationArgs{}).Kind():
		var args study.PlanPreparationArgs
		require.NoError(s.t, json.Unmarshal(job.EncodedArgs, &args))
		return s.preparation.plan.Work(s.ctx, &river.Job[study.PlanPreparationArgs]{JobRow: job, Args: args})
	case (study.PrepareMaterialArgs{}).Kind():
		var args study.PrepareMaterialArgs
		require.NoError(s.t, json.Unmarshal(job.EncodedArgs, &args))
		return s.preparation.material.Work(s.ctx, &river.Job[study.PrepareMaterialArgs]{JobRow: job, Args: args})
	case (study.PrepareReviewContextArgs{}).Kind():
		var args study.PrepareReviewContextArgs
		require.NoError(s.t, json.Unmarshal(job.EncodedArgs, &args))
		return s.preparation.reviewContext.Work(s.ctx, &river.Job[study.PrepareReviewContextArgs]{JobRow: job, Args: args})
	default:
		s.t.Fatalf("unexpected preparation job kind %q", job.Kind)
		return nil
	}
}

// recordPreparationOutcome applies River's state transition for the worked job:
// completion, an at-once retry, a snooze, or a discard when its attempts are
// spent. The SQL is River's own, so the recorded state and errors are what a
// running client would record.
func (s *studyHarness) recordPreparationOutcome(exec riverdriver.ExecutorTx, job *rivertype.JobRow, startedAt time.Time, workErr error) (rivertype.JobState, error) {
	var params *riverdriver.JobSetStateIfRunningParams
	if workErr == nil {
		params = riverdriver.JobSetStateCompleted(job.ID, time.Now(), nil)
	} else if snooze, ok := errors.AsType[*rivertype.JobSnoozeError](workErr); ok {
		params = riverdriver.JobSetStateSnoozed(job.ID, time.Now().Add(snooze.Duration), job.Attempt-1, nil)
	} else {
		errData, err := json.Marshal(rivertype.AttemptError{At: startedAt, Attempt: job.Attempt, Error: workErr.Error()})
		if err != nil {
			return "", err
		}
		if job.Attempt >= job.MaxAttempts {
			params = riverdriver.JobSetStateDiscarded(job.ID, time.Now(), errData, nil)
		} else {
			next := quickRetryPolicy{}.NextRetry(job)
			params = riverdriver.JobSetStateErrorRetryable(job.ID, next, errData, nil)
		}
	}
	rows, err := exec.JobSetStateIfRunningMany(s.ctx, &riverdriver.JobSetStateIfRunningManyParams{
		ID:              []int64{params.ID},
		Attempt:         []*int{params.Attempt},
		ErrData:         [][]byte{params.ErrData},
		FinalizedAt:     []*time.Time{params.FinalizedAt},
		MetadataDoMerge: []bool{params.MetadataDoMerge},
		MetadataUpdates: [][]byte{params.MetadataUpdates},
		ScheduledAt:     []*time.Time{params.ScheduledAt},
		State:           []rivertype.JobState{params.State},
	})
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if row.ID == job.ID {
			return row.State, nil
		}
	}
	return "", fmt.Errorf("preparation job %d was not updated", job.ID)
}

// pendingStudyJobs names every Study preparation job that has not settled: its
// kind, state, attempt count, last error, and the word or progress it prepares.
// The empty string means none remains.
func (s *studyHarness) pendingStudyJobs() string {
	s.t.Helper()
	rows, err := s.store.Pool().Query(s.ctx, `
SELECT j.kind, j.state::text, j.attempt, j.max_attempts,
       COALESCE(j.errors[array_length(j.errors, 1)] ->> 'error', ''),
       COALESCE(m.canonical_lemma, p.canonical_lemma, ''),
       COALESCE(j.args ->> 'language', '')
  FROM river_job j
  LEFT JOIN study_material m ON m.id::text = j.args ->> 'material_id'
  LEFT JOIN study_progress p ON p.id::text = j.args ->> 'progress_id'
 WHERE j.kind = ANY($1::text[]) AND j.state::text = ANY($2::text[]) AND j.args ->> 'owner_id' = $3
 ORDER BY j.priority, j.scheduled_at, j.id`,
		preparationKinds, livePreparationStates, s.owner.ID)
	require.NoError(s.t, err)
	defer rows.Close()
	var report []string
	for rows.Next() {
		var kind, state, lastError, word, language string
		var attempt, maxAttempts int
		require.NoError(s.t, rows.Scan(&kind, &state, &attempt, &maxAttempts, &lastError, &word, &language))
		subject := "language=" + language
		if word != "" {
			subject = "word=" + word
		}
		line := fmt.Sprintf("%s state=%s attempt=%d/%d %s", kind, state, attempt, maxAttempts, subject)
		if lastError != "" {
			line += fmt.Sprintf(" last_error=%q", lastError)
		}
		report = append(report, line)
	}
	require.NoError(s.t, rows.Err())
	return strings.Join(report, "; ")
}

// TestStudyPrepareSettlesChainedPreparationInOneCall holds that the planning
// job's material jobs, and the jobs those queue, settle in one prepare call.
func TestStudyPrepareSettlesChainedPreparationInOneCall(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})

	s.prepare("de")

	require.Equal(t, domain.StudyMaterialCounts{Ready: 2}, s.counts())
	require.Empty(t, s.pendingStudyJobs(), "no preparation job remains")
}

// TestStudyPrepareRetriesAOneOffProviderFailureAtOnce holds that the harness's
// deliberate provider failure is retried in the same call, with no backoff.
func TestStudyPrepareRetriesAOneOffProviderFailureAtOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading", testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1})

	s.prepare("de")

	material, ok := s.materialByLemma()["tisch"]
	require.True(t, ok)
	require.Equal(t, domain.StudyMaterialReady, material.State, "the retry ends ready")
	var attempt int
	var state string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT attempt, state::text FROM river_job WHERE kind=$1 AND args->>'material_id'=$2`,
		(study.PrepareMaterialArgs{}).Kind(), material.ID).Scan(&attempt, &state))
	require.Equal(t, 2, attempt, "the failed attempt was retried at once")
	require.Equal(t, string(rivertype.JobStateCompleted), state)
}

// TestStudyPrepareKeepsTheOutcomeOfAnExhaustedJob holds that a job whose
// attempts run out keeps the state and error River records.
func TestStudyPrepareKeepsTheOutcomeOfAnExhaustedJob(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.provider.failures["haus"] = 1000
	s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	_, err := s.store.Pool().Exec(s.ctx,
		`UPDATE river_job SET max_attempts=1 WHERE kind=$1 AND args->>'owner_id'=$2`,
		(study.PrepareMaterialArgs{}).Kind(), s.owner.ID)
	require.NoError(t, err)

	prepareErr := s.prepareErr("de")
	require.ErrorContains(t, prepareErr, "used its attempts")

	var state string
	var errors int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT state::text, array_length(errors, 1) FROM river_job WHERE kind=$1 AND args->>'owner_id'=$2`,
		(study.PrepareMaterialArgs{}).Kind(), s.owner.ID).Scan(&state, &errors))
	require.Equal(t, string(rivertype.JobStateDiscarded), state)
	require.Equal(t, 1, errors, "the failed attempt's error is recorded")
	require.Equal(t, domain.StudyMaterialPending, s.materialByLemma()["haus"].State, "the word is left pending, as River leaves it")
}

// TestStudyPrepareFailsOnASnoozedJobWithTheReport holds that a missing provider
// fails fast and names the job, its state and the word it prepares.
func TestStudyPrepareFailsOnASnoozedJobWithTheReport(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGreek()})
	s.seedBookIn("grc", "anabasis", testutil.CorpusWord{Lemma: "λόγοσ", UPOS: "NOUN", Occurrences: 1})

	prepareErr := s.prepareErr("grc")
	require.ErrorContains(t, prepareErr, "was snoozed")
	require.ErrorContains(t, prepareErr, (study.PrepareMaterialArgs{}).Kind())
	require.ErrorContains(t, prepareErr, "state=scheduled")
	require.ErrorContains(t, prepareErr, "word=λόγοσ")
}

// TestStudyPrepareFailsWhenPreparationDoesNotConverge holds that a job that
// keeps failing without using its attempts is bounded, and the report names it.
func TestStudyPrepareFailsWhenPreparationDoesNotConverge(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.provider.failures["haus"] = 100000
	s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	_, err := s.store.Pool().Exec(s.ctx,
		`UPDATE river_job SET max_attempts=$3 WHERE kind=$1 AND args->>'owner_id'=$2`,
		(study.PrepareMaterialArgs{}).Kind(), s.owner.ID, maxPreparationJobs+1)
	require.NoError(t, err)

	prepareErr := s.prepareErr("de")
	require.ErrorContains(t, prepareErr, "did not converge")
	require.ErrorContains(t, prepareErr, "state=retryable")
	require.ErrorContains(t, prepareErr, "word=haus")
}

// TestStudyPrepareLeavesADayRolloverScheduled holds that a day-rollover job is
// never worked early.
func TestStudyPrepareLeavesADayRolloverScheduled(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	scheduledAt := time.Now().Add(time.Hour)
	result, err := s.client.Insert(s.ctx, study.DayRolloverArgs{}, &river.InsertOpts{
		Queue: study.Queue, ScheduledAt: scheduledAt,
	})
	require.NoError(t, err)

	s.prepare("de")

	var state string
	var attempt int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT state::text, attempt FROM river_job WHERE id=$1`, result.Job.ID).Scan(&state, &attempt))
	require.Equal(t, string(rivertype.JobStateScheduled), state, "the rollover is still scheduled")
	require.Zero(t, attempt, "the rollover was never worked")
}
