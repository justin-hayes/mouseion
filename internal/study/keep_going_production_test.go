package study

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionSentence is a Mature word's Study material: a translated sentence
// the Production card can blank, in a Book whose Read text is the whole Book so
// its zero offset is inside it.
func productionSentence() domain.StudyMaterial {
	return domain.StudyMaterial{
		ID: "material", State: domain.StudyMaterialReady,
		BookID: "book", SentenceOrdinal: 1, TokenOrdinal: 1,
		Sentence: "Das Haus steht am Ende der Strasse.", TargetWord: "Haus",
		Gloss: "a building", SentenceTranslation: "The house is at the end of the street.",
	}
}

// productionReadText is the whole of productionSentence's Book.
func productionReadText() []domain.StudyBookReadText {
	return []domain.StudyBookReadText{{BookID: "book", Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}}}}
}

// matureProductionWord is a Mature word with a production card's memory shape: a
// 30-day schedule seen five days ago, so an Early review of it is 0.90 recall.
func matureProductionWord(lemma string) domain.StudyProgress {
	word := earlyWord(lemma, 5, 5)
	word.Memory.ScheduledDays = domain.MatureDays
	return word
}

// productionCandidate is a word Keep going may serve a Production card for: a
// Mature word whose language frequency puts it in the Production band. A zero
// production is a first attempt.
func productionCandidate(lemma string, production domain.ProductionProgress) domain.StudyProductionCandidate {
	material := productionSentence()
	return domain.StudyProductionCandidate{
		Progress: matureProductionWord(lemma), Production: production,
		Eligibility: domain.StudyProductionEligibility{FrequencyMass: math.Pow(10, 4.0)},
		Sentences:   domain.StudyProductionSentences(material, domain.StudyMaterialPosition{BookID: "book"}, nil, productionReadText()),
	}
}

// productionReview is a word's Production progress on a day-scale schedule: a
// Review-state memory with the given stability, seen elapsed days ago.
func productionReview(progressID string, stability float64, elapsed int) domain.ProductionProgress {
	elapsedAt := time.Duration(elapsed) * 24 * time.Hour
	return domain.ProductionProgress{
		ID: "production-" + progressID, ProgressID: progressID,
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Stability: stability, Difficulty: 5, ScheduledDays: 1, Reps: 1,
			Due: keepGoingNow.Add(elapsedAt), LastReview: keepGoingNow.Add(-elapsedAt),
		},
	}
}

// productionRepeat is Production progress still repeating on the same day: a
// learning memory due now.
func productionRepeat() domain.ProductionProgress {
	return domain.ProductionProgress{
		ID: "production-haus", ProgressID: "haus",
		Memory: domain.StudyMemory{State: domain.StudyStateLearning, Due: keepGoingNow.Add(-time.Minute), LastReview: keepGoingNow.Add(-10 * time.Minute)},
	}
}

func TestNextStudyKeepGoingServesAProductionCardForAMatureWord(t *testing.T) {
	t.Parallel()
	candidate := productionCandidate("haus", domain.ProductionProgress{})

	choice, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{candidate}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production, "a first production attempt at an eligible Mature word is offered")
	assert.Empty(t, choice.Progress.ID)
	assert.Nil(t, choice.NewWord)
	assert.Equal(t, candidate.Progress.ID, choice.Production.Progress.ID)
	assert.Equal(t, candidate.Sentences[0], choice.Production.Sentences[0])
}

func TestNextStudyKeepGoingExcludesWordsThatMayNotProduce(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(*domain.StudyProgress)
	}{
		{"not Mature", func(p *domain.StudyProgress) { p.Memory.ScheduledDays = domain.MatureDays - 1 }},
		{"lapsed", func(p *domain.StudyProgress) { p.Memory.State = domain.StudyStateRelearning }},
		{"held", func(p *domain.StudyProgress) { p.Held = true }},
		// A discard holds the word.
		{"discarded", func(p *domain.StudyProgress) { p.Held = true }},
		{"withdrawn", func(p *domain.StudyProgress) { p.Withdrawn = true }},
		{"reintroducing", func(p *domain.StudyProgress) { p.Reintroducing = true }},
		{"an Idiom", func(p *domain.StudyProgress) { p.StudyItem = domain.IdiomItem("de", "auf jeden fall") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			candidate := productionCandidate("haus", domain.ProductionProgress{})
			tc.mutate(&candidate.Progress)
			_, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{candidate}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
			assert.False(t, ok, "the word gets no Production card")
		})
	}
}

