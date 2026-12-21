package domain

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func recomputeNewWord(lemma string, position int64) StudyDayPlanItem {
	return StudyDayPlanItem{ID: lemma, Position: position, Kind: StudyDayPlanNewWord, Item: WordItem("de", lemma, "NOUN", "")}
}

func TestRespreadStudyDayPlanItemsKeepsFixedEntriesAndSpreadsTheRest(t *testing.T) {
	t.Parallel()
	shownAt := berlin(11, 25, 9, 0)
	items := []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")},
		recomputeNewWord("n1", 1<<32),
		{ID: "r2", Position: 2 << 32, Kind: StudyDayPlanReview, Item: WordItem("de", "r2", "NOUN", "")},
		recomputeNewWord("n2", 3<<32),
		{ID: "p1", Position: 4 << 32, Kind: StudyDayPlanProductionReview, Item: WordItem("de", "p1", "NOUN", "")},
		{ID: "r3", Position: 5 << 32, Kind: StudyDayPlanReview, Item: WordItem("de", "r3", "NOUN", "")},
		recomputeNewWord("n3", 6<<32),
		{ID: "n4", Position: 7 << 32, Kind: StudyDayPlanNewWord, Item: WordItem("de", "n4", "NOUN", ""), RemovedAt: shownAt, RemovedReason: StudyDayPlanRemovedSetting},
		{ID: "r4", Position: 8 << 32, Kind: StudyDayPlanReview, Item: WordItem("de", "r4", "NOUN", "")},
	}
	items[1].ShownAt = shownAt
	respread, err := RespreadStudyDayPlanItems(items)
	require.NoError(t, err)
	byID := map[string]StudyDayPlanItem{}
	for _, item := range respread {
		byID[item.ID] = item
	}
	assert.Equal(t, int64(0), byID["r1"].Position)
	assert.Equal(t, int64(2)<<32, byID["r2"].Position)
	assert.Equal(t, int64(5)<<32, byID["r3"].Position)
	assert.Equal(t, int64(8)<<32, byID["r4"].Position, "reviews keep their positions")
	assert.Equal(t, int64(1)<<32, byID["n1"].Position, "a shown entry keeps its position")
	assert.Equal(t, int64(7)<<32, byID["n4"].Position, "a tombstone keeps its position")
	assert.Greater(t, byID["n2"].Position, byID["n1"].Position)
	assert.Less(t, byID["n2"].Position, byID["r2"].Position, "n2 spreads before the next review")
	assert.Greater(t, byID["p1"].Position, byID["r2"].Position)
	assert.Less(t, byID["p1"].Position, byID["r3"].Position)
	assert.Greater(t, byID["n3"].Position, byID["n4"].Position)
	assert.Less(t, byID["n3"].Position, byID["r4"].Position)
	positions := map[int64]bool{}
	for _, item := range respread {
		assert.False(t, positions[item.Position], "positions stay unique")
		positions[item.Position] = true
	}
	assert.Less(t, byID["n2"].Position, byID["n3"].Position, "new-word order is kept")
}

func TestRespreadStudyDayPlanItemsOverflowsDenseGapsAndAppends(t *testing.T) {
	t.Parallel()
	items := []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")},
		{ID: "r2", Position: 1, Kind: StudyDayPlanReview, Item: WordItem("de", "r2", "NOUN", "")},
		{ID: "r3", Position: 2, Kind: StudyDayPlanReview, Item: WordItem("de", "r3", "NOUN", "")},
		recomputeNewWord("n1", 3),
		recomputeNewWord("n2", 4),
	}
	respread, err := RespreadStudyDayPlanItems(items)
	require.NoError(t, err)
	byID := map[string]StudyDayPlanItem{}
	for _, item := range respread {
		byID[item.ID] = item
	}
	assert.Equal(t, int64(0), byID["r1"].Position)
	assert.Equal(t, int64(1), byID["r2"].Position)
	assert.Equal(t, int64(2), byID["r3"].Position, "dense anchors are never renumbered")
	assert.Greater(t, byID["n1"].Position, int64(2), "an exhausted dense gap appends after the last anchor")
	assert.Greater(t, byID["n2"].Position, byID["n1"].Position)
}

