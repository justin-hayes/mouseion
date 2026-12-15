package domain

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func productionPlanWord(lemma string, state StudyCardState, due, last time.Time, choice StudyProductionChoice, freq float64) StudyProductionPlanWord {
	w := planProgress(lemma, state, due, last)
	w.Memory.ScheduledDays = MatureDays
	return StudyProductionPlanWord{
		Progress:          w,
		Eligibility:       StudyProductionEligibility{FrequencyMass: freq, Choice: choice},
		HasUsableSentence: true,
	}
}

func productionRow(progressID string, state StudyCardState, due, last time.Time) ProductionProgress {
	return ProductionProgress{
		ID: "production-" + progressID, ProgressID: progressID,
		Memory: StudyMemory{State: state, Due: due, LastReview: last, Reps: 1},
	}
}

func inBandMass() float64 { return math.Pow(10, 4.0) }

func TestStudyProductionReviewDueBoundaries(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	priorDay := berlin(11, 24, 5, 0)

	cases := []struct {
		name         string
		production   ProductionProgress
		wantOK       bool
		wantDue      time.Time
	}{
		{"overdue review is due at its own due time", productionRow("p", StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0)), true, berlin(11, 23, 9, 0)},
		{"review due later within the day is admitted", productionRow("p", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 20, 9, 0)), true, berlin(11, 25, 20, 0)},
		{"review due at the next day start is not admitted", productionRow("p", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 4, 0)), false, time.Time{}},
		{"review answered this Study day is excluded", productionRow("p", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 25, 9, 0)), false, time.Time{}},
		{"review with no last review is admitted", productionRow("p", StudyStateReview, berlin(11, 24, 9, 0), time.Time{}), true, berlin(11, 24, 9, 0)},
		{"new production memory is excluded", productionRow("p", StudyStateNew, berlin(11, 24, 9, 0), time.Time{}), false, time.Time{}},
		{"prior-day relearning clamps to the day boundary", productionRow("p", StudyStateRelearning, berlin(11, 25, 14, 0), berlin(11, 25, 4, 0)), true, dayStart},
		{"prior-day learning clamps to the day boundary", productionRow("p", StudyStateLearning, berlin(11, 25, 14, 0), priorDay.Add(-time.Minute)), true, priorDay},
		{"prior-day relearning due earlier keeps its due time", productionRow("p", StudyStateRelearning, berlin(11, 24, 9, 0), berlin(11, 24, 20, 0)), true, berlin(11, 24, 9, 0)},
		{"same-day relearning repeat is excluded", productionRow("p", StudyStateRelearning, berlin(11, 25, 14, 0), berlin(11, 25, 6, 0)), false, time.Time{}},
		{"a word with no production row is excluded", ProductionProgress{}, false, time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			due, ok := StudyProductionReviewDue(tc.production, dayStart)
			assert.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				assert.True(t, tc.wantDue.Equal(due), "effective due %v, want %v", due, tc.wantDue)
			}
		})
	}
}

func TestPlanStudyDayProductionPlansDueReviewsInDueOrderAndSkipsUnusableOrPaused(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	overdue := productionPlanWord("overdue", StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
	overdue.Production = productionRow(overdue.Progress.ID, StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0))
	todayLater := productionPlanWord("today", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 20, 9, 0), "", inBandMass())
	todayLater.Production = productionRow(todayLater.Progress.ID, StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 20, 9, 0))
	tomorrow := productionPlanWord("tomorrow", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 4, 0), "", inBandMass())
	tomorrow.Production = productionRow(tomorrow.Progress.ID, StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 4, 0))
	noSentence := productionPlanWord("nosentence", StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 9, 0), "", inBandMass())
	noSentence.Production = productionRow(noSentence.Progress.ID, StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 9, 0))
	noSentence.HasUsableSentence = false
	excluded := productionPlanWord("excluded", StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 9, 0), StudyProductionExclude, inBandMass())
	excluded.Production = productionRow(excluded.Progress.ID, StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 9, 0))
	first := productionPlanWord("first", StudyStateReview, berlin(11, 20, 9, 0), berlin(11, 18, 9, 0), "", inBandMass())
	first.Progress.Memory.ScheduledDays = MatureDays
	words := []StudyProductionPlanWord{overdue, todayLater, tomorrow, noSentence, excluded, first}

	acquiring := PlanStudyDayProduction(words, dayStart, StudyStatusAcquiring)
	require.Len(t, acquiring.ProductionReviews, 2)
	assert.Equal(t, []string{"overdue", "today"}, []string{acquiring.ProductionReviews[0].Item.CanonicalLemma, acquiring.ProductionReviews[1].Item.CanonicalLemma})
	for _, item := range acquiring.ProductionReviews {
		assert.Equal(t, StudyDayPlanProductionReview, item.Kind)
	}
	require.Len(t, acquiring.FirstProductions, 1, "a word with no production progress is a first attempt")
	assert.Equal(t, "first", acquiring.FirstProductions[0].Item.CanonicalLemma)
	assert.Equal(t, StudyDayPlanFirstProduction, acquiring.FirstProductions[0].Kind)

	maintaining := PlanStudyDayProduction(words, dayStart, StudyStatusMaintaining)
	assert.Equal(t, acquiring, maintaining, "Maintaining plans Production cards too")

	paused := PlanStudyDayProduction(words, dayStart, StudyStatusPaused)
	assert.Empty(t, paused.ProductionReviews)
	assert.Empty(t, paused.FirstProductions)
}

