package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestStudyReviewContextWaitingNote checks when a card says the next Review
// context is waiting for text the learner has read.
func TestStudyReviewContextWaitingNote(t *testing.T) {
	t.Parallel()
	mature := domain.StudyProgress{
		ID: "p-1", MaterialID: "m-1", LearnedMeaning: "house",
		StudyItem: domain.WordItem("de", "haus", domain.UPOSNoun, ""),
		Memory:    domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: domain.MatureDays},
	}
	card := func(progress domain.StudyProgress, context *domain.ReviewContext) *studyCardView {
		return newStudyCardView("de", domain.StudyCard{
			Progress: progress,
			Material: domain.StudyMaterial{
				ID: "m-1", Sentence: "Das Haus steht.", TargetWord: "Haus", SentenceTranslation: "The house stands.",
			},
			Context: context,
		}, false)
	}
	page := func(progress domain.StudyProgress, context *domain.ReviewContext) string {
		view := studySessionCardView()
		view.Card = card(progress, context)
		return renderStudyPage(t, view)
	}
	ready := &domain.ReviewContext{
		ID: "context-1", ProgressID: mature.ID, Sentence: "Ein Haus.", TargetWord: "Haus",
		Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
	}

	t.Run("a Mature review with the introducing sentence notes that its next sentence is waiting", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page(mature, nil), `id="study-review-context-waiting"`)
	})

	t.Run("the waiting note says where the next suitable occurrence must appear", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page(mature, nil), "Next sentence: waiting until another suitable occurrence of this word appears in text you've read.")
	})

	t.Run("the waiting note does not claim the word is exhausted", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page(mature, nil), "exhausted")
	})

	t.Run("the waiting note does not claim preparation failed", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page(mature, nil), "preparation failed")
	})

	t.Run("a Mature review with a Review context shows no waiting note", func(t *testing.T) {
		t.Parallel()
		require.False(t, card(mature, ready).WaitingForReviewContext)
	})

	t.Run("an immature review shows no waiting note", func(t *testing.T) {
		t.Parallel()
		learning := mature
		learning.Memory.ScheduledDays = domain.MatureDays - 1
		require.False(t, card(learning, nil).WaitingForReviewContext)
	})

	t.Run("an Idiom shows no waiting note", func(t *testing.T) {
		t.Parallel()
		idiom := mature
		idiom.StudyItem = domain.IdiomItem("de", "ins Gras beißen")
		require.False(t, card(idiom, nil).WaitingForReviewContext)
	})

	t.Run("a card without the flag shows no waiting note", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, renderStudyPage(t, studySessionCardView()), `id="study-review-context-waiting"`)
	})
}
