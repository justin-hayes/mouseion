//go:build integration

package webapp

import (
	"context"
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
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// maxPreparationJobs bounds how many preparation jobs one prepare call works.
// It is generous for any fixture: the largest seeds a few dozen words, each of
// which needs at most its material job and, when a Review context is enabled,
// its context job. A job that keeps queueing more work therefore fails the test
// instead of hanging it.
const maxPreparationJobs = 200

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

// runnablePreparationFilter selects the River rows a prepare call can work: a
// Study preparation kind in a state it works. Its parameters are the kinds
// ($1) and the states ($2). nextPreparationJob and runnablePlanQueued share it,
// so the two cannot disagree about which jobs are runnable.
const runnablePreparationFilter = `kind = ANY($1::text[]) AND state::text = ANY($2::text[])`

// preparationWorkers are the Study workers the prepare step runs in-process,
// one River test worker per preparation kind. A test worker works an existing
// job row inside the caller's transaction and applies River's own state
// transitions, so completion, retry, discard, snooze and uniqueness behave as
// under a running client, with no client started.
type preparationWorkers struct {
	plan          *rivertest.Worker[study.PlanPreparationArgs, pgx.Tx]
	material      *rivertest.Worker[study.PrepareMaterialArgs, pgx.Tx]
	primer        *rivertest.Worker[study.PreparePrimerMaterialArgs, pgx.Tx]
	reviewContext *rivertest.Worker[study.PrepareReviewContextArgs, pgx.Tx]
	// withdrawn works the check of withdrawn words. It is not in byKind: the
	// Study page still checks withdrawn words itself, so the prepare step leaves
	// the check to the tests that work it (reviewWithdrawn).
	withdrawn *rivertest.Worker[study.WithdrawnReviewArgs, pgx.Tx]

	// byKind maps each kind the prepare step works to its test worker. The
	// day-rollover job is deliberately absent: its day boundary is scheduled
	// and is never run early. A new preparation kind is added here once.
	byKind map[string]prepareJob
}

// prepareJob works one fetched job with its kind's test worker.
type prepareJob func(context.Context, testing.TB, pgx.Tx, *rivertype.JobRow) (*rivertest.WorkResult, error)

// kinds lists the job kinds the prepare step works.
func (w preparationWorkers) kinds() []string {
	kinds := make([]string, 0, len(w.byKind))
	for kind := range w.byKind {
		kinds = append(kinds, kind)
	}
	return kinds
}

// newPreparationWorkers builds a test worker for each worker the harness
// registers, from the same driver and River config (so the harness's
// quickRetryPolicy applies). The harness constructs the material and
// Review-context workers itself rather than through AddMaterialWorker and
// AddReviewContextWorker because those return nothing to hold.
func newPreparationWorkers(t *testing.T, store *persistence.PostgresStore, config *river.Config, plan *study.PlanWorker, material *study.MaterialWorker, primer *study.PrimerMaterialWorker, reviewContext *study.ReviewContextWorker) preparationWorkers {
	t.Helper()
	driver := riverpgxv5.New(store.Pool())
	workers := preparationWorkers{
		plan:          rivertest.NewWorker(t, driver, config, plan),
		material:      rivertest.NewWorker(t, driver, config, material),
		primer:        rivertest.NewWorker(t, driver, config, primer),
		reviewContext: rivertest.NewWorker(t, driver, config, reviewContext),
	}
	workers.byKind = map[string]prepareJob{
		(study.PlanPreparationArgs{}).Kind():       workers.plan.WorkJob,
		(study.PrepareMaterialArgs{}).Kind():       workers.material.WorkJob,
		(study.PreparePrimerMaterialArgs{}).Kind(): workers.primer.WorkJob,
		(study.PrepareReviewContextArgs{}).Kind():  workers.reviewContext.WorkJob,
	}
	return workers
}

// prepare leaves the learner's Study material settled for language without a
// River client. It plans through the real Study service unless a page the test
// opened already queued a runnable plan job, in which case that job does the
// planning. It then works each queued planning, material and Review-context
// job in River's fetch order: priority,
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
	if err := s.prepareJobs(language); err != nil {
		return err
	}
	// Tests that prepare after a page open expect the next page to plan from the
	// freshly prepared material, so clear the day's plan for that language.
	s.clearTodayPlanFor(language)
	return nil
}

// prepareKeepingPlan works the real preparation jobs without clearing today's
// plan, so a test can make material ready for an existing plan.
func (s *studyHarness) prepareKeepingPlan() {
	s.t.Helper()
	if err := s.prepareJobs("de"); err != nil {
		s.t.Fatal(err)
	}
}