func TestPlanStudyDayProductionOrdersFirstAttempts(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	makeFirst := func(lemma string, choice StudyProductionChoice, freq float64) StudyProductionPlanWord {
		w := productionPlanWord(lemma, StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), choice, freq)
		w.Progress.Memory.ScheduledDays = MatureDays
		return w
	}
	words := []StudyProductionPlanWord{
		makeFirst("zeta", "", inBandMass()*2),
		makeFirst("alpha", "", inBandMass()),
		makeFirst("beta", "", inBandMass()),
		makeFirst("included", StudyProductionInclude, 0),
		makeFirst("excluded", StudyProductionExclude, inBandMass()*10),
	}
	plan := PlanStudyDayProduction(words, dayStart, StudyStatusAcquiring)
	require.Len(t, plan.FirstProductions, 4)
	got := make([]string, len(plan.FirstProductions))
	for i, item := range plan.FirstProductions {
		got[i] = item.Item.CanonicalLemma
	}
	assert.Equal(t, []string{"included", "zeta", "alpha", "beta"}, got,
		"include choices first, then highest frequency, then the Study key")

	// A language without frequency data admits include-choice words only,
	// tied by the Study key.
	noData := []StudyProductionPlanWord{
		makeFirst("zeta", "", 0),
		makeFirst("beta", StudyProductionInclude, 0),
		makeFirst("alpha", StudyProductionInclude, 0),
	}
	plan = PlanStudyDayProduction(noData, dayStart, StudyStatusAcquiring)
	require.Len(t, plan.FirstProductions, 2)
	assert.Equal(t, []string{"alpha", "beta"}, []string{plan.FirstProductions[0].Item.CanonicalLemma, plan.FirstProductions[1].Item.CanonicalLemma})

	// The cap is five distinct first-production entries.
	many := make([]StudyProductionPlanWord, 0, 7)
	for _, lemma := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		many = append(many, makeFirst(lemma, "", inBandMass()))
	}
	plan = PlanStudyDayProduction(many, dayStart, StudyStatusAcquiring)
	require.Len(t, plan.FirstProductions, FirstProductionsPerDay)
	assert.Equal(t, 5, FirstProductionsPerDay)
}