func TestRespreadStudyDayPlanItemsRefusesDuplicateIdentity(t *testing.T) {
	t.Parallel()
	items := []StudyDayPlanItem{
		recomputeNewWord("haus", 0),
		{ID: "other", Position: 1, Kind: StudyDayPlanNewWord, Item: WordItem("de", "haus", "NOUN", "")},
	}
	_, err := RespreadStudyDayPlanItems(items)
	assert.ErrorIs(t, err, ErrDuplicateStudyDayPlanIdentity)
}

func TestRecomputeStudyDayPlanForSettingRestoresAndAddsUpToSetting(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	items := []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")},
		recomputeNewWord("n1", 1<<32),
		{ID: "r2", Position: 2 << 32, Kind: StudyDayPlanReview, Item: WordItem("de", "r2", "NOUN", "")},
		recomputeNewWord("n2", 3<<32),
		{ID: "n3", Position: 4 << 32, Kind: StudyDayPlanNewWord, Item: WordItem("de", "n3", "NOUN", ""), CompletedAt: now},
		{ID: "n4", Position: 5 << 32, Kind: StudyDayPlanNewWord, Item: WordItem("de", "n4", "NOUN", ""), RemovedAt: now, RemovedReason: StudyDayPlanRemovedSetting},
		{ID: "p1", Position: 6 << 32, Kind: StudyDayPlanProductionReview, Item: WordItem("de", "p1", "NOUN", "")},
	}
	items[1].ShownAt = now
	plan := StudyDayPlan{Language: "de", Items: items}
	candidates := []StudyItem{
		WordItem("de", "n1", "NOUN", ""), WordItem("de", "n2", "NOUN", ""),
		WordItem("de", "n4", "NOUN", ""), WordItem("de", "n5", "NOUN", ""),
		WordItem("de", "n6", "NOUN", ""),
	}
	updated, err := RecomputeStudyDayPlanForSetting(plan, candidates, 4, 5, StudyStatusAcquiring, now)
	require.NoError(t, err)
	byID := map[string]StudyDayPlanItem{}
	for _, item := range updated.Items {
		byID[item.ID] = item
	}
	assert.Equal(t, int64(0), byID["r1"].Position)
	assert.Equal(t, int64(2)<<32, byID["r2"].Position, "reviews never move")
	assert.Equal(t, int64(1)<<32, byID["n1"].Position, "a shown entry never moves")
	assert.True(t, byID["n4"].Active(), "a setting tombstone is restored in place")
	assert.Equal(t, int64(5)<<32, byID["n4"].Position)
	assert.True(t, byID["p1"].Active(), "the Production entry stays active")
	activeNew := 0
	var added []string
	for _, item := range updated.Items {
		if item.Kind == StudyDayPlanNewWord && item.RemovedAt.IsZero() {
			activeNew++
			if item.ID == "" {
				added = append(added, item.Item.CanonicalLemma)
			}
		}
	}
	assert.Equal(t, 5, activeNew, "active, shown and completed entries count towards the setting")
	assert.Equal(t, []string{"n5"}, added, "existing and restored identities are not duplicated and only needed candidates are added")
}

