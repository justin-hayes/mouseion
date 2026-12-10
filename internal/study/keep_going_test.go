package study

import (
	"fmt"
	"slices"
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

// unintroducedWordAt is a word introduced at the given time and not yet
// answered, so it is unintroduced on the current Study day.
func unintroducedWordAt(lemma string, at time.Time) domain.StudyProgress {
	return domain.StudyProgress{
		ID:           lemma,
		StudyItem:    domain.WordItem("de", lemma, "NOUN", ""),
		IntroducedAt: at,
		Memory:       domain.StudyMemory{State: domain.StudyStateNew, Due: at},
	}
}

// keepGoing picks what Keep going serves with the real FSRS scheduler, with no
// ready Review contexts and no reading evidence.
func keepGoing(t *testing.T, progress []domain.StudyProgress, status domain.StudyStatus) (domain.StudyProgress, bool) {
	t.Helper()
	return keepGoingWithReading(t, progress, status, domain.KeepGoingReading{})
}

// keepGoingWith is keepGoing with the ready Review contexts the selector reads.
func keepGoingWith(t *testing.T, progress []domain.StudyProgress, status domain.StudyStatus, readyContexts map[string]domain.ReviewContext) (domain.StudyProgress, bool) {
	t.Helper()
	return keepGoingWithEvidence(t, progress, status, readyContexts, domain.KeepGoingReading{})
}

// keepGoingWithReading picks what Keep going serves with the given reading
// evidence.
func keepGoingWithReading(t *testing.T, progress []domain.StudyProgress, status domain.StudyStatus, reading domain.KeepGoingReading) (domain.StudyProgress, bool) {
	t.Helper()
	return keepGoingWithEvidence(t, progress, status, nil, reading)
}

// keepGoingWithEvidence picks what Keep going serves with both the ready Review
// contexts and the reading evidence the selector reads.
func keepGoingWithEvidence(t *testing.T, progress []domain.StudyProgress, status domain.StudyStatus, readyContexts map[string]domain.ReviewContext, reading domain.KeepGoingReading) (domain.StudyProgress, bool) {
	t.Helper()
	choice, ok := keepGoingChoice(t, progress, nil, status, readyContexts, reading)
	return choice.Progress, ok
}

// keepGoingChoice picks what Keep going serves, with the given new-word
// candidates too.
func keepGoingChoice(t *testing.T, progress []domain.StudyProgress, newWords []domain.StudyBatchItem, status domain.StudyStatus, readyContexts map[string]domain.ReviewContext, reading domain.KeepGoingReading) (domain.StudyKeepGoingChoice, bool) {
	t.Helper()
	return keepGoingChoiceWithProduction(t, progress, newWords, nil, status, readyContexts, reading)
}

// keepGoingChoiceWithProduction picks what Keep going serves with the given
// Production candidates too.
func keepGoingChoiceWithProduction(t *testing.T, progress []domain.StudyProgress, newWords []domain.StudyBatchItem, production []domain.StudyProductionCandidate, status domain.StudyStatus, readyContexts map[string]domain.ReviewContext, reading domain.KeepGoingReading) (domain.StudyKeepGoingChoice, bool) {
	t.Helper()
	choice, ok, err := domain.NextStudyKeepGoing(progress, newWords, production, nil, status, readyContexts, reading, keepGoingNow, NewScheduler(), NewScheduler())
	require.NoError(t, err)
	return choice, ok
}

// keepGoingWithNewWords picks what Keep going serves with no ready Review
// contexts and no reading evidence.
func keepGoingWithNewWords(t *testing.T, progress []domain.StudyProgress, newWords []domain.StudyBatchItem, status domain.StudyStatus) (domain.StudyKeepGoingChoice, bool) {
	t.Helper()
	return keepGoingChoice(t, progress, newWords, status, nil, domain.KeepGoingReading{})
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

	assert.True(t, domain.StudyKeepGoingDueRepeat([]domain.StudyProgress{candidate, repeat}, keepGoingNow))
	assert.False(t, domain.StudyKeepGoingDueRepeat([]domain.StudyProgress{candidate}, keepGoingNow))
	repeat.Memory.Due = keepGoingNow.Add(time.Minute)
	assert.False(t, domain.StudyKeepGoingDueRepeat([]domain.StudyProgress{repeat}, keepGoingNow), "a repeat not yet due is not served first")
}

// pendingRepeat is a word still repeating on the same day, due in fromNow: a
// same-day repeat that is not due yet.
func pendingRepeat(lemma string, fromNow time.Duration) domain.StudyProgress {
	word := earlyWord(lemma, 5, 5)
	word.Memory.State = domain.StudyStateRelearning
	word.Memory.Due = keepGoingNow.Add(fromNow)
	word.Memory.LastReview = keepGoingNow.Add(-time.Minute)
	return word
}

func TestNextStudyKeepGoingServesAPendingSameDayRepeatInsteadOfStopping(t *testing.T) {
	t.Parallel()
	repeat := pendingRepeat("spaeter", 5*time.Minute)

	item, ok := keepGoing(t, []domain.StudyProgress{repeat}, domain.StudyStatusAcquiring)
	require.True(t, ok, "a pending same-day repeat keeps Keep going from stopping")
	assert.Equal(t, "spaeter", item.CanonicalLemma)
}

func TestNextStudyKeepGoingPrefersAScoredCardToAPendingRepeat(t *testing.T) {
	t.Parallel()
	candidate := earlyWord("kandidat", 5, 5)
	repeat := pendingRepeat("spaeter", time.Minute)

	item, ok := keepGoing(t, []domain.StudyProgress{candidate, repeat}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Equal(t, "kandidat", item.CanonicalLemma, "a scored card above the stop score beats a pending repeat")
}

func TestNextStudyKeepGoingServesTheSoonestPendingRepeat(t *testing.T) {
	t.Parallel()
	later := pendingRepeat("spaeter", 8*time.Minute)
	sooner := pendingRepeat("frueher", 2*time.Minute)

	item, ok := keepGoing(t, []domain.StudyProgress{later, sooner}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Equal(t, "frueher", item.CanonicalLemma, "the soonest pending repeat comes first")

	// Equal due times keep the order Today's repeats use: the lower lemma.
	first := pendingRepeat("anfang", 5*time.Minute)
	second := pendingRepeat("zweit", 5*time.Minute)
	item, ok = keepGoing(t, []domain.StudyProgress{second, first}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Equal(t, "anfang", item.CanonicalLemma)
}

func TestNextStudyKeepGoingServesAPendingRepeatWhenNothingIsWorthTheTime(t *testing.T) {
	t.Parallel()
	// A very hard word with a large stability is below KeepGoingStopScore.
	hard := earlyWord("hart", 1000, 320)
	hard.Memory.Difficulty = 10
	repeat := pendingRepeat("spaeter", 5*time.Minute)

	item, ok := keepGoing(t, []domain.StudyProgress{hard, repeat}, domain.StudyStatusAcquiring)
	require.True(t, ok, "the pending repeat is served instead of ending")
	assert.Equal(t, "spaeter", item.CanonicalLemma)
}

func TestNextStudyKeepGoingDoesNotServeAPendingRepeatItMayNotOffer(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(*domain.StudyProgress)
	}{
		{"held", func(p *domain.StudyProgress) { p.Held = true }},
		{"withdrawn", func(p *domain.StudyProgress) { p.Withdrawn = true }},
		{"reintroducing", func(p *domain.StudyProgress) { p.Reintroducing = true }},
		{"re-introduced today", func(p *domain.StudyProgress) { p.ContextReportedAt = keepGoingNow.Add(-time.Hour) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repeat := pendingRepeat("gesperrt", 5*time.Minute)
			tc.mutate(&repeat)
			_, ok := keepGoing(t, []domain.StudyProgress{repeat}, domain.StudyStatusAcquiring)
			assert.False(t, ok, "a pending repeat it may not offer does not keep Keep going going")
		})
	}
}

func TestNextStudyKeepGoingServesAPendingRepeatCappedAtTheBoundary(t *testing.T) {
	t.Parallel()
	// A repeat capped at the next Study-day boundary is still a same-day
	// repeat, so Keep going serves it rather than stopping.
	repeat := pendingRepeat("morgen", 0)
	repeat.Memory.LastReview = domain.StudyDayStart(keepGoingNow)
	repeat.Memory.Due = domain.NextStudyDayStart(keepGoingNow)

	item, ok := keepGoing(t, []domain.StudyProgress{repeat}, domain.StudyStatusAcquiring)
	require.True(t, ok, "a repeat capped at the boundary keeps Keep going going")
	assert.Equal(t, "morgen", item.CanonicalLemma)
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

func TestStudyUnintroducedBatchWordsLeavesKeepGoingIntroductionsToKeepGoing(t *testing.T) {
	t.Parallel()
	// A word introduced by a batch and one introduced from Keep going, both
	// still unanswered. The batch recorded a take; the Keep going introduction
	// did not and has an introduction instant of its own.
	batchAt := keepGoingNow.Add(-2 * time.Hour)
	batchA := unintroducedWordAt("stapel-a", batchAt)
	batchB := unintroducedWordAt("stapel-b", batchAt)
	lone := unintroducedWordAt("einzeln", keepGoingNow.Add(-time.Hour))

	t.Run("a taken batch's unanswered words are Today's", func(t *testing.T) {
		t.Parallel()
		got := domain.StudyUnintroducedBatchWords([]domain.StudyProgress{batchA, batchB}, domain.StudyBatchLedger{Taken: 1}, keepGoingNow)
		require.Len(t, got, 2)
	})
	t.Run("a Keep going introduction is its own card", func(t *testing.T) {
		t.Parallel()
		got := domain.StudyUnintroducedBatchWords([]domain.StudyProgress{batchA, batchB, lone}, domain.StudyBatchLedger{Taken: 1}, keepGoingNow)
		require.Len(t, got, 2, "only the batch's words are Today's")
		ids := make([]string, 0, len(got))
		for _, word := range got {
			ids = append(ids, word.ID)
		}
		assert.NotContains(t, ids, "einzeln")
	})
	t.Run("a day with no take has no batch words", func(t *testing.T) {
		t.Parallel()
		got := domain.StudyUnintroducedBatchWords([]domain.StudyProgress{lone}, domain.StudyBatchLedger{}, keepGoingNow)
		assert.Empty(t, got)
	})
}

func TestStudyUnintroducedBatchWordsTreatsEveryInstantAsABatchWhenNoMoreExist(t *testing.T) {
	t.Parallel()
	// A one-word batch and a Keep going introduction share the manual clock's
	// instant in a test; the ledger says only one take exists, so the instant
	// is the batch's and the word is Today's.
	word := unintroducedWordAt("einzeln", keepGoingNow)
	got := domain.StudyUnintroducedBatchWords([]domain.StudyProgress{word}, domain.StudyBatchLedger{Taken: 1}, keepGoingNow)
	require.Len(t, got, 1)
}

func TestStudyTodayDoneForKeepGoingLeavesASameDayRepeatToKeepGoing(t *testing.T) {
	t.Parallel()
	t.Run("a review due in Today keeps it open", func(t *testing.T) {
		t.Parallel()
		dueReview := earlyWord("heute", 5, 5)
		dueReview.Memory.Due = domain.StudyDayStart(keepGoingNow)
		dueReview.Memory.LastReview = keepGoingNow.AddDate(0, 0, -3)
		require.False(t, domain.StudyTodayDoneForKeepGoing([]domain.StudyProgress{dueReview}, domain.StudyBatchLedger{}, false, domain.StudyPrimerToday{}, keepGoingNow))
	})
	t.Run("a same-day repeat is Keep going's", func(t *testing.T) {
		t.Parallel()
		repeat := earlyWord("wieder", 5, 5)
		repeat.Memory.State = domain.StudyStateRelearning
		repeat.Memory.Due = keepGoingNow.Add(10 * time.Minute)
		repeat.Memory.LastReview = keepGoingNow.Add(-time.Minute)
		require.True(t, domain.StudyTodayDoneForKeepGoing([]domain.StudyProgress{repeat}, domain.StudyBatchLedger{}, false, domain.StudyPrimerToday{}, keepGoingNow),
			"grading Again there stays there")
	})
	t.Run("an undecided batch keeps Today open", func(t *testing.T) {
		t.Parallel()
		require.False(t, domain.StudyTodayDoneForKeepGoing(nil, domain.StudyBatchLedger{}, true, domain.StudyPrimerToday{}, keepGoingNow))
	})
	t.Run("a declined batch keeps Today Done", func(t *testing.T) {
		t.Parallel()
		require.True(t, domain.StudyTodayDoneForKeepGoing(nil, domain.StudyBatchLedger{Declined: 1}, true, domain.StudyPrimerToday{}, keepGoingNow))
	})
	t.Run("nothing left is Done", func(t *testing.T) {
		t.Parallel()
		require.True(t, domain.StudyTodayDoneForKeepGoing(nil, domain.StudyBatchLedger{}, false, domain.StudyPrimerToday{}, keepGoingNow))
	})
}

// matureWord is earlyWord on a Mature schedule: an Early review candidate that
// rotates through Review contexts.
func matureWord() domain.StudyProgress {
	word := earlyWord("reif", 5, 5)
	word.Memory.ScheduledDays = domain.MatureDays
	return word
}

func TestNextStudyKeepGoingNeedsAReadyContextForAMatureWord(t *testing.T) {
	t.Parallel()
	word := matureWord()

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
	word := matureWord()
	context := domain.ReviewContext{
		ID: "ready", ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees,
		BookID: "book", BookStartOffset: 10,
	}
	read := []domain.StudyBookReadText{{BookID: "book", Ranges: []domain.StudyReadRange{{Start: 0, End: 100}}}}

	ready := domain.StudyKeepGoingReadyContexts([]domain.StudyProgress{word}, []domain.ReviewContext{context}, read, nil)
	require.Contains(t, ready, word.ID)
	assert.Equal(t, context.ID, ready[word.ID].ID, "a ready context inside Read text is the word's next one")

	outside := domain.StudyKeepGoingReadyContexts([]domain.StudyProgress{word}, []domain.ReviewContext{context}, nil, nil)
	assert.NotContains(t, outside, word.ID, "a context outside Read text is not ready")
}

func TestStudyKeepGoingReadyContextsPreferADistinctForm(t *testing.T) {
	t.Parallel()
	word := matureWord()
	regular := domain.ReviewContext{
		ID: "regular", ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, BookID: "book",
		SentenceOrdinal: 1, TokenOrdinal: 1, Form: domain.StudyContextForm{Surface: "reif"},
	}
	distinct := domain.ReviewContext{
		ID: "distinct", ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, BookID: "book",
		SentenceOrdinal: 9, TokenOrdinal: 1, Form: domain.StudyContextForm{Surface: "rief"},
	}
	read := []domain.StudyBookReadText{{BookID: "book", Ranges: []domain.StudyReadRange{{Start: 0, End: 100}}}}
	shown := domain.StudyEvidenceForms{word.StudyItem: {"reif": keepGoingNow}}

	ready := domain.StudyKeepGoingReadyContexts([]domain.StudyProgress{word}, []domain.ReviewContext{regular, distinct}, read, shown)

	require.Contains(t, ready, word.ID)
	assert.Equal(t, "distinct", ready[word.ID].ID, "Keep going uses a Distinct form first within its step")
}

func TestStudyKeepGoingEarlyReviewsScoresAMatureWordWithoutAContextAsIfReady(t *testing.T) {
	t.Parallel()
	word := matureWord()

	scored, err := domain.StudyKeepGoingEarlyReviews(
		[]domain.StudyProgress{word}, nil, domain.KeepGoingReading{}, keepGoingNow, NewScheduler(), NewScheduler())
	require.NoError(t, err)
	require.Len(t, scored, 1)
	assert.True(t, scored[0].NeedsContext, "a Mature word without a ready context needs one")

	ready := map[string]domain.ReviewContext{word.ID: {ID: "context", ProgressID: word.ID}}
	scored, err = domain.StudyKeepGoingEarlyReviews(
		[]domain.StudyProgress{word}, ready, domain.KeepGoingReading{}, keepGoingNow, NewScheduler(), NewScheduler())
	require.NoError(t, err)
	require.Len(t, scored, 1)
	assert.False(t, scored[0].NeedsContext, "a Mature word with a ready context needs none")
}

// A ready Review context that shows a Distinct form lifts the Early review's
// reading weight: by DistinctFormWeight, or by UpcomingDistinctFormWeight when
// that form is in a Started Book's upcoming text. A form Study has shown does
// not lift it (ADR 0165 decision 4).
func TestStudyKeepGoingEarlyReviewsWeighADistinctForm(t *testing.T) {
	t.Parallel()
	word := matureWord()
	shown := domain.StudyEvidenceForms{word.StudyItem: {"reif": keepGoingNow}}
	distinct := domain.ReviewContext{ID: "context", ProgressID: word.ID, Form: domain.StudyContextForm{Surface: "rief"}}
	upcoming := map[domain.StudyItem]domain.StudyUpcomingFormSet{
		word.StudyItem: {distinct.Form: {"book": 3}},
	}
	cases := []struct {
		name    string
		context domain.ReviewContext
		reading domain.KeepGoingReading
		want    float64
	}{
		{
			name:    "a Distinct form",
			context: distinct,
			reading: domain.KeepGoingReading{Shown: shown},
			want:    domain.DistinctFormWeight,
		},
		{
			name:    "an upcoming Distinct form",
			context: distinct,
			reading: domain.KeepGoingReading{Shown: shown, Signals: domain.StudyReadingSignals{UpcomingForms: upcoming}},
			want:    domain.UpcomingDistinctFormWeight,
		},
		{
			name:    "an upcoming Distinct form in another case",
			context: distinct,
			reading: domain.KeepGoingReading{Shown: shown, Signals: domain.StudyReadingSignals{UpcomingForms: map[domain.StudyItem]domain.StudyUpcomingFormSet{
				word.StudyItem: {{Surface: "Rief"}: {"book": 3}},
			}}},
			want: domain.UpcomingDistinctFormWeight,
		},
		{
			name:    "a form already shown",
			context: domain.ReviewContext{ID: "context", ProgressID: word.ID, Form: domain.StudyContextForm{Surface: "reif"}},
			reading: domain.KeepGoingReading{Shown: shown},
			want:    1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plain, err := domain.StudyKeepGoingEarlyReviews(
				[]domain.StudyProgress{word}, nil, tc.reading, keepGoingNow, NewScheduler(), NewScheduler())
			require.NoError(t, err)
			require.Len(t, plain, 1)
			weighted, err := domain.StudyKeepGoingEarlyReviews(
				[]domain.StudyProgress{word}, map[string]domain.ReviewContext{word.ID: tc.context}, tc.reading, keepGoingNow, NewScheduler(), NewScheduler())
			require.NoError(t, err)
			require.Len(t, weighted, 1)
			require.InDelta(t, plain[0].Score*tc.want, weighted[0].Score, 1e-9)
		})
	}
}

// A candidate whose ready context shows a Distinct form beats an otherwise equal
// one, even when the tie-break would name the other word.
func TestNextStudyKeepGoingPrefersADistinctForm(t *testing.T) {
	t.Parallel()
	regular := earlyWord("anfang", 5, 5)
	regular.Memory.ScheduledDays = domain.MatureDays
	distinct := earlyWord("greifen", 5, 5)
	distinct.Memory.ScheduledDays = domain.MatureDays
	ready := map[string]domain.ReviewContext{
		regular.ID:  {ID: "regular", ProgressID: regular.ID, Form: domain.StudyContextForm{Surface: "anfang"}},
		distinct.ID: {ID: "distinct", ProgressID: distinct.ID, Form: domain.StudyContextForm{Surface: "griff"}},
	}
	reading := domain.KeepGoingReading{Shown: domain.StudyEvidenceForms{
		regular.StudyItem:  {"anfang": keepGoingNow},
		distinct.StudyItem: {"greifen": keepGoingNow},
	}}

	item, ok := keepGoingWithEvidence(t, []domain.StudyProgress{regular, distinct}, domain.StudyStatusAcquiring, ready, reading)
	require.True(t, ok)
	assert.Equal(t, "greifen", item.CanonicalLemma, "the candidate whose context shows a Distinct form wins")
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
	planned := make([]string, 0, len(plan))
	for _, word := range plan {
		planned = append(planned, word.ID)
	}
	assert.NotContains(t, planned, "ready", "a word with a ready context is not planned")
}

// equalEarlyWord is a word in study with the same memory state as any other
// equalEarlyWord, so a test's reading evidence alone decides between them.
func equalEarlyWord(lemma string) domain.StudyProgress {
	return earlyWord(lemma, 5, 5)
}

func TestNextStudyKeepGoingPrefersTheCurrentReadingAtEqualCounts(t *testing.T) {
	t.Parallel()
	current := equalEarlyWord("anfang")
	other := equalEarlyWord("zweit")
	reading := domain.KeepGoingReading{Signals: domain.StudyReadingSignals{
		CurrentBookID:   "current",
		UpcomingCurrent: map[domain.StudyItem]int{current.StudyItem: 3},
		UpcomingOther: []domain.StudyBookUpcoming{{
			BookID: "other",
			Counts: map[domain.StudyItem]int{other.StudyItem: 3},
		}},
	}}

	item, ok := keepGoingWithReading(t, []domain.StudyProgress{other, current}, domain.StudyStatusAcquiring, reading)
	require.True(t, ok)
	assert.Equal(t, "anfang", item.CanonicalLemma, "the Current reading outweighs another Started Book at equal counts")
}

func TestNextStudyKeepGoingPrefersALookedUpWord(t *testing.T) {
	t.Parallel()
	lookedUp := equalEarlyWord("gesucht")
	plain := equalEarlyWord("schlicht")
	reading := domain.KeepGoingReading{Signals: domain.StudyReadingSignals{
		LookupCounts: map[domain.StudyItem]int{lookedUp.StudyItem: 2},
	}}

	item, ok := keepGoingWithReading(t, []domain.StudyProgress{plain, lookedUp}, domain.StudyStatusAcquiring, reading)
	require.True(t, ok)
	assert.Equal(t, "gesucht", item.CanonicalLemma, "a looked-up word outweighs one not looked up")
}

func TestNextStudyKeepGoingScoresAWordWithNoReadingEvidenceByItsOccurrences(t *testing.T) {
	t.Parallel()
	frequent := equalEarlyWord("haeufig")
	rare := equalEarlyWord("selten")
	reading := domain.KeepGoingReading{Occurrences: map[domain.StudyItem]int64{frequent.StudyItem: 3}}

	item, ok := keepGoingWithReading(t, []domain.StudyProgress{rare, frequent}, domain.StudyStatusAcquiring, reading)
	require.True(t, ok)
	assert.Equal(t, "haeufig", item.CanonicalLemma, "a word with no reading evidence still scores, lifted by its library occurrences")

	plain, ok := keepGoingWithReading(t, []domain.StudyProgress{rare}, domain.StudyStatusAcquiring, domain.KeepGoingReading{})
	require.True(t, ok)
	assert.Equal(t, "selten", plain.CanonicalLemma, "a word with no reading evidence weighs 1 and is still offered")
}

func TestStudyKeepGoingReasonPrefersTheBookAboutToNeedTheWord(t *testing.T) {
	t.Parallel()
	word := equalEarlyWord("anfang")
	signals := domain.StudyReadingSignals{
		CurrentBookID:   "current",
		UpcomingCurrent: map[domain.StudyItem]int{word.StudyItem: 2},
		UpcomingOther: []domain.StudyBookUpcoming{{
			BookID: "other",
			Counts: map[domain.StudyItem]int{word.StudyItem: 4},
		}},
		LookupCounts: map[domain.StudyItem]int{word.StudyItem: 5},
	}

	reason := domain.StudyKeepGoingReason(word, signals, keepGoingNow)
	assert.Equal(t, 4, reason.Count, "the Book with the most upcoming occurrences wins")
	assert.Equal(t, "other", reason.BookID)
	assert.Equal(t, 5, reason.LookupCount, "the Lookup count stays available as the next reason")
	assert.Equal(t, 5, reason.DueInDays)

	signals.UpcomingOther[0].Counts[word.StudyItem] = 2
	reason = domain.StudyKeepGoingReason(word, signals, keepGoingNow)
	assert.Equal(t, "current", reason.BookID, "the Current reading keeps a tie against another Book")
	assert.Equal(t, 2, reason.Count)
}

func TestStudyKeepGoingReasonFallsBackToTheLookupCountThenTheDueDate(t *testing.T) {
	t.Parallel()
	word := equalEarlyWord("gesucht")

	reason := domain.StudyKeepGoingReason(word, domain.StudyReadingSignals{
		LookupCounts: map[domain.StudyItem]int{word.StudyItem: 3},
	}, keepGoingNow)
	assert.Equal(t, 3, reason.LookupCount)
	assert.Empty(t, reason.BookID)

	reason = domain.StudyKeepGoingReason(word, domain.StudyReadingSignals{}, keepGoingNow)
	assert.Equal(t, 5, reason.DueInDays, "a word due in five Study days says so")
	assert.Zero(t, reason.Count)
	assert.Zero(t, reason.LookupCount)
}

func TestStudyKeepGoingReasonNamesNoBookTheWordIsNotUpcomingIn(t *testing.T) {
	t.Parallel()
	word := equalEarlyWord("einsam")
	signals := domain.StudyReadingSignals{
		CurrentBookID:   "current",
		UpcomingCurrent: map[domain.StudyItem]int{domain.WordItem("de", "anfang", "NOUN", ""): 3},
	}

	reason := domain.StudyKeepGoingReason(word, signals, keepGoingNow)
	assert.Empty(t, reason.BookID, "the Current reading is not about to need the word")
	assert.Zero(t, reason.Count)
	assert.Equal(t, 5, reason.DueInDays, "the reason falls through to the due date")
}

func TestStudyKeepGoingReasonNeverSaysDayZero(t *testing.T) {
	t.Parallel()
	word := equalEarlyWord("spaeter")
	word.Memory.Due = keepGoingNow.Add(2 * time.Hour)
	word.Memory.LastReview = keepGoingNow.Add(-time.Hour)

	reason := domain.StudyKeepGoingReason(word, domain.StudyReadingSignals{}, keepGoingNow)
	assert.Equal(t, 1, reason.DueInDays, "a word due later today is not due in zero days")
}

// The Distinct-form reason names the form and the Started Book about to need it
// most, keeping the word reason's tie rule; it exists only when the context's
// form is Distinct (ADR 0165 decision 4).
func TestStudyKeepGoingFormReasonNamesTheFormAndItsBook(t *testing.T) {
	t.Parallel()
	word := matureWord()
	form := domain.StudyContextForm{Surface: "rief"}
	context := domain.ReviewContext{ProgressID: word.ID, Form: form}
	shown := domain.StudyEvidenceForms{word.StudyItem: {"reif": keepGoingNow}}
	reading := domain.KeepGoingReading{Shown: shown}

	t.Run("a form Study has shown is not Distinct", func(t *testing.T) {
		t.Parallel()
		_, ok := domain.StudyKeepGoingFormReason(word, domain.ReviewContext{Form: domain.StudyContextForm{Surface: "reif"}}, reading)
		require.False(t, ok)
	})

	t.Run("the reason names the form as the context shows it", func(t *testing.T) {
		t.Parallel()
		reason, ok := domain.StudyKeepGoingFormReason(word, context, reading)
		require.True(t, ok)
		require.Equal(t, "rief", reason.Surface)
		require.Zero(t, reason.Count, "a form no Started Book is about to need has no count")
		require.Empty(t, reason.BookID)
	})

	withUpcoming := domain.KeepGoingReading{
		Shown: shown,
		Signals: domain.StudyReadingSignals{
			UpcomingForms: map[domain.StudyItem]domain.StudyUpcomingFormSet{
				word.StudyItem: {
					form:              {"beta": 2, "alpha": 2, "gamma": 1},
					{Surface: "Rief"}: {"beta": 1, "alpha": 1},
				},
			},
		},
	}
	t.Run("the count is of the form, not the word, summed across its casing", func(t *testing.T) {
		t.Parallel()
		reason, ok := domain.StudyKeepGoingFormReason(word, context, withUpcoming)
		require.True(t, ok)
		require.Equal(t, 3, reason.Count)
	})

	t.Run("among the Books the lower Book ID wins a tie", func(t *testing.T) {
		t.Parallel()
		reason, _ := domain.StudyKeepGoingFormReason(word, context, withUpcoming)
		require.Equal(t, "alpha", reason.BookID)
	})

	t.Run("the Current reading keeps a tie against another Book", func(t *testing.T) {
		t.Parallel()
		current := withUpcoming
		current.Signals.CurrentBookID = "beta"
		reason, _ := domain.StudyKeepGoingFormReason(word, context, current)
		require.Equal(t, "beta", reason.BookID)
	})
}

// newWord is a ready new word in stream order, with ProgressID set for a word
// carried over from an earlier Study day.
func newWord(lemma string) domain.StudyBatchItem {
	return domain.StudyBatchItem{StudyItem: domain.WordItem("de", lemma, "NOUN", ""), MaterialID: lemma}
}

// introducedToday is a word introduced on the current Study day, not due now,
// so it counts against the allowance without being a repeat or an Early review.
func introducedToday(lemma string) domain.StudyProgress {
	return domain.StudyProgress{
		ID:           lemma,
		StudyItem:    domain.WordItem("de", lemma, "NOUN", ""),
		IntroducedAt: keepGoingNow,
		Memory:       domain.StudyMemory{State: domain.StudyStateNew, Due: keepGoingNow.AddDate(0, 0, 1)},
	}
}

// matureReview is a Mature word due on the next Study day: it counts in the
// forecast without being an Early-review candidate.
func matureReview(lemma string) domain.StudyProgress {
	word := earlyWord(lemma, 30, 1)
	word.Memory.ScheduledDays = domain.MatureDays
	return word
}

func TestNextStudyKeepGoingOffersANewWordOnlyUnderAcquiring(t *testing.T) {
	t.Parallel()
	cases := []struct {
		status    domain.StudyStatus
		wantNew   bool
		wantFound bool
	}{
		{domain.StudyStatusAcquiring, true, true},
		{domain.StudyStatusMaintaining, false, false},
		{domain.StudyStatusPaused, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.status.Label(), func(t *testing.T) {
			t.Parallel()
			choice, ok := keepGoingWithNewWords(t, nil, []domain.StudyBatchItem{newWord("neu")}, tc.status)
			assert.Equal(t, tc.wantFound, ok)
			assert.Equal(t, tc.wantNew, choice.NewWord != nil)
			if tc.wantNew {
				assert.Equal(t, "neu", choice.NewWord.CanonicalLemma)
			}
		})
	}
}

func TestNextStudyKeepGoingOffersANewWordOnlyBelowTheDailyAllowance(t *testing.T) {
	t.Parallel()
	below := make([]domain.StudyProgress, 0, domain.StudyNewWordAllowance(domain.StudyStatusAcquiring, 0)-1)
	for i := range domain.StudyNewWordAllowance(domain.StudyStatusAcquiring, 0) - 1 {
		below = append(below, introducedToday(fmt.Sprintf("heute-%d", i)))
	}
	choice, ok := keepGoingWithNewWords(t, below, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	require.NotNil(t, choice.NewWord)
	assert.Equal(t, "neu", choice.NewWord.CanonicalLemma, "one word below the allowance is still offered")

	atCap := slices.Clone(below)
	atCap = append(atCap, introducedToday("letztes"))
	_, ok = keepGoingWithNewWords(t, atCap, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
	assert.False(t, ok, "the day's allowance is reached")
}

func TestNextStudyKeepGoingAppliesTheBacklogBrakeToNewWords(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		reviews int
		room    bool
	}{
		{"below the first brake", 99, true},
		{"at the one-batch brake", 100, true},
		{"at the no-batch brake", 150, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			forecast := make([]domain.StudyProgress, 0, tc.reviews)
			for i := range tc.reviews {
				forecast = append(forecast, matureReview(fmt.Sprintf("faellig-%d", i)))
			}
			allowance := domain.StudyNewWordAllowance(domain.StudyStatusAcquiring, domain.StudyForecast(forecast, keepGoingNow))
			if tc.reviews == 100 {
				assert.Equal(t, 10, allowance)
			}
			// Fill every slot the brake leaves but one: the new word still fits.
			filled := append([]domain.StudyProgress{}, forecast...)
			for i := range max(allowance-1, 0) {
				filled = append(filled, introducedToday(fmt.Sprintf("heute-%d", i)))
			}
			choice, ok := keepGoingWithNewWords(t, filled, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
			if tc.room {
				require.True(t, ok)
				require.NotNil(t, choice.NewWord)
			} else {
				assert.False(t, ok, "the brake leaves no room for a new word")
			}
			if allowance > 0 {
				filled = append(filled, introducedToday("letztes"))
				_, ok = keepGoingWithNewWords(t, filled, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
				assert.False(t, ok, "the allowance is reached")
			}
		})
	}
}

func TestNextStudyKeepGoingTakesNewWordsInStreamOrderWithCarryOverFirst(t *testing.T) {
	t.Parallel()
	carried := newWord("uebertragen")
	carried.ProgressID = "carried"
	choice, ok := keepGoingWithNewWords(t, nil, []domain.StudyBatchItem{carried, newWord("zuerst")}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	require.NotNil(t, choice.NewWord)
	assert.Equal(t, carried, *choice.NewWord, "a carried-over word is taken first, as a batch would")
}

func TestNextStudyKeepGoingWeightsANewWordByItsReading(t *testing.T) {
	t.Parallel()
	early := newWord("zuerst")
	weighted := newWord("gelesen")
	reading := domain.KeepGoingReading{Signals: domain.StudyReadingSignals{
		LookupCounts: map[domain.StudyItem]int{weighted.StudyItem: 8},
	}}
	choice, ok := keepGoingChoice(t, nil, []domain.StudyBatchItem{early, weighted}, domain.StudyStatusAcquiring, nil, reading)
	require.True(t, ok)
	require.NotNil(t, choice.NewWord)
	assert.Equal(t, weighted, *choice.NewWord, "the word the learner keeps looking up is introduced first")
}

func TestNextStudyKeepGoingPrefersAnEarlyReviewThatOutscoresANewWord(t *testing.T) {
	t.Parallel()
	// At a stability of 5 reviewed five days ago the recall is 0.90, and a Got
	// it now gains about 0.05 memory per second, well above an unweighted new
	// word's 0.99 / 51.2.
	early := earlyWord("frueh", 5, 5)
	choice, ok := keepGoingWithNewWords(t, []domain.StudyProgress{early}, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Nil(t, choice.NewWord, "an Early review worth more of the learner's time comes first")
	assert.Equal(t, "frueh", choice.Progress.CanonicalLemma)
}
