package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func boostStatusOf(items ...BoostItemStatus) BoostStatus {
	return BoostStatus{ID: "boost", Items: items}
}

func statusOf(lemma string, mutate func(*BoostItemStatus)) BoostItemStatus {
	item := BoostItemStatus{StudyItem: WordItem("de", lemma, "NOUN", "")}
	if mutate != nil {
		mutate(&item)
	}
	return item
}

func TestBoostItemIsDoneWhenInStudyDroppedOrUnpreparable(t *testing.T) {
	assert.False(t, statusOf("haus", nil).Done())
	assert.True(t, statusOf("haus", func(s *BoostItemStatus) { s.InStudy = true }).Done())
	assert.True(t, statusOf("haus", func(s *BoostItemStatus) { s.Dropped = true }).Done())
	assert.True(t, statusOf("haus", func(s *BoostItemStatus) { s.Unpreparable = true }).Done())
	assert.False(t, statusOf("haus", func(s *BoostItemStatus) { s.Held = true }).Done(), "a held item waits; it is not done")
}

func TestBoostProgressCountsDoneItems(t *testing.T) {
	boost := boostStatusOf(
		statusOf("a", func(s *BoostItemStatus) { s.InStudy = true }),
		statusOf("b", func(s *BoostItemStatus) { s.Dropped = true }),
		statusOf("c", func(s *BoostItemStatus) { s.Unpreparable = true }),
		statusOf("d", nil),
		statusOf("e", func(s *BoostItemStatus) { s.Held = true }),
	)
	progress := boost.Progress()
	assert.Equal(t, 3, progress.Done)
	assert.Equal(t, 5, progress.Total)
	assert.Equal(t, "boost", progress.ID)
	assert.False(t, boost.Complete())
}

func TestBoostRemainingKeepsRankOrderAndLeavesOutDoneAndHeldItems(t *testing.T) {
	boost := boostStatusOf(
		statusOf("a", nil),
		statusOf("b", func(s *BoostItemStatus) { s.InStudy = true }),
		statusOf("c", func(s *BoostItemStatus) { s.Held = true }),
		statusOf("d", nil),
	)
	assert.Equal(t, []StudyItem{WordItem("de", "a", "NOUN", ""), WordItem("de", "d", "NOUN", "")}, boost.Remaining())
}

func TestBoostCompletesWhenEveryItemIsDone(t *testing.T) {
	boost := boostStatusOf(
		statusOf("a", func(s *BoostItemStatus) { s.InStudy = true }),
		statusOf("b", func(s *BoostItemStatus) { s.Dropped = true }),
		statusOf("c", func(s *BoostItemStatus) { s.Unpreparable = true }),
	)
	assert.True(t, boost.Complete())
	assert.Empty(t, boost.Remaining())
	assert.Equal(t, BoostProgress{ID: "boost", Done: 3, Total: 3}, boost.Progress())
}

func TestBoostOfHeldItemsIsNotCompleteButContributesNothingToTheStream(t *testing.T) {
	boost := boostStatusOf(statusOf("a", func(s *BoostItemStatus) { s.Held = true }))
	assert.False(t, boost.Complete())
	assert.Empty(t, RemainingBoostItems([]BoostStatus{boost}))
	assert.Len(t, ActiveBoostProgress([]BoostStatus{boost}), 1, "it stays listed while its items are held")
}

func TestActiveBoostsLeaveCompleteOnesOut(t *testing.T) {
	done := BoostStatus{ID: "done", Items: []BoostItemStatus{statusOf("a", func(s *BoostItemStatus) { s.InStudy = true })}}
	open := BoostStatus{ID: "open", Items: []BoostItemStatus{statusOf("a", func(s *BoostItemStatus) { s.InStudy = true }), statusOf("b", nil)}}
	boosts := []BoostStatus{done, open}

	active := ActiveBoostProgress(boosts)
	assert.Len(t, active, 1)
	assert.Equal(t, "open", active[0].ID)
	assert.Equal(t, [][]StudyItem{{WordItem("de", "b", "NOUN", "")}}, RemainingBoostItems(boosts))
}

func TestAnItemOnTwoBoostsCountsInBoth(t *testing.T) {
	item := statusOf("a", func(s *BoostItemStatus) { s.InStudy = true })
	first := boostStatusOf(item, statusOf("b", nil))
	second := boostStatusOf(item)
	assert.Equal(t, 1, first.Progress().Done)
	assert.Equal(t, 1, second.Progress().Done)
	assert.True(t, second.Complete())
}