func TestRecomputeStudyDayPlanForSettingLowersFromTheEndAndLeavesShownEntries(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	shownAt := now.Add(time.Minute)
	items := []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")},
		recomputeNewWord("n1", 1<<32),
		recomputeNewWord("n2", 2<<32),
		recomputeNewWord("n3", 3<<32),
		recomputeNewWord("n4", 4<<32),
		{ID: "p1", Position: 5 << 32, Kind: StudyDayPlanProductionReview, Item: WordItem("de", "p1", "NOUN", "")},
	}
	items[3].ShownAt = shownAt // n3 shown
	items[4].CompletedAt = now // n4 completed
	plan := StudyDayPlan{Language: "de", Items: items}
	updated, err := RecomputeStudyDayPlanForSetting(plan, nil, 4, 0, StudyStatusAcquiring, now)
	require.NoError(t, err)
	byID := map[string]StudyDayPlanItem{}
	for _, item := range updated.Items {
		byID[item.ID] = item
	}
	assert.Equal(t, 2, countSettingNewWords(updated.Items), "shown and completed entries already exceed the setting")
	assert.Equal(t, StudyDayPlanRemovedSetting, byID["n2"].RemovedReason, "the end unshown entry is removed first")
	assert.Equal(t, StudyDayPlanRemovedSetting, byID["n1"].RemovedReason)
	assert.Equal(t, int64(2)<<32, byID["n2"].Position, "removal keeps its position")
	assert.Equal(t, int64(0), byID["r1"].Position)
	assert.True(t, byID["n3"].Active(), "a shown entry stays active")
	assert.True(t, byID["n4"].CompletedAt.Equal(now), "a completed entry stays completed")
	assert.True(t, byID["p1"].Active(), "Production stays active")
}

func TestStudyProductionForecastCountsEligibleDueProductionReviews(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 21, 0)
	tomorrowStart := NextStudyDayStart(now)
	recognition := reviewWord("due", StudyStateReview, tomorrowStart.Add(time.Hour), berlin(11, 20, 9, 0))
	recognition.Language = "de"
	overdueRecognition := reviewWord("overdue", StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0))
	overdueRecognition.Language = "de"
	matureWord := func(lemma string) StudyProgress {
		p := reviewWord(lemma, StudyStateReview, berlin(12, 25, 9, 0), berlin(11, 20, 9, 0))
		p.Language = "de"
		p.Memory.ScheduledDays = MatureDays
		return p
	}
	productionReview := func(progressID string, state StudyCardState, due, last time.Time) ProductionProgress {
		return ProductionProgress{
			ID: "prod-" + progressID, ProgressID: progressID,
			Memory: StudyMemory{State: state, Due: due, LastReview: last, Reps: 1},
		}
	}
	dueWord := matureWord("dueword")
	overdueWord := matureWord("overdueword")
	dayAfterWord := matureWord("dayafter")
	excludedWord := matureWord("excluded")
	firstAttempt := matureWord("first")
	notMatureWord := reviewWord("notmature", StudyStateReview, berlin(12, 25, 9, 0), berlin(11, 20, 9, 0))
	notMatureWord.Language = "de"
	notMatureWord.Memory.ScheduledDays = 1
	withdrawnWord := matureWord("withdrawn")
	withdrawnWord.Withdrawn = true
	heldWord := matureWord("held")
	heldWord.Held = true
	learningWord := matureWord("learning")
	production := []ProductionProgress{
		productionReview(dueWord.ID, StudyStateReview, tomorrowStart.Add(time.Hour), berlin(11, 20, 9, 0)),
		productionReview(overdueWord.ID, StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0)),
		productionReview(dayAfterWord.ID, StudyStateReview, NextStudyDayStart(tomorrowStart), berlin(11, 20, 9, 0)),
		productionReview(excludedWord.ID, StudyStateReview, tomorrowStart.Add(time.Hour), berlin(11, 20, 9, 0)),
		productionReview(notMatureWord.ID, StudyStateReview, tomorrowStart.Add(time.Hour), berlin(11, 20, 9, 0)),
		productionReview(withdrawnWord.ID, StudyStateReview, tomorrowStart.Add(time.Hour), berlin(11, 20, 9, 0)),
		productionReview(heldWord.ID, StudyStateReview, tomorrowStart.Add(time.Hour), berlin(11, 20, 9, 0)),
		productionReview(learningWord.ID, StudyStateLearning, tomorrowStart.Add(time.Hour), berlin(11, 25, 4, 0)),
	}
	progress := []StudyProgress{
		dueWord, overdueWord, dayAfterWord, excludedWord, firstAttempt, notMatureWord,
		withdrawnWord, heldWord, learningWord, recognition, overdueRecognition,
	}
	choices := map[StudyItem]StudyProductionChoice{
		dueWord.StudyItem:       StudyProductionInclude,
		overdueWord.StudyItem:   StudyProductionInclude,
		dayAfterWord.StudyItem:  StudyProductionInclude,
		excludedWord.StudyItem:  StudyProductionExclude,
		firstAttempt.StudyItem:  StudyProductionInclude,
		notMatureWord.StudyItem: StudyProductionInclude,
		withdrawnWord.StudyItem: StudyProductionInclude,
		heldWord.StudyItem:      StudyProductionInclude,
		learningWord.StudyItem:  StudyProductionInclude,
	}
	assert.Equal(t, 3, StudyProductionForecast(progress, production, choices, nil, nil, StudyStatusAcquiring, now),
		"due, overdue and prior-day learning Production reviews count; day-after, excluded, not-Mature, withdrawn, held and first-attempt rows do not")
	assert.Equal(t, 3, StudyProductionForecast(progress, production, choices, nil, nil, StudyStatusMaintaining, now),
		"Maintaining forecasts Production reviews")
	assert.Equal(t, 0, StudyProductionForecast(progress, production, choices, nil, nil, StudyStatusPaused, now))
	assert.Equal(t, 5, StudyTomorrowReviewForecast(progress, production, choices, nil, nil, StudyStatusAcquiring, now),
		"two recognition reviews plus three Production reviews")
	assert.Equal(t, 2, StudyTomorrowReviewForecast(progress, production, choices, nil, nil, StudyStatusPaused, now),
		"Paused forecasts recognition reviews only")
}

