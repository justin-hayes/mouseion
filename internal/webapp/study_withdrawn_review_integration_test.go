//go:build integration

package webapp

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withdrawnReviewJobs counts the checks of withdrawn words queued for the
// learner's German that have not finished, and how many of them wait.
func (s *studyHarness) withdrawnReviewJobs() (live, waiting int) {
	s.t.Helper()
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT count(*), count(*) FILTER (WHERE state::text = ANY($4::text[]))
  FROM river_job
 WHERE kind = $1 AND state::text = ANY($2::text[]) AND args->>'owner_id' = $3 AND args->>'language' = 'de'`,
		(study.WithdrawnReviewArgs{}).Kind(), livePreparationStates, s.owner.ID, runnablePreparationStates).Scan(&live, &waiting))
	return live, waiting
}

// reviewWithdrawn works every queued check of the learner's withdrawn words, as
// River would, and fails the test when one does not complete. It returns how
// many it worked.
func (s *studyHarness) reviewWithdrawn() int {
	s.t.Helper()
	worked := 0
	for {
		tx, err := s.store.Pool().Begin(s.ctx)
		require.NoError(s.t, err)
		job := &rivertype.JobRow{}
		var state string
		err = tx.QueryRow(s.ctx, `
SELECT id, attempt, args, kind, state::text, priority, scheduled_at, max_attempts
  FROM river_job
 WHERE kind = $1 AND state::text = ANY($2::text[]) AND args->>'owner_id' = $3
 ORDER BY priority, scheduled_at, id
 LIMIT 1
 FOR UPDATE SKIP LOCKED`, (study.WithdrawnReviewArgs{}).Kind(), runnablePreparationStates, s.owner.ID).
			Scan(&job.ID, &job.Attempt, &job.EncodedArgs, &job.Kind, &state, &job.Priority, &job.ScheduledAt, &job.MaxAttempts)
		if errors.Is(err, pgx.ErrNoRows) {
			require.NoError(s.t, tx.Rollback(s.ctx))
			return worked
		}
		require.NoError(s.t, err)
		job.State = rivertype.JobState(state)
		result, err := s.preparation.withdrawn.WorkJob(s.ctx, s.t, tx, job)
		require.NoError(s.t, err)
		require.NoError(s.t, tx.Commit(s.ctx))
		require.Equal(s.t, rivertype.JobStateCompleted, result.Job.State, "the withdrawn-word check completes")
		worked++
	}
}

// TestWithdrawnReviewTriggerIsStampedWithTheServiceClock checks that a check
// the service queues carries a trigger derived from the clock NewService takes,
// so the harness's fixed time reaches the identifier (spec #3723).
func TestWithdrawnReviewTriggerIsStampedWithTheServiceClock(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)

	require.NoError(t, s.planner.EnqueueWithdrawnReview(s.ctx, s.owner.ID, "de"))

	var trigger string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT args->>'trigger' FROM river_job
		WHERE kind=$1 AND args->>'owner_id'=$2`,
		(study.WithdrawnReviewArgs{}).Kind(), s.owner.ID).Scan(&trigger))
	stamp := strconv.FormatInt(s.clock.Now().UnixNano(), 10) + "-"
	assert.True(t, strings.HasPrefix(trigger, stamp), "the trigger is stamped with the service clock")
}

// TestWithdrawnWordReturnsWhenALemmaDecisionBringsItsEvidenceBack holds that
// the background check, not a Study page request, returns a withdrawn word
// whose evidence reappeared, and leaves one with no valid occurrence withdrawn
// with its progress kept (ADR 0134 §6). Withdrawing the word and confirming the
// decision each queue the check, and a burst queues one.
func TestWithdrawnWordReturnsWhenALemmaDecisionBringsItsEvidenceBack(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.store.SetStudyWithdrawalReviewEnqueuer(func(ctx context.Context, tx pgx.Tx, owner, language string) error {
		return study.EnqueueWithdrawnReviewTx(ctx, s.store, tx, owner, language, time.Now)
	})
	bookID := s.preparedBook(testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1}, testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.introduceAllGotIt()
	buch := s.word("buch")
	original := s.material(buch.MaterialID)

	// Excluding the word's only occurrence leaves it no evidence; the check
	// the decision queued finds nothing withdrawn yet.
	s.decide(bookID, "buch", original.SentenceOrdinal, "exclude", "")
	live, _ := s.withdrawnReviewJobs()
	require.Equal(t, 1, live, "a confirmed decision queues the check")
	s.reviewWithdrawn()
	require.False(t, s.word("buch").Withdrawn)

	// The word is withdrawn, as the Study page's check of a due word does.
	require.NoError(t, s.store.SetStudyWordWithdrawn(s.ctx, s.owner.ID, buch.ID, true, s.clock.Now()))
	live, _ = s.withdrawnReviewJobs()
	require.Equal(t, 1, live, "withdrawing a word queues the check")

	// With no valid occurrence it stays withdrawn, its progress kept.
	require.Equal(t, 1, s.reviewWithdrawn())
	stays := s.word("buch")
	assert.True(t, stays.Withdrawn, "a word with no valid occurrence stays withdrawn")
	assert.Equal(t, buch.Memory, stays.Memory, "its progress is kept")
	assert.Equal(t, buch.MaterialID, stays.MaterialID)

	// Re-running the check changes nothing: it is idempotent. A retried run
	// still queues the plan an earlier attempt may have failed to queue.
	s.clearPlanJobs()
	require.NoError(t, s.planner.ReviewWithdrawnWords(s.ctx, s.owner.ID, "de", false))
	assert.True(t, s.word("buch").Withdrawn)
	assert.Zero(t, s.planJobsFor("de"), "a check that changed nothing queues no plan")
	require.NoError(t, s.planner.ReviewWithdrawnWords(s.ctx, s.owner.ID, "de", true))
	assert.True(t, s.word("buch").Withdrawn)
	assert.Equal(t, 1, s.planJobsFor("de"), "a retry queues the plan")

	// Keeping the analyzer's lemma brings the occurrence back. The decision
	// queues the check, and a second trigger before it runs is absorbed.
	s.decide(bookID, "buch", original.SentenceOrdinal, "keep", "")
	require.NoError(t, s.planner.EnqueueWithdrawnReview(s.ctx, s.owner.ID, "de"))
	live, waiting := s.withdrawnReviewJobs()
	require.Equal(t, 1, live, "a burst of triggers queues one check")
	require.Equal(t, 1, waiting)
	assert.True(t, s.word("buch").Withdrawn, "nothing returns before the check runs")

	require.Equal(t, 1, s.reviewWithdrawn())
	returned := s.word("buch")
	assert.False(t, returned.Withdrawn, "the word returns when its evidence does")
	assert.Equal(t, buch.MaterialID, returned.MaterialID, "its own occurrence is valid again, so it keeps its material")
	assert.Equal(t, buch.Memory, returned.Memory, "the FSRS state is unchanged")
	assert.Equal(t, domain.StudyMaterialReady, s.material(returned.MaterialID).State)
}