// prepareJobs works every runnable Study preparation job for the language,
// leaving the language's daily plan as it stands.
func (s *studyHarness) prepareJobs(language string) error {
	s.t.Helper()
	// A page open queues a plan job, and working it plans the same way an
	// explicit call would, so plan directly only when no runnable plan is
	// waiting. Planning twice read the whole candidate stream twice for one
	// settled state, which dominated the scale work tests under race and
	// coverage.
	queued, err := s.runnablePlanQueued(language)
	if err != nil {
		return err
	}
	if !queued {
		if err := s.planner.PlanPreparation(s.ctx, s.owner.ID, language); err != nil {
			return err
		}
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
		result, err := s.workPreparationJob(tx, job)
		if err != nil {
			return err
		}
		if result.EventKind == river.EventKindJobSnoozed {
			return fmt.Errorf("preparation job %d (%s) was snoozed for %s: %s", job.ID, job.Kind, time.Until(result.Job.ScheduledAt).Round(time.Second), s.pendingStudyJobs())
		}
		if result.Job.State == rivertype.JobStateDiscarded {
			return fmt.Errorf("preparation job %d (%s) used its attempts: %s", job.ID, job.Kind, s.pendingStudyJobs())
		}
	}
	// A job another client is running, or one parked pending, can never be
	// worked here. Report it rather than leave the test waiting.
	if report := s.pendingStudyJobs(); report != "" {
		return fmt.Errorf("preparation did not settle: %s", report)
	}
	return nil
}

// runnablePlanQueued reports whether a plan job the prepare step would work is
// already queued for the learner's language, so prepare can let that job do the
// planning instead of repeating it.
func (s *studyHarness) runnablePlanQueued(language string) (bool, error) {
	s.t.Helper()
	var queued bool
	err := s.store.Pool().QueryRow(s.ctx, `
SELECT EXISTS (
  SELECT 1 FROM river_job
   WHERE `+runnablePreparationFilter+`
     AND args ->> 'owner_id' = $3
     AND args ->> 'language' = $4)`,
		[]string{(study.PlanPreparationArgs{}).Kind()}, runnablePreparationStates, s.owner.ID, language).Scan(&queued)
	return queued, err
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
	preparationKinds := s.preparation.kinds()
	job := &rivertype.JobRow{}
	err = tx.QueryRow(s.ctx, `
SELECT id, attempt, COALESCE(attempted_by, '{}'), args, kind, state::text, priority, scheduled_at, max_attempts
  FROM river_job
 WHERE `+runnablePreparationFilter+`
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

// workPreparationJob works one fetched job with the test worker for its kind and
// commits the transaction that records the outcome. The test worker applies
// River's own state transition, so the returned row and event are what a running
// client would record. It returns an error only when the job could not be
// worked or the outcome could not be committed; a worker's own error is part of
// the recorded outcome, not a returned error.
func (s *studyHarness) workPreparationJob(tx pgx.Tx, job *rivertype.JobRow) (*rivertest.WorkResult, error) {
	s.t.Helper()
	committed := false
	defer func() {
		if !committed {
			// The transaction is discarded; a rollback error cannot be acted on.
			_ = tx.Rollback(s.ctx) //nolint:errcheck // best-effort rollback of a discarded transaction
		}
	}()
	work, ok := s.preparation.byKind[job.Kind]
	if !ok {
		return nil, fmt.Errorf("unexpected preparation job kind %q", job.Kind)
	}
	result, workErr := work(s.ctx, s.t, tx, job)
	if result == nil {
		return nil, fmt.Errorf("work preparation job %d: %w", job.ID, workErr)
	}
	if err := tx.Commit(s.ctx); err != nil {
		return nil, fmt.Errorf("commit preparation job %d: %w", job.ID, err)
	}
	committed = true
	return result, nil
}

// pendingStudyJobs names every Study preparation job that has not settled: its
// kind, owner, state, attempt count, last error, and the word or progress it
// prepares. The empty string means none remains.
func (s *studyHarness) pendingStudyJobs() string {
	s.t.Helper()
	rows, err := s.store.Pool().Query(s.ctx, `
SELECT j.kind, j.state::text, j.attempt, j.max_attempts,
       COALESCE(j.args ->> 'owner_id', ''),
       COALESCE(j.errors[array_length(j.errors, 1)] ->> 'error', ''),
       COALESCE(m.canonical_lemma, p.canonical_lemma, ''),
       COALESCE(j.args ->> 'language', '')
  FROM river_job j
  LEFT JOIN study_material m ON m.id::text = j.args ->> 'material_id'
  LEFT JOIN study_progress p ON p.id::text = j.args ->> 'progress_id'
 WHERE j.kind = ANY($1::text[]) AND j.state::text = ANY($2::text[]) AND j.args ->> 'owner_id' = $3
 ORDER BY j.priority, j.scheduled_at, j.id`,
		s.preparation.kinds(), livePreparationStates, s.owner.ID)
	require.NoError(s.t, err)
	defer rows.Close()
	var report []string
	for rows.Next() {
		var kind, state, owner, lastError, word, language string
		var attempt, maxAttempts int
		require.NoError(s.t, rows.Scan(&kind, &state, &attempt, &maxAttempts, &owner, &lastError, &word, &language))
		subject := "language=" + language
		if word != "" {
			subject = "word=" + word
		}
		line := fmt.Sprintf("%s owner=%s state=%s attempt=%d/%d %s", kind, owner, state, attempt, maxAttempts, subject)
		if lastError != "" {
			line += fmt.Sprintf(" last_error=%q", lastError)
		}
		report = append(report, line)
	}
	require.NoError(s.t, rows.Err())
	return strings.Join(report, "; ")
}

// planThenSetMaterialAttempts plans the learner's Study material, then sets every
// queued material job's attempt budget. A test uses it to hand the prepare step a
// job that spends its attempts, or one that keeps retrying.
func (s *studyHarness) planThenSetMaterialAttempts(maxAttempts int) {
	s.t.Helper()
	require.NoError(s.t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	_, err := s.store.Pool().Exec(s.ctx,
		`UPDATE river_job SET max_attempts=$3 WHERE kind=$1 AND args->>'owner_id'=$2`,
		(study.PrepareMaterialArgs{}).Kind(), s.owner.ID, maxAttempts)
	require.NoError(s.t, err)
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
	s.planThenSetMaterialAttempts(1)

	prepareErr := s.prepareErr("de")
	require.ErrorContains(t, prepareErr, "used its attempts")

	var state string
	var errorCount int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT state::text, array_length(errors, 1) FROM river_job WHERE kind=$1 AND args->>'owner_id'=$2`,
		(study.PrepareMaterialArgs{}).Kind(), s.owner.ID).Scan(&state, &errorCount))
	require.Equal(t, string(rivertype.JobStateDiscarded), state)
	require.Equal(t, 1, errorCount, "the failed attempt's error is recorded")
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
	s.planThenSetMaterialAttempts(maxPreparationJobs + 1)

	prepareErr := s.prepareErr("de")
	require.ErrorContains(t, prepareErr, "did not converge")
	// River records a retry due sooner than its scheduler interval as available
	// rather than retryable, which the harness's quick retry always is.
	require.ErrorContains(t, prepareErr, "state=available")
	require.ErrorContains(t, prepareErr, "word=haus")
}