func TestStudyProductionForecastIncludesARecognitionOnlyHeldWord(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 21, 0)
	tomorrowStart := NextStudyDayStart(now)
	marked := reviewWord("marked", StudyStateReview, tomorrowStart.Add(time.Hour), berlin(11, 20, 9, 0))
	marked.Language = "de"
	marked.Memory.ScheduledDays = MatureDays
	marked.Held = true
	marked.RecognitionOnlyHold = true
	blocked := reviewWord("blocked", StudyStateReview, tomorrowStart.Add(time.Hour), berlin(11, 20, 9, 0))
	blocked.Language = "de"
	blocked.Memory.ScheduledDays = MatureDays
	blocked.Held = true
	production := []ProductionProgress{
		{ID: "prod-marked", ProgressID: marked.ID, Memory: StudyMemory{State: StudyStateReview, Due: tomorrowStart.Add(time.Hour), LastReview: berlin(11, 20, 9, 0), Reps: 1}},
		{ID: "prod-blocked", ProgressID: blocked.ID, Memory: StudyMemory{State: StudyStateReview, Due: tomorrowStart.Add(time.Hour), LastReview: berlin(11, 20, 9, 0), Reps: 1}},
	}
	choices := map[StudyItem]StudyProductionChoice{marked.StudyItem: StudyProductionInclude, blocked.StudyItem: StudyProductionInclude}
	progress := []StudyProgress{marked, blocked}
	assert.Equal(t, 0, StudyForecast(progress, now), "recognition omits a held word, mark or not")
	assert.Equal(t, 1, StudyProductionForecast(progress, production, choices, nil, nil, StudyStatusAcquiring, now),
		"only the uncomplicated Marked known hold keeps its due Production review")
	assert.Equal(t, 1, StudyTomorrowReviewForecast(progress, production, choices, nil, nil, StudyStatusAcquiring, now))
}