func TestNextStudyKeepGoingSkipsAProductionSentenceWithoutTranslation(t *testing.T) {
	t.Parallel()
	candidate := productionCandidate("haus", domain.ProductionProgress{})
	candidate.Sentences = nil

	_, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{candidate}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	assert.False(t, ok, "a word with no usable sentence never cues a Production card")
}

func TestNextStudyKeepGoingExcludesAnExcludedCandidate(t *testing.T) {
	t.Parallel()
	candidate := productionCandidate("haus", domain.ProductionProgress{})
	candidate.Eligibility.Choice = domain.StudyProductionExclude
	_, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{candidate}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	assert.False(t, ok, "an excluded word gets no Production card even in the band")

	// A due production review of an excluded word is not served either.
	review := productionCandidate("haus", productionRepeat())
	review.Eligibility.Choice = domain.StudyProductionExclude
	_, ok = keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{review}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	assert.False(t, ok, "an excluded word's due production review is not served")
}

func TestNextStudyKeepGoingExcludesAWordOutsideTheProductionBand(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		eligibility domain.StudyProductionEligibility
	}{
		{"below the band", domain.StudyProductionEligibility{FrequencyMass: math.Pow(10, domain.ProductionBandLow) - 1}},
		{"at the high edge", domain.StudyProductionEligibility{FrequencyMass: math.Pow(10, domain.ProductionBandHigh)}},
		{"no frequency data", domain.StudyProductionEligibility{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			candidate := productionCandidate("haus", domain.ProductionProgress{})
			candidate.Eligibility = tc.eligibility
			_, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{candidate}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
			assert.False(t, ok, "the word gets no Production card")
		})
	}
}

func TestNextStudyKeepGoingExcludesAProductionReviewAboveTheRecallFloor(t *testing.T) {
	t.Parallel()
	// A 30-day production stability reviewed a day ago is recalled with 0.995
	// certainty, above KeepGoingRecallFloor.
	strong := productionCandidate("haus", productionReview("haus", 30, 1))
	_, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{strong}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	assert.False(t, ok, "a word the learner is almost sure to produce is never offered")

	// At a stability of 5 seen five days ago the recall is exactly 0.90.
	atFloor := productionCandidate("haus", productionReview("haus", 5, 5))
	choice, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{atFloor}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production)
	assert.Equal(t, atFloor.Production.ID, choice.Production.Production.ID)
}

func TestNextStudyKeepGoingServesAProductionRepeatFirst(t *testing.T) {
	t.Parallel()
	// A production repeat is served before any scored candidate.
	repeat := productionCandidate("haus", productionRepeat())
	other := productionCandidate("maus", domain.ProductionProgress{})

	choice, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{other, repeat}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production)
	assert.Equal(t, "haus", choice.Production.Progress.CanonicalLemma, "a due production repeat comes first")

	// A production repeat that is not due yet is not served first.
	notYet := productionCandidate("haus", productionRepeat())
	notYet.Production.Memory.Due = keepGoingNow.Add(time.Minute)
	choice, ok = keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{notYet, other}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production)
	assert.Equal(t, "maus", choice.Production.Progress.CanonicalLemma)
}

func TestNextStudyKeepGoingServesAProductionRepeatBeforeARecognitionRepeat(t *testing.T) {
	t.Parallel()
	production := productionCandidate("haus", productionRepeat())
	recognition := earlyWord("wiederholung", 5, 5)
	recognition.Memory.State = domain.StudyStateRelearning
	recognition.Memory.Due = keepGoingNow.Add(-time.Minute)
	recognition.Memory.LastReview = keepGoingNow.Add(-10 * time.Minute)

	choice, ok := keepGoingChoiceWithProduction(t, []domain.StudyProgress{recognition}, nil, []domain.StudyProductionCandidate{production}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production, "a production repeat is served before a recognition repeat")
	assert.Equal(t, production.Progress.ID, choice.Production.Progress.ID)
}