// TestQueuedRetiredPrimerJobCompletesWithoutWritingAnything holds the retired
// Primer preparation kind's no-op worker on a real queued River job: a job left
// in the queue before its migration completes without touching material,
// progress, events or the provider.
func TestQueuedRetiredPrimerJobCompletesWithoutWritingAnything(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	identity := domain.WordItem("de", "haus", "NOUN", "")
	materialID, created, err := s.store.ReserveStudyMaterial(s.ctx, s.owner.ID, identity)
	require.NoError(t, err)
	require.True(t, created)

	beforeMaterial, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	beforeProgress, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	beforeEvents, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	beforeCalls := s.provider.Calls()

	var jobID int64
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO river_job(kind, args, state, queue, max_attempts, priority, attempt)
VALUES ('study_prepare_primer_material',
        jsonb_build_object('owner_id', $1::text, 'material_id', $2::text),
        'available', $3, 8, 1, 0)
RETURNING id`, s.owner.ID, materialID, study.Queue).Scan(&jobID))

	tx, job, ok := s.nextPreparationJob()
	require.True(t, ok, "the queued retired kind is fetched as a preparation job")
	require.Equal(t, jobID, job.ID)
	result, err := s.workPreparationJob(tx, job)
	require.NoError(t, err)
	require.Equal(t, rivertype.JobStateCompleted, result.Job.State, "the retired kind completes")

	var state string
	var attempt int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT state::text, attempt FROM river_job WHERE id=$1`, jobID).Scan(&state, &attempt))
	require.Equal(t, string(rivertype.JobStateCompleted), state)
	require.Equal(t, 1, attempt, "the job completed on its first attempt")

	require.Equal(t, beforeCalls, s.provider.Calls(), "the retired kind asks no provider")
	afterMaterial, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Equal(t, beforeMaterial, afterMaterial, "the material is unchanged")
	require.Len(t, afterMaterial, 1)
	assert.Equal(t, materialID, afterMaterial[0].ID)
	assert.Equal(t, domain.StudyMaterialPending, afterMaterial[0].State)
	afterProgress, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Equal(t, beforeProgress, afterProgress, "no Study progress is written")
	afterEvents, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Equal(t, beforeEvents, afterEvents, "no Study event is written")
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