func TestStudyProductionForecastUsesTheFrequencyBandAndDSTBoundary(t *testing.T) {
	t.Parallel()
	// Europe/Berlin starts daylight saving on 29 March 2026; the next Study day
	// begins 29 March 05:00 CEST and ends 30 March 05:00 CEST.
	now := berlin(3, 28, 21, 0)
	tomorrowStart := NextStudyDayStart(now)
	table := StudyFrequencyTable{"haus": 4.2}
	word := reviewWord("haus", StudyStateReview, berlin(4, 25, 9, 0), berlin(3, 20, 9, 0))
	word.Language = "de"
	word.Memory.ScheduledDays = MatureDays
	makeProduction := func(id string, due time.Time) ProductionProgress {
		return ProductionProgress{
			ID: id, ProgressID: word.ID,
			Memory: StudyMemory{State: StudyStateReview, Due: due, LastReview: berlin(3, 20, 9, 0), Reps: 1},
		}
	}
	choices := map[StudyItem]StudyProductionChoice{}
	assert.Equal(t, 1, StudyProductionForecast([]StudyProgress{word}, []ProductionProgress{makeProduction("p", tomorrowStart.Add(time.Hour))}, choices, nil, table, StudyStatusAcquiring, now), "an in-band word with no choice is eligible")
	assert.Equal(t, 1, StudyProductionForecast([]StudyProgress{word}, []ProductionProgress{makeProduction("p", berlin(3, 30, 4, 59))}, choices, nil, table, StudyStatusAcquiring, now), "due at 04:59 belongs to the next Study day")
	assert.Equal(t, 0, StudyProductionForecast([]StudyProgress{word}, []ProductionProgress{makeProduction("p", berlin(3, 30, 5, 0))}, choices, nil, table, StudyStatusAcquiring, now), "due at 05:00 belongs to the day after")
	noTableChoices := map[StudyItem]StudyProductionChoice{word.StudyItem: StudyProductionInclude}
	assert.Equal(t, 1, StudyProductionForecast([]StudyProgress{word}, []ProductionProgress{makeProduction("p", tomorrowStart.Add(time.Hour))}, noTableChoices, nil, nil, StudyStatusAcquiring, now), "an include choice needs no frequency data")
}

func TestRecomputeStudyDayPlanForSettingDoesNotReplaceAnOtherwiseRemovedNewWord(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	items := []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")},
		recomputeNewWord("n1", 1<<32),
		recomputeNewWord("n2", 2<<32),
		recomputeNewWord("n3", 3<<32),
		{ID: "n4", Position: 4 << 32, Kind: StudyDayPlanNewWord, Item: WordItem("de", "n4", "NOUN", ""), RemovedAt: now, RemovedReason: StudyDayPlanRemovedDiscarded},
		{ID: "n5", Position: 5 << 32, Kind: StudyDayPlanNewWord, Item: WordItem("de", "n5", "NOUN", ""), CompletedAt: now},
	}
	plan := StudyDayPlan{Language: "de", Items: items}
	candidates := []StudyItem{
		WordItem("de", "n6", "NOUN", ""), WordItem("de", "n7", "NOUN", ""),
		WordItem("de", "n8", "NOUN", ""), WordItem("de", "n9", "NOUN", ""),
		WordItem("de", "n10", "NOUN", ""),
	}
	same, err := RecomputeStudyDayPlanForSetting(plan, candidates, 5, 5, StudyStatusAcquiring, now)
	require.NoError(t, err)
	assert.Equal(t, plan, same, "a Discarded new word still occupies its setting slot and is not replaced")

	raised, err := RecomputeStudyDayPlanForSetting(plan, candidates, 5, 10, StudyStatusAcquiring, now)
	require.NoError(t, err)
	assert.Len(t, planNewWordItemsForTest(raised), 10, "raising to ten adds five entries, never a replacement for the discarded one")
	discarded := raised.Items[0]
	for _, item := range raised.Items {
		if item.ID == "n4" {
			discarded = item
		}
	}
	assert.Equal(t, StudyDayPlanRemovedDiscarded, discarded.RemovedReason)
	assert.Equal(t, int64(4)<<32, discarded.Position, "the removed entry stays history in its place")
}

