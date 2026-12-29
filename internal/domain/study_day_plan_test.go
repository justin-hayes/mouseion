package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func planProgress(lemma string, state StudyCardState, due, last time.Time) StudyProgress {
	p := reviewWord(lemma, state, due, last)
	p.Language = "de"
	return p
}

func planItem(lemma string) StudyDayPlanItem {
	return StudyDayPlanItem{Kind: StudyDayPlanReview, Item: WordItem("de", lemma, "NOUN", "")}
}

func TestPlanStudyDayReviewsAdmitsTheStudyDaysDueSetInDueOrder(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	older := planProgress("older", StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0))
	laterToday := planProgress("later", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 22, 9, 0))
	exactStart := planProgress("start", StudyStateReview, dayStart, berlin(11, 24, 9, 0))
	relearning := planProgress("repeat", StudyStateRelearning, dayStart, berlin(11, 25, 4, 55))
	tomorrow := planProgress("tomorrow", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 4, 0))
	answeredToday := planProgress("answered", StudyStateReview, berlin(11, 26, 4, 0), berlin(11, 25, 6, 0))
	newWord := planProgress("new", StudyStateNew, berlin(11, 25, 5, 0), time.Time{})
	learning := planProgress("learning", StudyStateLearning, berlin(11, 25, 5, 1), berlin(11, 25, 4, 55))
	held := planProgress("held", StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0))
	held.Held = true
	withdrawn := planProgress("withdrawn", StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0))
	withdrawn.Withdrawn = true
	reintroducing := planProgress("reintro", StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0))
	reintroducing.Reintroducing = true
	replaced := planProgress("replaced", StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0))
	replaced.ContextReportedAt = berlin(11, 25, 5, 30)

	items := PlanStudyDayReviews([]StudyProgress{
		tomorrow, laterToday, held, older, withdrawn, newWord, exactStart, reintroducing, learning, relearning, answeredToday, replaced,
	}, dayStart)

	require.Len(t, items, 5)
	lemmas := make([]string, len(items))
	for i, item := range items {
		lemmas[i] = item.Item.CanonicalLemma
		assert.Equal(t, StudyDayPlanReview, item.Kind)
		assert.Equal(t, int64(i), item.Position)
	}
	assert.Equal(t, []string{"older", "repeat", "start", "later", "learning"}, lemmas, "due time decides, then identity breaks the tie; a prior-day learning card is admitted at the boundary")
}

func TestPlanStudyDayReviewsBreaksDueTiesByIntroductionThenIdentity(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	due := berlin(11, 24, 9, 0)
	a := planProgress("zeta", StudyStateReview, due, berlin(11, 20, 9, 0))
	a.IntroducedAt = berlin(1, 2, 9, 0)
	b := planProgress("alpha", StudyStateReview, due, berlin(11, 20, 9, 0))
	b.IntroducedAt = berlin(1, 1, 9, 0)
	c := planProgress("beta", StudyStateReview, due, berlin(11, 20, 9, 0))
	c.IntroducedAt = berlin(1, 1, 9, 0)

	items := PlanStudyDayReviews([]StudyProgress{a, b, c}, dayStart)
	lemmas := make([]string, len(items))
	for i, item := range items {
		lemmas[i] = item.Item.CanonicalLemma
	}
	assert.Equal(t, []string{"alpha", "beta", "zeta"}, lemmas)
}

func TestNextStudyDayPlanItemServesOnlyPlanMembers(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	first := planProgress("first", StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0))
	second := planProgress("second", StudyStateReview, berlin(11, 24, 8, 0), berlin(11, 20, 9, 0))
	offPlan := planProgress("off-plan", StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0))
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{planItem("first"), planItem("second")}}

	item, ok := NextStudyDayPlanItem(plan, []StudyProgress{first, second, offPlan}, now)
	require.True(t, ok)
	assert.Equal(t, "second", item.Item.CanonicalLemma, "the most overdue plan review comes first")
	assert.Equal(t, "de", item.Item.Language)

	// A due off-plan review is never served.
	onlyOffPlan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{planItem("first")}}
	_, ok = NextStudyDayPlanItem(onlyOffPlan, []StudyProgress{offPlan}, now)
	assert.False(t, ok)
}

