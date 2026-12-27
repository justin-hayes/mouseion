//go:build integration

package webapp

import (
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestStudyTodayCountsNoNewWordMaterial holds that opening Today does not
// calculate the new-word material counts: it makes no ListStudyDiscards call
// (Today makes that read only for the counts) and reads the current Study
// material once, for the source notices. The day's plan holds only a due review
// and is already started, so no unshown new-word plan entry presents itself;
// ready new-word material still exists outside the plan.
func TestStudyTodayCountsNoNewWordMaterial(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	now := s.clock.Now()
	// A ready review gives the plan its one card. The new-word candidates are
	// prepared only after the plan is made, so the measured render has no
	// new-word plan entry to present.
	s.seedReviewedWords(1)
	newWords := studyWindowWords[:3]
	corpus := make([]testutil.CorpusWord, 0, len(newWords))
	for i, lemma := range newWords {
		corpus = append(corpus, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: len(newWords) - i})
	}
	s.seedBook("reading", corpus...)

	opened := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, opened.Code)
	require.True(t, pageHasCard(opened.Body.String()), "Today serves the due review")
	plan := s.dayPlan("de", domain.StudyDay(now))
	require.NotEmpty(t, plan.StartedAt, "the day's plan is started before measuring")
	require.Len(t, plan.Items, 1)
	require.Equal(t, domain.StudyDayPlanReview, plan.Items[0].Kind)

	s.prepareKeepingPlan()

	var statusCode int
	work := testutil.MeasureDatabaseWork(t, s.ctx, s.store.Pool(), func() {
		response := getAs(t, s.h, "/de/study", s.cookies)
		statusCode = response.Code
	})
	require.Equal(t, http.StatusOK, statusCode)
	t.Run("Today makes no discard read for new-word counts", func(t *testing.T) {
		require.Zero(t, statementCalls(work, "ListStudyDiscards"))
	})
	t.Run("Today reads the current Study material once, for the source notices", func(t *testing.T) {
		require.Equal(t, int64(1), statementCalls(work, "ListCurrentStudyMaterial"))
	})
}