// A word marked known does not count against New words a day when the setting
// changes, so lowering keeps that many active words besides it; saving the
// same setting never replaces it, and raising fills every slot around it
// (ADR 0206 §4).
func TestRecomputeStudyDayPlanForSettingDoesNotCountAMarkedKnownNewWord(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	items := []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")},
	}
	candidates := make([]StudyItem, 0, 15)
	for i := 1; i <= 15; i++ {
		lemma := "n" + strconv.Itoa(i)
		if i <= 10 {
			item := recomputeNewWord(lemma, int64(i)<<32)
			if i == 10 {
				item.RemovedAt, item.RemovedReason = now, StudyDayPlanRemovedMarkedKnown
			}
			items = append(items, item)
		}
		candidates = append(candidates, WordItem("de", lemma, "NOUN", ""))
	}
	plan := StudyDayPlan{Language: "de", Items: items}

	lowered, err := RecomputeStudyDayPlanForSetting(plan, candidates, 10, 5, StudyStatusAcquiring, now)
	require.NoError(t, err)
	active := 0
	markedKnown := 0
	for _, item := range planNewWordItemsForTest(lowered) {
		if item.Active() {
			active++
		}
		if item.RemovedReason == StudyDayPlanRemovedMarkedKnown {
			markedKnown++
		}
	}
	assert.Equal(t, 5, active, "five active new words remain besides the marked-out one")
	assert.Equal(t, 1, markedKnown, "the marked-out entry stays a tombstone")
	assert.Equal(t, 5, countSettingNewWords(lowered.Items))

	same, err := RecomputeStudyDayPlanForSetting(lowered, candidates, 5, 5, StudyStatusAcquiring, now)
	require.NoError(t, err)
	assert.Equal(t, lowered, same, "saving the same setting never replaces the marked-known word")

	raised, err := RecomputeStudyDayPlanForSetting(lowered, candidates, 5, 10, StudyStatusAcquiring, now)
	require.NoError(t, err)
	activeAfterRaise := 0
	identities := map[StudyItem]bool{}
	for _, item := range planNewWordItemsForTest(raised) {
		if item.Active() {
			activeAfterRaise++
		}
		assert.False(t, identities[item.Item], "raising creates no duplicate identity")
		identities[item.Item] = true
		if item.Item.CanonicalLemma == "n10" {
			assert.Equal(t, StudyDayPlanRemovedMarkedKnown, item.RemovedReason, "the marked-out word is never restored")
		}
	}
	assert.Equal(t, 10, activeAfterRaise, "raising fills every slot it names around the marked-out word")
}

func TestRecomputeStudyDayPlanForSettingRaisesAfterAStatusCycleAndLowerSetting(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	items := []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")},
	}
	candidates := make([]StudyItem, 0, 10)
	for i := 1; i <= 10; i++ {
		lemma := "n" + string(rune('0'+i))
		if i == 10 {
			lemma = "n10"
		}
		items = append(items, recomputeNewWord(lemma, int64(i)<<32))
		candidates = append(candidates, WordItem("de", lemma, "NOUN", ""))
	}
	plan := StudyDayPlan{Language: "de", Items: items}

	// Start at 10, switch to Maintaining, lower to 5, resume Acquiring, then
	// raise to 10 again: the five status tombstones free their slots, so the
	// raise adds them back rather than doing nothing.
	maintaining, err := RecomputeStudyDayPlanForStatus(plan, StudyStatusAcquiring, StudyStatusMaintaining, 10, nil, nil, now)
	require.NoError(t, err)
	for _, item := range planNewWordItemsForTest(maintaining) {
		require.Equal(t, StudyDayPlanRemovedStatus, item.RemovedReason)
	}
	lowered, err := RecomputeStudyDayPlanForSetting(maintaining, nil, 10, 5, StudyStatusMaintaining, now)
	require.NoError(t, err)
	assert.Equal(t, maintaining, lowered, "a setting change under Maintaining amends nothing")
	acquiring, err := RecomputeStudyDayPlanForStatus(lowered, StudyStatusMaintaining, StudyStatusAcquiring, 5, candidates, nil, now)
	require.NoError(t, err)
	assert.Equal(t, 5, countSettingNewWords(acquiring.Items))
	activeAfterResume := 0
	for _, item := range planNewWordItemsForTest(acquiring) {
		if item.Active() {
			activeAfterResume++
		}
	}
	assert.Equal(t, 5, activeAfterResume, "resuming restores only the lowered setting's five")

	raised, err := RecomputeStudyDayPlanForSetting(acquiring, candidates, 5, 10, StudyStatusAcquiring, now)
	require.NoError(t, err)
	activeAfterRaise := 0
	for _, item := range planNewWordItemsForTest(raised) {
		if item.Active() {
			activeAfterRaise++
		}
	}
	assert.Equal(t, 10, activeAfterRaise, "raising to ten refills the five status-tombstoned slots")
	assert.Equal(t, 10, countSettingNewWords(raised.Items))
	assert.Len(t, planNewWordItemsForTest(raised), 10, "no duplicate new-word entries appear")
}

