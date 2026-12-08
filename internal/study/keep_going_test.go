package study

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keepGoingNow is 09:00 on a Study day: the day began at 05:00 and the next one
// begins at 05:00 tomorrow.
var keepGoingNow = time.Date(2026, time.November, 25, 9, 0, 0, 0, domain.StudyLocation())

// earlyWord is a word in study in the Review state, not due today: its review
// fell due elapsed days from now with the given stability.
func earlyWord(lemma string, stability float64, elapsed int) domain.StudyProgress {
	elapsedAt := time.Duration(elapsed) * 24 * time.Hour
	word := domain.StudyProgress{
		ID:           lemma,
		StudyItem:    domain.WordItem("de", lemma, "NOUN", ""),
		IntroducedAt: keepGoingNow.AddDate(0, 0, -60),
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Stability: stability, Difficulty: 5,
			ScheduledDays: 1, Reps: 6,
			Due:        keepGoingNow.Add(elapsedAt),
			LastReview: keepGoingNow.Add(-elapsedAt),
		},
	}
	return word
}

// keepGoing picks what Keep going serves with the real FSRS scheduler, when no
// Mature word has a ready Review context.
func keepGoing(t *testing.T, progress []domain.StudyProgress, status domain.StudyStatus) (domain.StudyProgress, bool) {
	t.Helper()
	return keepGoingWith(t, progress, status, nil)
}

// keepGoingWith is keepGoing with the ready Review contexts the selector reads.
func keepGoingWith(t *testing.T, progress []domain.StudyProgress, status domain.StudyStatus, readyContexts map[string]domain.ReviewContext) (domain.StudyProgress, bool) {
	t.Helper()
	item, ok, err := domain.NextStudyKeepGoing(progress, status, readyContexts, keepGoingNow, NewScheduler(), NewScheduler())
	require.NoError(t, err)
	return item, ok
}

