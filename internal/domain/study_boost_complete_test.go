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
	assert.True(t, statusOf("haus", func(s *BoostItemStatus) { s.Discarded = true }).Done())
	assert.False(t, statusOf("haus", func(s *BoostItemStatus) { s.Held = true }).Done(), "a held item waits; it is not done")
}

func TestBoostCountsADiscardedItemAsDoneUntilItIsRestored(t *testing.T) {
	boost := boostStatusOf(
		statusOf("a", func(s *BoostItemStatus) { s.Discarded = true }),
		statusOf("b", nil),
	)
	assert.Equal(t, 1, boost.Progress().Done)
	assert.Equal(t, []StudyItem{WordItem("de", "b", "NOUN", "")}, boost.Remaining())

	boost.Items[0].Discarded = false
	assert.Equal(t, 0, boost.Progress().Done)
	assert.Equal(t, []StudyItem{WordItem("de", "a", "NOUN", ""), WordItem("de", "b", "NOUN", "")}, boost.Remaining())

	boost.Items[0].Discarded, boost.Items[1].Discarded = true, true
	assert.True(t, boost.Complete())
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

func idiomStatusOf(headword string) BoostItemStatus {
	return BoostItemStatus{StudyItem: IdiomItem("de", headword)}
}

// An Idiom the stream can no longer offer because its language's switch is off
// counts as done; it is derived, so turning the switch on makes it remaining.
func TestBoostIdiomIsDoneWhileTheLanguagesIdiomSwitchIsOff(t *testing.T) {
	boost := BoostStatus{ID: "b", Language: "de", Items: []BoostItemStatus{statusOf("a", func(s *BoostItemStatus) { s.InStudy = true }), idiomStatusOf("auf dem Zug")}}
	off := func(string) bool { return false }
	on := func(string) bool { return true }

	assert.False(t, boost.Complete(), "with no switch given nothing changes")
	assert.True(t, boost.WithIdiomSwitch(off).Complete(), "the word is in study and the Idiom can no longer be offered")
	assert.False(t, boost.WithIdiomSwitch(on).Complete(), "switched on again, the Idiom is remaining")
	assert.Equal(t, BoostProgress{ID: "b", Language: "de", Done: 2, Total: 2}, boost.WithIdiomSwitch(off).Progress())
	assert.Equal(t, 1, boost.WithIdiomSwitch(on).Progress().Done)
	assert.False(t, boost.Items[1].Unoffered, "the input is not modified")
}

func TestBoostWordIsNotAffectedByTheIdiomSwitch(t *testing.T) {
	boost := BoostStatus{Language: "de", Items: []BoostItemStatus{statusOf("a", nil)}}
	assert.False(t, boost.WithIdiomSwitch(func(string) bool { return false }).Complete())
}