func TestRecomputeStudyDayPlanForSettingLeavesLegacySettingTombstonesOnSameOrLowerSave(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	var items []StudyDayPlanItem
	items = append(items, StudyDayPlanItem{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")})
	var candidates []StudyItem
	for i := 1; i <= 5; i++ {
		lemma := "n" + string(rune('0'+i))
		items = append(items, StudyDayPlanItem{
			ID: lemma, Position: int64(i) << 32, Kind: StudyDayPlanNewWord,
			Item: WordItem("de", lemma, "NOUN", ""), RemovedAt: now, RemovedReason: StudyDayPlanRemovedSetting,
		})
		candidates = append(candidates, WordItem("de", lemma, "NOUN", ""))
	}
	for i := 6; i <= 10; i++ {
		lemma := "n" + string(rune('0'+i))
		if i == 10 {
			lemma = "n10"
		}
		candidates = append(candidates, WordItem("de", lemma, "NOUN", ""))
	}
	plan := StudyDayPlan{Language: "de", Items: items}

	same, err := RecomputeStudyDayPlanForSetting(plan, candidates, 10, 10, StudyStatusAcquiring, now)
	require.NoError(t, err)
	assert.Equal(t, plan, same, "saving the same setting leaves legacy setting tombstones removed")

	lowered, err := RecomputeStudyDayPlanForSetting(plan, candidates, 10, 5, StudyStatusAcquiring, now)
	require.NoError(t, err)
	assert.Equal(t, plan, lowered, "lowering to the tombstones' count leaves them removed")
}

func TestRecomputeStudyDayPlanForSettingRaisesAndRestoresLegacySettingTombstones(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	items := []StudyDayPlanItem{
		{ID: "r1", Position: 0, Kind: StudyDayPlanReview, Item: WordItem("de", "r1", "NOUN", "")},
	}
	for i := 1; i <= 5; i++ {
		lemma := "n" + string(rune('0'+i))
		items = append(items, StudyDayPlanItem{
			ID: lemma, Position: int64(i) << 32, Kind: StudyDayPlanNewWord,
			Item: WordItem("de", lemma, "NOUN", ""), RemovedAt: now, RemovedReason: StudyDayPlanRemovedSetting,
		})
	}
	var candidates []StudyItem
	for i := 1; i <= 20; i++ {
		lemma := "n" + strconv.Itoa(i)
		candidates = append(candidates, WordItem("de", lemma, "NOUN", ""))
	}
	plan := StudyDayPlan{Language: "de", Items: items}
	updated, err := RecomputeStudyDayPlanForSetting(plan, candidates, 10, 20, StudyStatusAcquiring, now)
	require.NoError(t, err)
	byID := map[string]StudyDayPlanItem{}
	for _, item := range updated.Items {
		byID[item.ID] = item
	}
	for i := 1; i <= 5; i++ {
		lemma := "n" + string(rune('0'+i))
		assert.True(t, byID[lemma].Active(), "raising restores legacy setting tombstone %s in its row", lemma)
	}
	assert.Equal(t, 20, updated.PlannedNewWords(), "raising fills the setting from restored tombstones and new candidates")
	assert.Len(t, planNewWordItemsForTest(updated), 20, "no duplicate new-word identity is created")
	assert.Equal(t, int64(1)<<32, byID["n1"].Position, "a restored tombstone keeps its place")
}

func planNewWordItemsForTest(plan StudyDayPlan) []StudyDayPlanItem {
	var items []StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == StudyDayPlanNewWord {
			items = append(items, item)
		}
	}
	return items
}
