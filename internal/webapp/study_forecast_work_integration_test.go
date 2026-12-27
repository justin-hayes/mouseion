//go:build integration

package webapp

import (
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

const (
	fewOtherMatureWords  = 10
	manyOtherMatureWords = 200
)

// statementBlocks is the measured work of the named sqlc query.
func statementBlocks(work testutil.DatabaseWork, name string) int64 {
	var blocks int64
	for _, statement := range work.Statements {
		if statement.Name == name {
			blocks += statement.Work()
		}
	}
	return blocks
}

// TestStudyForecastReadsOnlyTheFormsItNeeds holds that the forecast reads the
// Corpus forms of only the words whose frequency can change the forecast
// number: Mature words without a due Production review need none, a Paused
// language needs none, and one due word with no choice needs only its own
// forms however many other Mature words the learner has.
func TestStudyForecastReadsOnlyTheFormsItNeeds(t *testing.T) {
	t.Parallel()

	t.Run("mature words with no due Production review read no forms", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.seedMatureWord("de", "koffer")
		s.seedMatureWord("de", "zisterne")
		work, _ := measureStudyForecast(t, s)
		require.Zero(t, statementCalls(work, "ListStudyFrequencyForms"))
	})

	t.Run("a Paused language reads no forms", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.seedMatureWord("de", "koffer")
		s.seedDueProductionReview(s.progressByLemma("koffer"), s.clock.Now().Add(-time.Hour))
		s.setStatus(domain.StudyStatusPaused)
		work, _ := measureStudyForecast(t, s)
		require.Zero(t, statementCalls(work, "ListStudyFrequencyForms"))
	})

	t.Run("the number of other Mature words does not grow the forms read", func(t *testing.T) {
		t.Parallel()
		few, _ := forecastWithOtherMatureWords(t, fewOtherMatureWords)
		many, _ := forecastWithOtherMatureWords(t, manyOtherMatureWords)

		require.Equal(t, int64(1), statementCalls(few, "ListStudyFrequencyForms"),
			"the forecast reads the due word's forms once beside 10 other Mature words")
		require.Equal(t, int64(1), statementCalls(many, "ListStudyFrequencyForms"),
			"the forecast reads the due word's forms once beside 200 other Mature words")
		fewBlocks := statementBlocks(few, "ListStudyFrequencyForms")
		manyBlocks := statementBlocks(many, "ListStudyFrequencyForms")
		require.Positive(t, fewBlocks, "the forms read touches database blocks")
		factor := float64(manyBlocks) / float64(fewBlocks)
		t.Logf("forecast ListStudyFrequencyForms: %d blocks beside %d other Mature words and %d beside %d: factor %.2f",
			fewBlocks, fewOtherMatureWords, manyBlocks, manyOtherMatureWords, factor)
		require.LessOrEqual(t, factor, 2.0,
			"the forecast's forms read touched %d blocks beside %d other Mature words and %d beside %d, %.2f times as much",
			fewBlocks, fewOtherMatureWords, manyBlocks, manyOtherMatureWords, factor)
	})
}

// measureStudyForecast measures one StudyReviewForecast call and returns the
// work it did and the forecast count.
func measureStudyForecast(t *testing.T, s *studyHarness) (testutil.DatabaseWork, int) {
	t.Helper()
	var forecast int
	var err error
	work := testutil.MeasureDatabaseWork(t, s.ctx, s.store.Pool(), func() {
		forecast, err = s.store.StudyReviewForecast(s.ctx, s.owner.ID, "de", s.clock.Now())
	})
	require.NoError(t, err)
	return work, forecast
}

// forecastWithOtherMatureWords gives one Mature word with a due no-choice
// Production review beside others other Mature words without a due Production
// review, seeds a Book so the frequency query has a word to look up, and
// measures the forecast. Each count gets its own harness, so measurements
// share no database.
func forecastWithOtherMatureWords(t *testing.T, others int) (testutil.DatabaseWork, int) {
	t.Helper()
	s := newStudyHarness(t)
	now := s.clock.Now()
	s.seedBook("forecast", testutil.CorpusWord{Lemma: "koffer", UPOS: "NOUN", Occurrences: 1})
	s.seedMatureWord("de", "koffer")
	s.seedDueProductionReview(s.progressByLemma("koffer"), now.Add(-time.Hour))
	for i := range others {
		s.seedMatureWord("de", fmt.Sprintf("mature%03d", i))
	}
	return measureStudyForecast(t, s)
}