func TestNextStudyKeepGoingServesAPendingProductionRepeatWhenItWouldStop(t *testing.T) {
	t.Parallel()
	pending := productionCandidate("haus", productionRepeat())
	pending.Production.Memory.Due = keepGoingNow.Add(5 * time.Minute)

	choice, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{pending}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok, "a pending production repeat keeps Keep going from stopping")
	require.NotNil(t, choice.Production)
	assert.Equal(t, pending.Production.ID, choice.Production.Production.ID)

	// The soonest pending Production repeat wins; on equal due times the lower
	// Production ID, as productionRepeats orders them.
	later := pending
	later.Production.ID = "production-maus"
	later.Production.ProgressID = "maus"
	later.Progress = matureProductionWord("maus")
	sooner := pending
	sooner.Production = productionRepeat()
	sooner.Production.Memory.Due = keepGoingNow.Add(time.Minute)
	choice, ok = keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{later, sooner}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production)
	assert.Equal(t, "production-haus", choice.Production.Production.ID)

	tied := later
	tied.Production.Memory.Due = sooner.Production.Memory.Due
	choice, ok = keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{tied, sooner}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production)
	assert.Equal(t, "production-haus", choice.Production.Production.ID, "the lower Production ID wins a tie")
}

func TestNextStudyKeepGoingServesTheSoonestPendingRepeatOfEitherKind(t *testing.T) {
	t.Parallel()
	production := productionCandidate("haus", productionRepeat())
	recognition := pendingRepeat("wiederholung", 5*time.Minute)

	// The sooner pending production repeat is served.
	production.Production.Memory.Due = keepGoingNow.Add(2 * time.Minute)
	choice, ok := keepGoingChoiceWithProduction(t, []domain.StudyProgress{recognition}, nil, []domain.StudyProductionCandidate{production}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production)
	assert.Equal(t, production.Production.ID, choice.Production.Production.ID)

	// The sooner pending recognition repeat is served.
	sooner := pendingRepeat("frueher", time.Minute)
	choice, ok = keepGoingChoiceWithProduction(t, []domain.StudyProgress{sooner}, nil, []domain.StudyProductionCandidate{production}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	assert.Equal(t, "frueher", choice.Progress.CanonicalLemma)

	// On equal due times a Production repeat keeps the order the due-repeat
	// rule pins.
	equal := pendingRepeat("gleichzeitig", 2*time.Minute)
	choice, ok = keepGoingChoiceWithProduction(t, []domain.StudyProgress{equal}, nil, []domain.StudyProductionCandidate{production}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	require.NotNil(t, choice.Production, "a production repeat comes before a recognition one at the same due time")
}

func TestNextStudyKeepGoingScoresAFirstProductionAttemptBetweenAStopAndANewWord(t *testing.T) {
	t.Parallel()
	first := productionCandidate("haus", domain.ProductionProgress{})

	// The unweighted first attempt's score is KeepGoingFirstProductionGain over
	// its full cost: about 0.0123, above the stop score.
	assert.InDelta(t, domain.KeepGoingFirstProductionGain/domain.KeepGoingFirstProductionCost, 0.0123, 0.0001)
	_, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{first}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok, "an unweighted first attempt is above the stop score")

	// A new word scores about 0.0193 at equal weight, so it is served first.
	choice, ok := keepGoingChoiceWithProduction(t, nil, []domain.StudyBatchItem{newWord("neu")}, []domain.StudyProductionCandidate{first}, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{})
	require.True(t, ok)
	assert.NotNil(t, choice.NewWord, "an unweighted first attempt ranks below an unweighted new word")
	assert.Nil(t, choice.Production)
}

func TestNextStudyKeepGoingLiftsAProductionCandidateByItsReading(t *testing.T) {
	t.Parallel()
	plain := productionCandidate("haus", domain.ProductionProgress{})
	read := productionCandidate("gelesen", domain.ProductionProgress{})
	reading := domain.KeepGoingReading{Signals: domain.StudyReadingSignals{
		LookupCounts: map[domain.StudyItem]int{read.Progress.StudyItem: 8},
	}}

	choice, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{plain, read}, domain.StudyStatusAcquiring, nil, reading)
	require.True(t, ok)
	require.NotNil(t, choice.Production)
	assert.Equal(t, "gelesen", choice.Production.Progress.CanonicalLemma, "the word the learner keeps looking up comes first")
}

