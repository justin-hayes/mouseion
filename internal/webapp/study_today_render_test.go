package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// Today no longer shows Boosts (spec #3274): no Boost list, progress or Remove
// control, and no Waiting line, whatever the language's Study status.
func TestStudyTodayShowsNoBoostsWhateverTheStudyStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Status: status})
			require.NotContains(t, page, `id="study-boosts"`)
			require.NotContains(t, page, `data-study-boost`)
			require.NotContains(t, page, "Waiting:")
			require.NotContains(t, page, "Boost removed.")
		})
	}
}

// A Done Today with a batch on offer is the session: its header states the
// reviews are done even though the batch is still there to take.
func TestStudyFinishedSessionSaysReviewsAreDoneBesideItsBatch(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Offer: 4})
	require.Contains(t, page, `id="study-session-finished">Reviews done for today`)
	require.Contains(t, page, "4 new words are ready to learn.")
	require.Contains(t, page, "Learn these words")
}

// A batch short because more words are still being prepared says so; a full one
// needs no explanation.
func TestStudyShortBatchSaysNewWordsAreStillBeingPrepared(t *testing.T) {
	t.Parallel()
	t.Run("a short batch is explained", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Offer: 2, ShortBatch: true})
		require.Contains(t, page, "2 new words are ready to learn.")
		require.Contains(t, page, `id="study-short-batch"`)
		require.Contains(t, page, "still being prepared")
	})
	t.Run("a full batch needs no explanation", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Offer: 10})
		require.Contains(t, page, "10 new words are ready to learn.")
		require.NotContains(t, page, "study-short-batch")
	})
}