// TestUnpreparableWithdrawnWordIsReintroducedByTheBackgroundCheck holds that a
// word withdrawn because its material could not be prepared stays withdrawn on
// the evidence that failed, and that the background check returns it on new
// evidence and replaces its unpreparable material, so planning prepares it
// again (ADR 0134 §6).
func TestUnpreparableWithdrawnWordIsReintroducedByTheBackgroundCheck(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("buch")}))
	s.seedBook("screening", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1, Fragment: true})
	s.seedScreenedAnswer("buch", s.clock.Now())
	s.clock.Set(berlinTime(t, 26, 8))
	s.prepare("de")
	s.page()
	withdrawn := s.word("buch")
	require.True(t, withdrawn.Withdrawn)
	unpreparable := s.materialByLemma()["buch"]
	require.Equal(t, domain.StudyMaterialUnpreparable, unpreparable.State)

	// On the evidence its failed attempt saw, the word stays withdrawn.
	require.NoError(t, s.planner.EnqueueWithdrawnReview(s.ctx, s.owner.ID, "de"))
	require.Equal(t, 1, s.reviewWithdrawn())
	assert.True(t, s.word("buch").Withdrawn, "unchanged evidence is not tried again")
	assert.Equal(t, unpreparable.ID, s.materialByLemma()["buch"].ID)

	// A new Book's analysis is published with a sentence that passes the gate,
	// queueing the check as a publication does.
	s.seedBook("screening-evidence", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	tx, err := s.store.Pool().Begin(s.ctx)
	require.NoError(t, err)
	require.NoError(t, study.EnqueueWithdrawnReviewTx(s.ctx, s.store, tx, s.owner.ID, "de", time.Now))
	require.NoError(t, tx.Commit(s.ctx))
	s.clearPlanJobs()

	require.Equal(t, 1, s.reviewWithdrawn())
	returned := s.word("buch")
	assert.False(t, returned.Withdrawn, "new evidence returns the word")
	assert.NotEqual(t, unpreparable.ID, s.materialByLemma()["buch"].ID, "its unpreparable material is replaced")
	assert.Equal(t, 1, s.planJobsFor("de"), "a returned word queues the plan that prepares it")

	s.prepare("de")
	s.page()
	material := s.material(s.word("buch").MaterialID)
	assert.Equal(t, domain.StudyMaterialReady, material.State, "it is re-introduced in new material")
	assert.Equal(t, withdrawn.Memory, s.word("buch").Memory, "with its progress kept")
}

// TestWithdrawnReviewIsQueuedAtTheStudyDayRollover holds that the rollover
// queues one check of the withdrawn words per learner and language, and that a
// check already running does not absorb a later trigger, which may follow
// evidence the running check has already read.
func TestWithdrawnReviewIsQueuedAtTheStudyDayRollover(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedMatureWord("de", "haus")

	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	live, _ := s.withdrawnReviewJobs()
	require.Equal(t, 1, live, "a burst of rollovers queues one check")

	s.exec(`UPDATE river_job SET state='running', attempt=1, attempted_at=now() WHERE kind=$1 AND args->>'owner_id'=$2`,
		(study.WithdrawnReviewArgs{}).Kind(), s.owner.ID)
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	live, waiting := s.withdrawnReviewJobs()
	assert.Equal(t, 2, live, "a running check does not absorb a later trigger")
	assert.Equal(t, 1, waiting)
}
