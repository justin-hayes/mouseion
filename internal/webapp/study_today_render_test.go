package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

// Today no longer shows Boosts (spec #3274): no Boost list, progress or Remove
// control, and no Waiting line, whatever the language's Study status.
func TestStudyTodayShowsNoBoostsWhateverTheStudyStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Status: status})
			assert.NotContains(t, page, `id="study-boosts"`)
			assert.NotContains(t, page, `data-study-boost`)
			assert.NotContains(t, page, "Waiting:")
			assert.NotContains(t, page, "Boost removed.")
		})
	}
}

// A Done Today with a batch on offer is the session: its header states the
// reviews are done even though the batch is still there to take.
func TestStudyFinishedSessionSaysReviewsAreDoneBesideItsBatch(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Offer: 4})
	assert.Contains(t, page, `id="study-session-finished">Reviews done for today`)
	assert.Contains(t, page, "4 new words are ready to learn.")
	assert.Contains(t, page, "Learn these words")
}

// A batch short because more words are still being prepared says so; a full one
// needs no explanation.
func TestStudyShortBatchSaysNewWordsAreStillBeingPrepared(t *testing.T) {
	t.Parallel()
	t.Run("a short batch is explained", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Offer: 2, ShortBatch: true})
		assert.Contains(t, page, "2 new words are ready to learn.")
		assert.Contains(t, page, `id="study-short-batch"`)
		assert.Contains(t, page, "still being prepared")
	})
	t.Run("a full batch needs no explanation", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Offer: 10})
		assert.Contains(t, page, "10 new words are ready to learn.")
		assert.NotContains(t, page, "study-short-batch")
	})
}
