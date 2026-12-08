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

// keepGoing picks what Keep going serves with the real FSRS scheduler.
func keepGoing(t *testing.T, progress []domain.StudyProgress, status domain.StudyStatus) (domain.StudyProgress, bool) {
	t.Helper()
	choice, ok := keepGoingChoice(t, progress, nil, status)
	return choice.Progress, ok
}

// keepGoingChoice picks what Keep going serves with the real FSRS scheduler and
// the given new-word candidates.
func keepGoingChoice(t *testing.T, progress []domain.StudyProgress, newWords []domain.StudyBatchItem, status domain.StudyStatus) (domain.StudyKeepGoingChoice, bool) {
	t.Helper()
	choice, ok, err := domain.NextStudyKeepGoing(progress, newWords, status, keepGoingNow, NewScheduler(), NewScheduler())
	require.NoError(t, err)
	return choice, ok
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
			choice, ok := keepGoingChoice(t, nil, []domain.StudyBatchItem{newWord("neu")}, tc.status)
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
	choice, ok := keepGoingChoice(t, below, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	require.NotNil(t, choice.NewWord)
	assert.Equal(t, "neu", choice.NewWord.CanonicalLemma, "one word below the allowance is still offered")

	atCap := slices.Clone(below)
	atCap = append(atCap, introducedToday("letztes"))
	_, ok = keepGoingChoice(t, atCap, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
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
			choice, ok := keepGoingChoice(t, filled, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
			if tc.room {
				require.True(t, ok)
				require.NotNil(t, choice.NewWord)
			} else {
				assert.False(t, ok, "the brake leaves no room for a new word")
			}
			if allowance > 0 {
				filled = append(filled, introducedToday("letztes"))
				_, ok = keepGoingChoice(t, filled, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
				assert.False(t, ok, "the allowance is reached")
			}
		})
	}
}

func TestNextStudyKeepGoingTakesNewWordsInStreamOrderWithCarryOverFirst(t *testing.T) {
	t.Parallel()
	carried := newWord("uebertragen")
	carried.ProgressID = "carried"
	choice, ok := keepGoingChoice(t, nil, []domain.StudyBatchItem{carried, newWord("zuerst")}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	require.NotNil(t, choice.NewWord)
	assert.Equal(t, carried, *choice.NewWord, "a carried-over word is taken first, as a batch would")
}

func TestNextStudyKeepGoingPrefersAnEarlyReviewThatOutscoresANewWord(t *testing.T) {
	t.Parallel()
	// At a stability of 5 reviewed five days ago the recall is 0.90, and a Got
	// it now gains about 0.05 memory per second, well above an unweighted new
	// word's 0.99 / 51.2.
	early := earlyWord("frueh", 5, 5)
	choice, ok := keepGoingChoice(t, []domain.StudyProgress{early}, []domain.StudyBatchItem{newWord("neu")}, domain.StudyStatusAcquiring)
	require.True(t, ok)
	assert.Nil(t, choice.NewWord, "an Early review worth more of the learner's time comes first")
	assert.Equal(t, "frueh", choice.Progress.CanonicalLemma)
}
