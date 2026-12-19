//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reviewContextJobs counts the live Review-context preparation jobs.
func (s *studyHarness) reviewContextJobs() int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','retryable','scheduled','running')`,
		(study.PrepareReviewContextArgs{}).Kind()).Scan(&n))
	return n
}

// planJobsFor counts the live planning jobs queued for one language.
func (s *studyHarness) planJobsFor(language string) int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','retryable','scheduled','running') AND args->>'language'=$2`,
		(study.PlanPreparationArgs{}).Kind(), language).Scan(&n))
	return n
}

// seedMatureWord puts one word in study on a mature, day-scale schedule whose
// review is due tomorrow, independent of the corpus.
func (s *studyHarness) seedMatureWord(language, lemma string) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, $2, $3, 'NOUN', 'unpreparable', 'sentence-quality')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, $2, $3, 'NOUN', id, $4, 'seeded', 'review', $5, 30, 5, 30, 1, $4 FROM m`,
		s.owner.ID, language, lemma, s.clock.Now().Add(-48*time.Hour), s.clock.Now().Add(time.Hour))
	require.NoError(s.t, err)
}

// clearPlanJobs drops every planning and Review-context job, so a trigger's
// enqueue is measured on its own.
func (s *studyHarness) clearPlanJobs() {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx,
		`DELETE FROM river_job WHERE kind = ANY($1)`,
		[]string{(study.PlanPreparationArgs{}).Kind(), (study.PrepareReviewContextArgs{}).Kind(), (study.DayRolloverArgs{}).Kind()})
	require.NoError(s.t, err)
}

// readyReviewContext reports whether the word has an agreeing, unused context.
func (s *studyHarness) readyReviewContext(progressID string) bool {
	s.t.Helper()
	for _, context := range s.reviewContexts() {
		if context.ProgressID == progressID && context.Agreement == domain.LearnedMeaningAgrees && !context.Used {
			return true
		}
	}
	return false
}

func TestStudyDayRolloverQueuesOnePlanForABurst(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReviews(1, s.clock.Now().Add(time.Hour))
	s.exec(`UPDATE study_progress SET scheduled_days=30 WHERE owner_id=$1`, s.owner.ID)

	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))

	assert.Equal(t, 1, s.planJobs(), "a burst of rollovers queues one plan for the language")
}

func TestStudyDayRolloverPlansEveryLanguageAndStatus(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedMatureWord("de", "haus")
	s.seedMatureWord("it", "casa")
	s.setStatus(domain.StudyStatusPaused)
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "it", domain.StudyStatusMaintaining, s.clock.Now()))

	require.NoError(t, s.planner.PlanDayRollover(s.ctx))

	assert.Equal(t, 1, s.planJobsFor("de"), "a Paused language is planned")
	assert.Equal(t, 1, s.planJobsFor("it"), "a Maintaining language is planned")
}

func TestStudyDayRolloverPreparesAReviewContextWithoutTodayBeingOpened(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.makeReviewDue(word.ID)

	// This test's subject is the wired day-rollover worker: the step
	// deliberately never works a rollover job, so only a running client can
	// exercise the job the test inserts.
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	_, err := s.client.Insert(s.ctx, study.DayRolloverArgs{}, &river.InsertOpts{Queue: study.Queue})
	require.NoError(t, err)

	testutil.Eventually(t, 60*time.Second, "a Review context after the rollover", func() (bool, string) {
		return s.readyReviewContext(word.ID), "the context is still being prepared; pending jobs: " + s.pendingStudyJobs()
	})
}

func TestStudyEnqueueReviewContextPreparationTwiceQueuesOneJobPerWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	for _, lemma := range []string{"haus", "buch", "stuhl"} {
		s.seedMatureWord("de", lemma)
	}
	s.clearPlanJobs()
	progress, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 3)

	require.NoError(t, s.planner.EnqueueReviewContextPreparation(s.ctx, s.owner.ID, "de"))
	require.NoError(t, s.planner.EnqueueReviewContextPreparation(s.ctx, s.owner.ID, "de"))

	counts := make(map[string]int, len(progress))
	rows, err := s.store.Pool().Query(s.ctx,
		`SELECT args->>'progress_id', count(*) FROM river_job WHERE kind=$1 AND args->>'owner_id'=$2 GROUP BY 1`,
		(study.PrepareReviewContextArgs{}).Kind(), s.owner.ID)
	require.NoError(t, err)
	t.Cleanup(func() { rows.Close() })
	var scanErr error
	for rows.Next() {
		var progressID string
		var n int
		if err := rows.Scan(&progressID, &n); err != nil {
			scanErr = err
			break
		}
		counts[progressID] = n
	}
	require.NoError(t, scanErr)
	require.NoError(t, rows.Err())
	expected := make(map[string]int, len(progress))
	for _, word := range progress {
		expected[word.ID] = 1
	}
	require.Equal(t, expected, counts, "each word has one Review-context job")
}

func TestStudyPlanPreparationPreparesReviewContextsInEveryStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
			word := s.matureHaus()
			s.makeReviewDue(word.ID)
			s.setStatus(status)
			s.clearPlanJobs()

			require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))

			assert.Equal(t, 1, s.reviewContextJobs(), "planning prepares a Review context in every Study status")
		})
	}
}

func TestStudyGradedReviewContextQueuesTheNextPreparation(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.seedReviewContext(word)
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	s.clearPlanJobs()

	s.gradeShown(card, "got-it")

	assert.Equal(t, 1, s.planJobs(), "a Mature review that used a Review context queues the next preparation")
}

func TestStudyGradedReviewContextBurstQueuesOnePlan(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.seedReviewContexts(word, 2)
	s.makeReviewDue(word.ID)
	s.clearPlanJobs()

	first, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, first.Context)
	s.gradeShown(first, "got-it")

	s.makeReviewDue(word.ID)
	second, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, second.Context)
	s.gradeShown(second, "got-it")

	assert.Equal(t, 1, s.planJobs(), "a burst of used Review contexts queues one pending plan")
}

func TestStudyGradedReviewWithoutAContextQueuesNoPreparation(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.makeReviewDue(word.ID)
	card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.Nil(t, card.Context)
	s.clearPlanJobs()

	s.gradeShown(card, "got-it")

	assert.Zero(t, s.planJobs(), "a Mature review without a Review context queues nothing")
}

func TestStudyAnalysisPublicationPreparesReviewContexts(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.makeReviewDue(word.ID)
	book := s.seedBook("published", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})

	// Publishing a Book's analysis queues a plan; the step then works that
	// queued plan, and the plan prepares the word's Review context, without
	// Today being opened.
	queued := s.planJobs()
	require.NoError(t, analysis.AddBrowseCountsWorker(river.NewWorkers(), s.store, time.Now).Work(s.ctx, &river.Job[analysis.BrowseCountsRebuildArgs]{
		Args: analysis.BrowseCountsRebuildArgs{OwnerID: s.owner.ID, BookID: book.ID, RunID: s.currentRun(book.ID)},
	}))
	require.Equal(t, queued+1, s.planJobs(), "publishing the analysis queues one plan")
	s.prepare("de")
	require.True(t, s.readyReviewContext(word.ID), "the publication's plan prepared the Review context")
}