func TestPlanStudyDayProductionOmitsFirstAttemptsWithoutUsableSentence(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	word := productionPlanWord("haus", StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
	word.Progress.Memory.ScheduledDays = MatureDays
	word.HasUsableSentence = false
	plan := PlanStudyDayProduction([]StudyProductionPlanWord{word}, dayStart, StudyStatusAcquiring)
	assert.Empty(t, plan.FirstProductions)
	assert.Empty(t, plan.ProductionReviews)
}

func TestSpreadStudyDayPlanItemsRoundRobinsKinds(t *testing.T) {
	t.Parallel()
	makeItem := func(kind StudyDayPlanItemKind, lemma string) StudyDayPlanItem {
		return StudyDayPlanItem{Kind: kind, Item: WordItem("de", lemma, "NOUN", "")}
	}
	newWords := []StudyDayPlanItem{makeItem(StudyDayPlanNewWord, "n0"), makeItem(StudyDayPlanNewWord, "n1")}
	productionReviews := []StudyDayPlanItem{makeItem(StudyDayPlanProductionReview, "p0")}
	firstProductions := []StudyDayPlanItem{makeItem(StudyDayPlanFirstProduction, "f0"), makeItem(StudyDayPlanFirstProduction, "f1")}
	spread := SpreadStudyDayPlanItems(nil, newWords, productionReviews, firstProductions)
	want := []string{"n0", "p0", "f0", "n1", "f1"}
	got := make([]string, len(spread))
	for i, item := range spread {
		got[i] = item.Item.CanonicalLemma
		assert.Equal(t, int64(i)<<32, item.Position, "initial positions are sparse")
	}
	assert.Equal(t, want, got, "new-word, production-review, first-production round-robin")
}

func TestSpreadStudyDayPlanItemsPlacesEntriesAfterReviewsByFormula(t *testing.T) {
	t.Parallel()
	makeItem := func(kind StudyDayPlanItemKind, lemma string) StudyDayPlanItem {
		return StudyDayPlanItem{Kind: kind, Item: WordItem("de", lemma, "NOUN", "")}
	}
	reviews := []StudyDayPlanItem{
		makeItem(StudyDayPlanReview, "r0"), makeItem(StudyDayPlanReview, "r1"), makeItem(StudyDayPlanReview, "r2"),
		makeItem(StudyDayPlanReview, "r3"), makeItem(StudyDayPlanReview, "r4"),
	}
	productionReviews := []StudyDayPlanItem{makeItem(StudyDayPlanProductionReview, "e0")}
	firstProductions := []StudyDayPlanItem{makeItem(StudyDayPlanFirstProduction, "e1")}
	spread := SpreadStudyDayPlanItems(reviews, nil, productionReviews, firstProductions)
	want := []string{"r0", "r1", "e0", "r2", "r3", "e1", "r4"}
	got := make([]string, len(spread))
	for i, item := range spread {
		got[i] = item.Item.CanonicalLemma
		assert.Equal(t, int64(i)<<32, item.Position, "initial positions are sparse")
	}
	assert.Equal(t, want, got, "ceil((j+1)*R/(K+1)) reviews precede entry j")

	// Coinciding gaps keep the combined order.
	spread = SpreadStudyDayPlanItems(reviews[:1], nil, nil, []StudyDayPlanItem{
		makeItem(StudyDayPlanFirstProduction, "f0"), makeItem(StudyDayPlanFirstProduction, "f1"),
	})
	got = got[:0]
	for _, item := range spread {
		got = append(got, item.Item.CanonicalLemma)
	}
	assert.Equal(t, []string{"r0", "f0", "f1"}, got)

	// No reviews emits the entries in order; no entries emits the reviews.
	entriesOnly := SpreadStudyDayPlanItems(nil, nil, productionReviews, firstProductions)
	assert.Equal(t, []string{"e0", "e1"}, []string{entriesOnly[0].Item.CanonicalLemma, entriesOnly[1].Item.CanonicalLemma})
	assert.Equal(t, int64(0), entriesOnly[0].Position)
	assert.Equal(t, int64(1)<<32, entriesOnly[1].Position)
	reviewsOnly := SpreadStudyDayPlanItems(reviews, nil, nil, nil)
	assert.Len(t, reviewsOnly, len(reviews))
	assert.Equal(t, "r0", reviewsOnly[0].Item.CanonicalLemma)
	assert.Equal(t, int64(0), reviewsOnly[0].Position)
	assert.Equal(t, int64(1)<<32, reviewsOnly[1].Position)
}

func TestNextStudyDayPlanItemKeepsRecognitionAndProductionEntriesApart(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	haus := planProgress("haus", StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0))
	haus.Memory.ScheduledDays = MatureDays
	buch := planProgress("buch", StudyStateReview, berlin(11, 24, 10, 0), berlin(11, 20, 9, 0))
	buch.Memory.ScheduledDays = MatureDays
	hausProductionItem := StudyDayPlanItem{Kind: StudyDayPlanProductionReview, Item: WordItem("de", "haus", "NOUN", "")}
	hausReviewItem := planItem("haus")
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		hausReviewItem, hausProductionItem, planItem("buch"),
	}}
	plan.Items[0].Position, plan.Items[1].Position, plan.Items[2].Position = 0, 1, 2
	plan.AnswerCount = 5

	first, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, first.Kind)
	assert.Equal(t, "haus", first.Item.CanonicalLemma)

	// Complete the recognition entry: the same word's Production entry is next,
	// not the later recognition review.
	plan.Items[0].CompletedAt = now
	second, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanProductionReview, second.Kind)
	assert.Equal(t, "haus", second.Item.CanonicalLemma)

	// A production entry answered Again returns after the gap, unless it is
	// the only card left.
	plan.Items[0].CompletedAt = time.Time{}
	after := 6
	plan.Items[1].ReturnsAfter = &after
	plan.AnswerCount = 5
	blocked, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, blocked.Kind, "another card is served while the gap stands")

	plan.Items[2].CompletedAt = now
	only, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, only.Kind, "the due recognition entry still comes first")
	plan.Items[0].CompletedAt = now
	only, ok = NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanProductionReview, only.Kind, "with no other card left the Again card returns at once")

	plan.AnswerCount = 6
	plan.Items[0].CompletedAt = time.Time{}
	returned, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanProductionReview, returned.Kind, "an eligible return comes before fresh entries")
	plan.Items[1].CompletedAt = now
	returned, ok = NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, returned.Kind, "then the fresh recognition entry is served")
}