func TestNextStudyKeepGoingServesADueSameDayRepeatFirst(t *testing.T) {
	t.Parallel()
	repeat := earlyWord("wiederholung", 5, 5)
	repeat.Memory.State = domain.StudyStateRelearning
	repeat.Memory.Due = keepGoingNow.Add(-time.Minute)
	repeat.Memory.LastReview = keepGoingNow.Add(-10 * time.Minute)
	candidate := earlyWord("kandidat", 5, 5)

	item, ok := keepGoing(t, []domain.StudyProgress{candidate, repeat}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Equal(t, "wiederholung", item.CanonicalLemma, "a due same-day repeat is served before an Early review")
}

func TestNextStudyKeepGoingNeverOffersAWordDueInToday(t *testing.T) {
	t.Parallel()
	dueToday := earlyWord("heute", 5, 5)
	dueToday.Memory.Due = domain.StudyDayStart(keepGoingNow)
	dueToday.Memory.LastReview = keepGoingNow.AddDate(0, 0, -3)

	_, ok := keepGoing(t, []domain.StudyProgress{dueToday}, domain.StudyStatusAcquiring)
	assert.False(t, ok, "a word due in Today stays in Today")

	candidate := earlyWord("kandidat", 5, 5)
	item, ok := keepGoing(t, []domain.StudyProgress{dueToday, candidate}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Equal(t, "kandidat", item.CanonicalLemma)
}

func TestNextStudyKeepGoingExcludesWordsAboveTheRecallFloor(t *testing.T) {
	t.Parallel()
	// A 30-day stability reviewed a day ago is recalled with 0.995 certainty,
	// above KeepGoingRecallFloor.
	strong := earlyWord("stark", 30, 1)
	_, ok := keepGoing(t, []domain.StudyProgress{strong}, domain.StudyStatusAcquiring)
	assert.False(t, ok, "a word the learner is almost sure to recall is never offered")

	// At a stability of 5 reviewed five days ago the recall is exactly 0.90,
	// below the floor.
	atFloor := earlyWord("grenze", 5, 5)
	item, ok := keepGoing(t, []domain.StudyProgress{atFloor}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Equal(t, "grenze", item.CanonicalLemma)
}

func TestNextStudyKeepGoingExcludesWordsItMayNotOffer(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(*domain.StudyProgress)
	}{
		{"Mature", func(p *domain.StudyProgress) { p.Memory.ScheduledDays = domain.MatureDays }},
		{"held", func(p *domain.StudyProgress) { p.Held = true }},
		// A discard holds the word (ListStudyProgress derives Held from it).
		{"discarded", func(p *domain.StudyProgress) { p.Held = true }},
		{"withdrawn", func(p *domain.StudyProgress) { p.Withdrawn = true }},
		{"reintroducing", func(p *domain.StudyProgress) { p.Reintroducing = true }},
		{"re-introduced today", func(p *domain.StudyProgress) { p.ContextReportedAt = keepGoingNow.Add(-time.Hour) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			word := earlyWord("wort", 5, 5)
			tc.mutate(&word)
			_, ok := keepGoing(t, []domain.StudyProgress{word}, domain.StudyStatusAcquiring)
			assert.False(t, ok)
		})
	}
}

func TestNextStudyKeepGoingOffersAnIdiomWithoutAContext(t *testing.T) {
	t.Parallel()
	idiom := earlyWord("auf jeden fall", 5, 5)
	idiom.StudyItem = domain.IdiomItem("de", "auf jeden fall")

	item, ok := keepGoing(t, []domain.StudyProgress{idiom}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Equal(t, "auf jeden fall", item.CanonicalLemma)
}

func TestNextStudyKeepGoingPrefersTheLowerRecallAtEqualStability(t *testing.T) {
	t.Parallel()
	// Both words share a 10-day stability; the one reviewed eight days ago is
	// recalled less, so reviewing it gains more.
	weaker := earlyWord("schwach", 10, 8)
	stronger := earlyWord("staerker", 10, 5)

	item, ok := keepGoing(t, []domain.StudyProgress{stronger, weaker}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Equal(t, "schwach", item.CanonicalLemma)
}

func TestNextStudyKeepGoingStopsWhenNothingIsWorthTheTime(t *testing.T) {
	t.Parallel()
	// A very hard word with a large stability: a Got it now would add little
	// for the time a review takes, below KeepGoingStopScore.
	hard := earlyWord("hart", 1000, 320)
	hard.Memory.Difficulty = 10

	_, ok := keepGoing(t, []domain.StudyProgress{hard}, domain.StudyStatusAcquiring)
	assert.False(t, ok, "a card below the stop score ends Keep going")
}

func TestNextStudyKeepGoingOffersNothingForAPausedLanguage(t *testing.T) {
	t.Parallel()
	word := earlyWord("pausiert", 5, 5)

	_, ok := keepGoing(t, []domain.StudyProgress{word}, domain.StudyStatusPaused)
	assert.False(t, ok, "a Paused language has no Keep going")
}

func TestStudyTodayDoneForKeepGoingLeavesASameDayRepeatToKeepGoing(t *testing.T) {
	t.Parallel()
	dueReview := earlyWord("heute", 5, 5)
	dueReview.Memory.Due = domain.StudyDayStart(keepGoingNow)
	dueReview.Memory.LastReview = keepGoingNow.AddDate(0, 0, -3)
	assert.False(t, domain.StudyTodayDoneForKeepGoing([]domain.StudyProgress{dueReview}, domain.StudyBatchLedger{}, false, keepGoingNow),
		"a review due in Today keeps it open")

	repeat := earlyWord("wieder", 5, 5)
	repeat.Memory.State = domain.StudyStateRelearning
	repeat.Memory.Due = keepGoingNow.Add(10 * time.Minute)
	repeat.Memory.LastReview = keepGoingNow.Add(-time.Minute)
	assert.True(t, domain.StudyTodayDoneForKeepGoing([]domain.StudyProgress{repeat}, domain.StudyBatchLedger{}, false, keepGoingNow),
		"a same-day repeat is Keep going's, so grading Again there stays there")

	assert.False(t, domain.StudyTodayDoneForKeepGoing(nil, domain.StudyBatchLedger{}, true, keepGoingNow), "an undecided batch keeps Today open")
	assert.True(t, domain.StudyTodayDoneForKeepGoing(nil, domain.StudyBatchLedger{Declined: 1}, true, keepGoingNow), "a declined batch keeps Today Done")
	assert.True(t, domain.StudyTodayDoneForKeepGoing(nil, domain.StudyBatchLedger{}, false, keepGoingNow))
}

// matureWord is earlyWord on a Mature schedule: an Early review candidate that
// rotates through Review contexts.
func matureWord(lemma string) domain.StudyProgress {
	word := earlyWord(lemma, 5, 5)
	word.Memory.ScheduledDays = domain.MatureDays
	return word
}

func TestNextStudyKeepGoingNeedsAReadyContextForAMatureWord(t *testing.T) {
	t.Parallel()
	word := matureWord("reif")

	_, ok := keepGoing(t, []domain.StudyProgress{word}, domain.StudyStatusAcquiring)
	assert.False(t, ok, "a Mature word without a ready Review context is not offered")
	assert.False(t, domain.StudyKeepGoingCandidate(word, nil, keepGoingNow))

	ready := map[string]domain.ReviewContext{
		word.ID: {ID: "context", ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees},
	}
	assert.True(t, domain.StudyKeepGoingCandidate(word, ready, keepGoingNow), "a ready Review context makes the Mature word a candidate")
	item, ok := keepGoingWith(t, []domain.StudyProgress{word}, domain.StudyStatusAcquiring, ready)
	require.True(t, ok)
	assert.Equal(t, "reif", item.CanonicalLemma, "a Mature word with a ready Review context is offered")
}

func TestStudyKeepGoingReadyContextsNeedReadText(t *testing.T) {
	t.Parallel()
	word := matureWord("reif")
	context := domain.ReviewContext{
		ID: "ready", ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees,
		BookID: "book", BookStartOffset: 10,
	}
	read := []domain.StudyBookReadText{{BookID: "book", Ranges: []domain.StudyReadRange{{Start: 0, End: 100}}}}

	ready := domain.StudyKeepGoingReadyContexts([]domain.StudyProgress{word}, []domain.ReviewContext{context}, read)
	require.Contains(t, ready, word.ID)
	assert.Equal(t, context.ID, ready[word.ID].ID, "a ready context inside Read text is the word's next one")

	outside := domain.StudyKeepGoingReadyContexts([]domain.StudyProgress{word}, []domain.ReviewContext{context}, nil)
	assert.NotContains(t, outside, word.ID, "a context outside Read text is not ready")
}

func TestStudyKeepGoingEarlyReviewsScoresAMatureWordWithoutAContextAsIfReady(t *testing.T) {
	t.Parallel()
	word := matureWord("reif")

	scored, err := domain.StudyKeepGoingEarlyReviews(
		[]domain.StudyProgress{word}, nil, keepGoingNow, NewScheduler(), NewScheduler())
	require.NoError(t, err)
	require.Len(t, scored, 1)
	assert.True(t, scored[0].NeedsContext, "a Mature word without a ready context needs one")

	ready := map[string]domain.ReviewContext{word.ID: {ID: "context", ProgressID: word.ID}}
	scored, err = domain.StudyKeepGoingEarlyReviews(
		[]domain.StudyProgress{word}, ready, keepGoingNow, NewScheduler(), NewScheduler())
	require.NoError(t, err)
	require.Len(t, scored, 1)
	assert.False(t, scored[0].NeedsContext, "a Mature word with a ready context needs none")
}

func TestKeepGoingContextPlanTakesTheLeadingWordsUpToTheLimit(t *testing.T) {
	t.Parallel()
	scored := []domain.StudyKeepGoingScored{
		{Progress: domain.StudyProgress{ID: "low"}, Score: 0.1, NeedsContext: true},
		{Progress: domain.StudyProgress{ID: "ready"}, Score: 0.9},
		{Progress: domain.StudyProgress{ID: "high"}, Score: 0.8, NeedsContext: true},
		{Progress: domain.StudyProgress{ID: "top"}, Score: 0.95, NeedsContext: true},
	}
	for range 12 {
		scored = append(scored, domain.StudyKeepGoingScored{
			Progress:     domain.StudyProgress{ID: "many"},
			Score:        0.01,
			NeedsContext: true,
		})
	}

	plan := domain.KeepGoingContextPlan(scored, domain.KeepGoingContextPlanLimit)
	require.Len(t, plan, domain.KeepGoingContextPlanLimit, "planning takes at most the limit")
	assert.Equal(t, "top", plan[0].ID, "the highest score leads")
	assert.Equal(t, "high", plan[1].ID)
	assert.Equal(t, "low", plan[2].ID)
	for _, word := range plan {
		assert.NotEqual(t, "ready", word.ID, "a word with a ready context is not planned")
	}
}