func TestNextStudyDayPlanItemSkipsUnanswerableAndCompletedEntries(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	due := berlin(11, 24, 9, 0)
	held := planProgress("held", StudyStateReview, due, berlin(11, 20, 9, 0))
	held.Held = true
	withdrawn := planProgress("withdrawn", StudyStateReview, due, berlin(11, 20, 9, 0))
	withdrawn.Withdrawn = true
	reintroducing := planProgress("reintro", StudyStateReview, due, berlin(11, 20, 9, 0))
	reintroducing.Reintroducing = true
	replaced := planProgress("replaced", StudyStateReview, due, berlin(11, 20, 9, 0))
	replaced.ContextReportedAt = berlin(11, 25, 8, 0)
	open := planProgress("open", StudyStateReview, due.Add(time.Hour), berlin(11, 20, 9, 0))

	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		planItem("held"), planItem("withdrawn"), planItem("reintro"), planItem("replaced"), planItem("open"),
	}}
	item, ok := NextStudyDayPlanItem(plan, []StudyProgress{held, withdrawn, reintroducing, replaced, open}, now)
	require.True(t, ok)
	assert.Equal(t, "open", item.Item.CanonicalLemma)

	completed := plan
	completed.Items = append([]StudyDayPlanItem(nil), plan.Items...)
	completed.Items[4].CompletedAt = now
	_, ok = NextStudyDayPlanItem(completed, []StudyProgress{held, withdrawn, reintroducing, replaced, open}, now)
	assert.False(t, ok)
}

func TestNextStudyDayPlanItemServesTheNextFreshEntry(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	repeated := planProgress("haus", StudyStateRelearning, berlin(11, 25, 9, 10), berlin(11, 25, 9, 0))
	other := planProgress("buch", StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 20, 9, 0))
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{planItem("haus"), planItem("buch")}}

	item, ok := NextStudyDayPlanItem(plan, []StudyProgress{repeated, other}, now)
	require.True(t, ok)
	assert.Equal(t, "haus", item.Item.CanonicalLemma, "a fresh waiting repeat is learned ahead when nothing is due")
}

func planPositionedItem(position int64, id, lemma string, returnsAfter *int) StudyDayPlanItem {
	return StudyDayPlanItem{
		ID: id, Position: position, Kind: StudyDayPlanReview,
		Item: WordItem("de", lemma, "NOUN", ""), ReturnsAfter: returnsAfter,
	}
}

func TestNextStudyDayPlanItemReturnsOnlyAfterFiveFurtherAnswers(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	due := berlin(11, 24, 9, 0)
	returning := planProgress("again", StudyStateRelearning, now.Add(10*time.Minute), now)
	progress := []StudyProgress{returning}
	plan := StudyDayPlan{
		Language: "de", AnswerCount: 1, // the answer that marked it Again
		Items: []StudyDayPlanItem{
			// One Again answer so far plus five further answers.
			planPositionedItem(0, "again", "again", new(6)),
		},
	}
	for i := 1; i <= 6; i++ {
		lemma := "fresh" + string(rune('a'+i-1))
		progress = append(progress, planProgress(lemma, StudyStateReview, due, berlin(11, 20, 9, 0)))
		plan.Items = append(plan.Items, planPositionedItem(int64(i), lemma, lemma, nil))
	}

	further := 0
	for range 5 {
		item, ok := NextStudyDayPlanItem(plan, progress, now)
		require.True(t, ok)
		assert.NotEqual(t, "again", item.Item.CanonicalLemma, "an answer before the fifth further answer does not return the Again card")
		for i := range plan.Items {
			if plan.Items[i].ID == item.ID {
				plan.Items[i].CompletedAt = now
			}
		}
		further++
		plan.AnswerCount = 1 + further
	}

	item, ok := NextStudyDayPlanItem(plan, progress, now)
	require.True(t, ok)
	assert.Equal(t, "again", item.Item.CanonicalLemma, "returns once five further answers reach its threshold, before the next fresh plan entry")
}

func TestNextStudyDayPlanItemReturnsAtOnceWhenNothingElseIsLeft(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	due := berlin(11, 24, 9, 0)
	returning := planProgress("again", StudyStateRelearning, now.Add(10*time.Minute), now)
	held := planProgress("held", StudyStateReview, due, berlin(11, 20, 9, 0))
	held.Held = true
	plan := StudyDayPlan{
		Language: "de", AnswerCount: 1,
		Items: []StudyDayPlanItem{
			planPositionedItem(0, "again", "again", new(6)),
			planPositionedItem(1, "held", "held", nil),
		},
	}

	item, ok := NextStudyDayPlanItem(plan, []StudyProgress{returning, held}, now)
	require.True(t, ok)
	assert.Equal(t, "again", item.Item.CanonicalLemma, "no other card can serve, so the pending return is taken at once")
}