// keepGoingChoiceWithProductionProgress picks what Keep going serves with the
// Production progress rows Keep going reads too, which the day's first-attempt
// cap counts.
func keepGoingChoiceWithProductionProgress(t *testing.T, production []domain.StudyProductionCandidate, productionProgress []domain.ProductionProgress) (domain.StudyKeepGoingChoice, bool) {
	t.Helper()
	choice, ok, err := domain.NextStudyKeepGoing(nil, nil, production, productionProgress, domain.StudyStatusAcquiring, nil, domain.KeepGoingReading{}, keepGoingNow, NewScheduler(), NewScheduler())
	require.NoError(t, err)
	return choice, ok
}

// productionAttemptAt is Production progress created at the given time: a first
// production attempt made then. Its memory is a long review seen a day ago, so
// its own production review is above the recall floor and counts against the
// cap without being served.
func productionAttemptAt(progressID string, created time.Time) domain.ProductionProgress {
	attempt := productionReview(progressID, 30, 1)
	attempt.CreatedAt = created
	return attempt
}

// productionAttempts are n first production attempts created at the given time.
func productionAttempts(n int, created time.Time) []domain.ProductionProgress {
	rows := make([]domain.ProductionProgress, 0, n)
	for i := range n {
		rows = append(rows, productionAttemptAt(fmt.Sprintf("word%02d", i), created))
	}
	return rows
}

func TestNextStudyKeepGoingCapsFirstProductionAttemptsPerStudyDay(t *testing.T) {
	t.Parallel()
	first := productionCandidate("haus", domain.ProductionProgress{})
	day := domain.StudyDayStart(keepGoingNow)

	choice, ok := keepGoingChoiceWithProductionProgress(t, []domain.StudyProductionCandidate{first},
		productionAttempts(domain.KeepGoingFirstProductionsPerDay-1, day))
	require.True(t, ok)
	require.NotNil(t, choice.Production, "the day's last first attempt is offered")
	assert.Empty(t, choice.Production.Production.ID)

	_, ok = keepGoingChoiceWithProductionProgress(t, []domain.StudyProductionCandidate{first},
		productionAttempts(domain.KeepGoingFirstProductionsPerDay, day))
	assert.False(t, ok, "the day's eleventh first attempt is not offered")

	// The count starts again at 05:00: yesterday's attempts do not cap today.
	choice, ok = keepGoingChoiceWithProductionProgress(t, []domain.StudyProductionCandidate{first},
		productionAttempts(domain.KeepGoingFirstProductionsPerDay, day.Add(-time.Second)))
	require.True(t, ok)
	require.NotNil(t, choice.Production, "a first attempt is offered again on the next Study day")
}

func TestNextStudyKeepGoingStillOffersAProductionReviewAfterTheCap(t *testing.T) {
	t.Parallel()
	first := productionCandidate("haus", domain.ProductionProgress{})
	review := productionCandidate("maus", productionReview("maus", 5, 5))
	// The review's Production progress was created before this Study day, so it
	// does not count; the day's ten first attempts do.
	progress := append(productionAttempts(domain.KeepGoingFirstProductionsPerDay, domain.StudyDayStart(keepGoingNow)), review.Production)

	choice, ok := keepGoingChoiceWithProductionProgress(t, []domain.StudyProductionCandidate{first, review}, progress)
	require.True(t, ok)
	require.NotNil(t, choice.Production)
	assert.Equal(t, review.Production.ID, choice.Production.Production.ID, "Production reviews are not capped")
	assert.Equal(t, "maus", choice.Production.Progress.CanonicalLemma)
}

func TestNextStudyKeepGoingOffersProductionUnderAcquiringAndMaintaining(t *testing.T) {
	t.Parallel()
	candidate := productionCandidate("haus", domain.ProductionProgress{})
	for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining} {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			_, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{candidate}, status, nil, domain.KeepGoingReading{})
			assert.True(t, ok)
		})
	}

	_, ok := keepGoingChoiceWithProduction(t, nil, nil, []domain.StudyProductionCandidate{candidate}, domain.StudyStatusPaused, nil, domain.KeepGoingReading{})
	assert.False(t, ok, "a Paused language has no Keep going")
}
