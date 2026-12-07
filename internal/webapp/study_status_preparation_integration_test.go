//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) setStatus(status domain.StudyStatus) {
	s.t.Helper()
	require.NoError(s.t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", status, s.clock.Now()))
}

// materialJobs counts the material preparation jobs River was given.
func (s *studyHarness) materialJobs() int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE kind='study_prepare_material'`).Scan(&n))
	return n
}

func (s *studyHarness) materialRows() int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_material WHERE owner_id=$1`, s.owner.ID).Scan(&n))
	return n
}

func TestPlanningPreparesNoNewWordsUnderMaintainingOrPaused(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			s := newStudyHarness(t)
			s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
			s.setStatus(status)

			require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
			assert.Zero(t, s.materialRows(), "no new word is reserved")
			assert.Zero(t, s.materialJobs(), "no provider job is queued")

			s.setStatus(domain.StudyStatusAcquiring)
			require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
			assert.Equal(t, 2, s.materialRows(), "Acquiring plans the words as before")
			assert.Equal(t, 2, s.materialJobs())
		})
	}
}

func TestPlanningStillPreparesReintroductionsUnderMaintainingAndPaused(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			s := newStudyHarness(t)
			s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
			// A word in study whose material a correction replaced is pending.
			s.seedWord("de", "kind", "review", s.clock.Now().Add(time.Hour), nil)
			s.exec(`UPDATE study_material SET state='pending', omission_reason='' WHERE owner_id=$1 AND canonical_lemma='kind'`, s.owner.ID)
			s.setStatus(status)

			require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
			assert.Equal(t, 1, s.materialJobs(), "only the re-introduction is prepared, not haus")
		})
	}
}

func TestChoosingAcquiringQueuesPlanningAtOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.setStatus(domain.StudyStatusPaused)
	require.Zero(t, s.planJobs())

	require.Equal(t, http.StatusSeeOther, s.post("/study/status", url.Values{"language": {"de"}, "status": {"maintaining"}}).Code)
	assert.Zero(t, s.planJobs(), "Maintaining needs no planning")

	require.Equal(t, http.StatusSeeOther, s.post("/study/status", url.Values{"language": {"de"}, "status": {"acquiring"}}).Code)
	assert.Equal(t, 1, s.planJobs(), "Acquiring queues planning")
}

// TestOpeningTodayQueuesPreparationButNoRetiredJob holds that the page's
// preparation triggers still queue the material plan and one-ahead Review
// context, and never the retired study_prepare_fluency kind. A leftover job of
// that kind from an older deploy has no worker here; River fetches it and fails
// the attempt with UnknownJobKindError until its attempts are spent, changing
// nothing.
func TestOpeningTodayQueuesPreparationButNoRetiredJob(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.makeReviewDue(word.ID)
	s.clearPlanJobs()

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)

	assert.Equal(t, 1, s.planJobsFor("de"), "opening Today queues the material plan")
	assert.Equal(t, 1, s.reviewContextJobs(), "opening Today queues one-ahead Review-context preparation")
	var retiredJobs int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE kind='study_prepare_fluency'`).Scan(&retiredJobs))
	assert.Zero(t, retiredJobs, "the retired preparation kind is never queued")
}