func TestNextStudyDayPlanItemServesTwoPendingReturnsInOrder(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	first := planProgress("zeta", StudyStateRelearning, now.Add(10*time.Minute), now)
	second := planProgress("alpha", StudyStateRelearning, now.Add(10*time.Minute), now)
	plan := StudyDayPlan{
		Language: "de", AnswerCount: 5,
		Items: []StudyDayPlanItem{
			planPositionedItem(0, "zeta", "zeta", new(7)),
			planPositionedItem(1, "alpha", "alpha", new(8)),
		},
	}

	item, ok := NextStudyDayPlanItem(plan, []StudyProgress{first, second}, now)
	require.True(t, ok)
	assert.Equal(t, "zeta", item.Item.CanonicalLemma, "with nothing else left, the earliest pending return comes first")

	plan.AnswerCount = 8
	item, ok = NextStudyDayPlanItem(plan, []StudyProgress{first, second}, now)
	require.True(t, ok)
	assert.Equal(t, "zeta", item.Item.CanonicalLemma, "eligible returns come in threshold order, not identity order")

	plan.Items[0].CompletedAt = now
	item, ok = NextStudyDayPlanItem(plan, []StudyProgress{first, second}, now)
	require.True(t, ok)
	assert.Equal(t, "alpha", item.Item.CanonicalLemma)

	// Equal thresholds keep stable plan order, even against identity order.
	tied := StudyDayPlan{
		Language: "de", AnswerCount: 6,
		Items: []StudyDayPlanItem{
			planPositionedItem(0, "zwei", "zwei", new(6)),
			planPositionedItem(1, "eins", "eins", new(6)),
		},
	}
	zwei := planProgress("zwei", StudyStateRelearning, now.Add(10*time.Minute), now)
	eins := planProgress("eins", StudyStateRelearning, now.Add(10*time.Minute), now)
	item, ok = NextStudyDayPlanItem(tied, []StudyProgress{zwei, eins}, now)
	require.True(t, ok)
	assert.Equal(t, "zwei", item.Item.CanonicalLemma, "equal thresholds use plan position")
}

func TestStudyDayPlanRemainingAndFinished(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	plan := StudyDayPlan{Items: []StudyDayPlanItem{
		{Kind: StudyDayPlanReview},
		{Kind: StudyDayPlanReview, CompletedAt: now},
		{Kind: StudyDayPlanReview, CompletedAt: now},
		{Kind: StudyDayPlanReview, RemovedAt: now, RemovedReason: StudyDayPlanRemovedHeld},
	}}
	assert.Equal(t, 1, plan.Remaining(), "an Again leaves an entry incomplete and it is counted once")
	assert.False(t, plan.Finished())

	plan.Items[0].CompletedAt = now
	assert.True(t, plan.Finished())
	assert.Equal(t, 0, plan.Remaining())

	empty := StudyDayPlan{}
	assert.False(t, empty.Finished(), "a plan with no entry rows has never held an entry and is not finished")
}

func TestSameStudyDayUsesTheStudyDayBoundary(t *testing.T) {
	t.Parallel()
	beforeFive := berlin(11, 25, 4, 59)
	atFive := berlin(11, 25, 5, 0)
	evening := berlin(11, 25, 23, 0)
	previousEvening := berlin(11, 24, 23, 0)
	nextMorning := berlin(11, 26, 4, 59)
	nextDay := berlin(11, 26, 5, 0)

	assert.True(t, SameStudyDay(beforeFive, previousEvening), "04:59 and the evening before are the same Study day")
	assert.True(t, SameStudyDay(atFive, nextMorning), "04:59 the next calendar morning still belongs to the Study day before")
	assert.False(t, SameStudyDay(atFive, beforeFive), "05:00 starts the next Study day")
	assert.False(t, SameStudyDay(evening, nextDay))
	assert.False(t, SameStudyDay(previousEvening, evening), "the calendar date changes the Study day at 05:00, not midnight")
}

func TestNextStudyDayPlanItemCrossesTheStudyDay(t *testing.T) {
	t.Parallel()
	oldNow := berlin(11, 25, 4, 59)
	newNow := berlin(11, 25, 5, 0)
	progress := planProgress("haus", StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0))
	oldPlan := StudyDayPlan{Language: "de", StudyDay: "2026-11-24", Items: []StudyDayPlanItem{planItem("haus")}}
	newPlan := StudyDayPlan{Language: "de", StudyDay: "2026-11-25", Items: []StudyDayPlanItem{planItem("haus")}}

	item, ok := NextStudyDayPlanItem(oldPlan, []StudyProgress{progress}, oldNow)
	require.True(t, ok)
	assert.Equal(t, "haus", item.Item.CanonicalLemma)
	// The old plan's entry is history once the new day starts: the next card
	// comes from the new plan.
	_, ok = NextStudyDayPlanItem(oldPlan, []StudyProgress{progress}, newNow)
	assert.False(t, ok)
	item, ok = NextStudyDayPlanItem(newPlan, []StudyProgress{progress}, newNow)
	require.True(t, ok)
	assert.Equal(t, "haus", item.Item.CanonicalLemma)
}
