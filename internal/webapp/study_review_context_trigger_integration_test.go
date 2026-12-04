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

// clearPlanJobs stops the workers and drops every planning and Review-context
// job, so a trigger's enqueue is measured on its own.
func (s *studyHarness) clearPlanJobs() {
	s.t.Helper()
	require.NoError(s.t, s.client.Stop(s.ctx))
	_, err := s.store.Pool().Exec(s.ctx,
		`DELETE FROM river_job WHERE kind = ANY($1)`,
		[]string{(study.PlanPreparationArgs{}).Kind(), (study.PrepareReviewContextArgs{}).Kind(), (study.DayRolloverArgs{}).Kind()})
	require.NoError(s.t, err)
}

// readyReviewContext reports whether the word has an agreeing, unused context.
func (s *studyHarness) readyReviewContext(progressID string) bool {
	s.t.Helper()
	for _, context := range s.reviewContexts() {
		if context.ProgressID == progressID && context.Agreement == domain.FluencyAgrees && !context.Used {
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
	require.NoError(t, s.client.Stop(s.ctx))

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
	require.NoError(t, s.client.Stop(s.ctx))

	require.NoError(t, s.planner.PlanDayRollover(s.ctx))

	assert.Equal(t, 1, s.planJobsFor("de"), "a Paused language is planned")
	assert.Equal(t, 1, s.planJobsFor("it"), "a Maintaining language is planned")
}

func TestStudyDayRolloverPreparesAReviewContextWithoutTodayBeingOpened(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	testutil.Eventually(t, 60*time.Second, "the earlier plan to finish", func() (bool, string) {
		return s.planJobs() == 0, "planning jobs remain"
	})
	s.makeReviewDue(word.ID)

	_, err := s.client.Insert(s.ctx, study.DayRolloverArgs{}, &river.InsertOpts{Queue: study.Queue})
	require.NoError(t, err)

	testutil.Eventually(t, 60*time.Second, "a Review context after the rollover", func() (bool, string) {
		return s.readyReviewContext(word.ID), "the context is still being prepared"
	})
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
	s.seedReviewContext(word, "Ein Haus steht am See.", 80)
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
	s.seedReviewContext(word, "Ein Haus steht am See.", 80)
	s.seedReviewContext(word, "Das schoene Haus ist alt.", 81)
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
	testutil.Eventually(t, 60*time.Second, "the earlier plan to finish", func() (bool, string) {
		return s.planJobs() == 0, "planning jobs remain"
	})
	s.makeReviewDue(word.ID)
	book := s.seedBook("published", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})

	// Publishing a Book's analysis queues a plan; the plan prepares the word's
	// Review context, without Today being opened.
	require.NoError(t, (&analysis.BrowseCountsRebuildWorker{Pool: s.store.Pool()}).Work(s.ctx, &river.Job[analysis.BrowseCountsRebuildArgs]{
		Args: analysis.BrowseCountsRebuildArgs{OwnerID: s.owner.ID, BookID: book.ID, RunID: s.currentRun(book.ID)}}))
	testutil.Eventually(t, 60*time.Second, "a Review context after a publication", func() (bool, string) {
		return s.readyReviewContext(word.ID), "the context is still being prepared"
	})
}
