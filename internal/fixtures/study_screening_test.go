package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestScreeningReviewLoadCountsOnlyThisLearnersScreeningEvents holds the load
// the first-review spread reads: another learner's, another language's and
// another source's event are skipped, as is one whose progress is gone, and a
// word with a graded review counts as reviewed.
func TestScreeningReviewLoadCountsOnlyThisLearnersScreeningEvents(t *testing.T) {
	t.Parallel()
	store := NewStore()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	progress := domain.StudyProgress{
		ID: "study-progress-screened", OwnerID: OwnerID,
		StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
		Memory:    domain.StudyAlreadyKnownMemory(domain.StudyMemory{}, now),
	}
	store.studyProgress = append(store.studyProgress, progress)
	event := func(owner, language, progressID string, source domain.StudyAlreadyKnownSource) domain.StudyAlreadyKnownEvent {
		return domain.StudyAlreadyKnownEvent{
			OwnerID: owner, StudyItem: domain.WordItem(language, "haus", "NOUN", ""),
			ProgressID: progressID, Source: source, AnsweredAt: now,
		}
	}
	store.studyAlreadyKnown = append(store.studyAlreadyKnown,
		event("other-learner", "de", "study-progress-screened", domain.StudyAlreadyKnownScreening),
		event(OwnerID, "it", "study-progress-screened", domain.StudyAlreadyKnownScreening),
		event(OwnerID, "de", "study-progress-screened", domain.StudyAlreadyKnownIntroduction),
		event(OwnerID, "de", "study-progress-gone", domain.StudyAlreadyKnownScreening),
		event(OwnerID, "de", "study-progress-screened", domain.StudyAlreadyKnownScreening),
	)
	store.studyReviewLog = append(store.studyReviewLog, domain.StudyReviewLog{
		OwnerID: OwnerID, ProgressID: "study-progress-screened",
	})

	load := store.screeningReviewLoadLocked(OwnerID, "de")

	require.Len(t, load, 1, "only the learner's German screening event is a load")
	assert.Equal(t, 1, load[0].Scheduled)
	assert.Equal(t, 1, load[0].Reviewed, "a word with a review-log row has had its first review")
	assert.Equal(t, domain.StudyDay(progress.Memory.Due), load[0].StudyDay)
}

// TestAnEnteredPreScreenKeepsItsScreenedMarkerAndSharedLoad holds ADR 0196 §4:
// a word already in study from a retired pre-screen keeps its historical
// Already-known event with source priming, its screened marker, its place in
// the shared first-review load and its reviews, while the checked count stays
// Most common's alone.
func TestAnEnteredPreScreenKeepsItsScreenedMarkerAndSharedLoad(t *testing.T) {
	t.Parallel()
	store := NewStore()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	word := domain.WordItem("de", "haus", "NOUN", "")
	store.studyProgress = append(store.studyProgress, domain.StudyProgress{
		ID: "study-progress-primed", OwnerID: OwnerID, StudyItem: word,
		Memory: domain.StudyAlreadyKnownMemory(domain.StudyMemory{}, now),
	})
	store.studyAlreadyKnown = append(store.studyAlreadyKnown, domain.StudyAlreadyKnownEvent{
		OwnerID: OwnerID, StudyItem: word, ProgressID: "study-progress-primed",
		Source: domain.StudyAlreadyKnownPriming, AnsweredAt: now,
	})
	store.studyReviewLog = append(store.studyReviewLog, domain.StudyReviewLog{
		OwnerID: OwnerID, ProgressID: "study-progress-primed",
	})

	assert.True(t, store.screenedLocked(OwnerID, "study-progress-primed"))
	count, err := store.CountStudyScreenedWords(context.Background(), OwnerID, "de")
	require.NoError(t, err)
	assert.Zero(t, count, "the checked count counts Most common answers only")
	load := store.screeningReviewLoadLocked(OwnerID, "de")
	require.Len(t, load, 1)
	assert.Equal(t, 1, load[0].Scheduled)
	assert.Equal(t, 1, load[0].Reviewed)
}
