package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func overviewOrderLanguage(language, name string, cardsLeft int, lastStudied time.Time) StudyOverviewLanguage {
	return StudyOverviewLanguage{
		Language: language, Name: name, Served: true, Status: StudyStatusAcquiring,
		CardsLeft: cardsLeft, LastStudied: lastStudied,
	}
}

func overviewOrder(languages ...StudyOverviewLanguage) []string {
	var codes []string
	for _, l := range OrderStudyOverview(languages) {
		codes = append(codes, l.Language)
	}
	return codes
}

func TestOrderStudyOverview(t *testing.T) {
	t.Parallel()
	t1 := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t1.Add(2 * time.Hour)

	t.Run("cards left today come before languages with none", func(t *testing.T) {
		t.Parallel()
		withCards := overviewOrderLanguage("fr", "French", 1, time.Time{})
		withoutCards := overviewOrderLanguage("de", "German", 0, t3)
		assert.Equal(t, []string{"fr", "de"}, overviewOrder(withoutCards, withCards),
			"cards left beats a more recent review")
	})
	t.Run("most recently studied first, never studied last", func(t *testing.T) {
		t.Parallel()
		older := overviewOrderLanguage("de", "German", 1, t2)
		newer := overviewOrderLanguage("it", "Italian", 1, t3)
		never := overviewOrderLanguage("fr", "French", 1, time.Time{})
		assert.Equal(t, []string{"it", "de", "fr"}, overviewOrder(newer, never, older))
	})
	t.Run("ties break by case-folded name then language code", func(t *testing.T) {
		t.Parallel()
		german := overviewOrderLanguage("de", "german", 1, t2)
		greek := overviewOrderLanguage("el", "Greek", 1, t2)
		otherGreek := overviewOrderLanguage("zz", "Γειά", 1, t2)
		otherGreek.Name = "greek"
		assert.Equal(t, []string{"de", "el", "zz"}, overviewOrder(otherGreek, greek, german))
	})
	t.Run("Paused follows every non-Paused language whatever its cards or reviews", func(t *testing.T) {
		t.Parallel()
		activeDone := overviewOrderLanguage("de", "German", 0, time.Time{})
		pausedCards := overviewOrderLanguage("it", "Italian", 2, t3)
		pausedCards.Status = StudyStatusPaused
		assert.Equal(t, []string{"de", "it"}, overviewOrder(pausedCards, activeDone))
	})
	t.Run("the Paused group is ordered by cards, then recent, then name", func(t *testing.T) {
		t.Parallel()
		paused := func(language, name string, cards int, last time.Time) StudyOverviewLanguage {
			l := overviewOrderLanguage(language, name, cards, last)
			l.Status = StudyStatusPaused
			return l
		}
		noCardsRecent := paused("de", "German", 0, t3)
		withCardsOld := paused("it", "Italian", 1, t1)
		withCardsNew := paused("fr", "French", 1, t2)
		withCardsTie := paused("el", "Greek", 1, t2)
		assert.Equal(t, []string{"fr", "el", "it", "de"},
			overviewOrder(noCardsRecent, withCardsOld, withCardsTie, withCardsNew))
	})
	t.Run("unserved languages come last by name, ignoring cards and reviews", func(t *testing.T) {
		t.Parallel()
		unservedRecent := overviewOrderLanguage("zz", "Zed", 2, t3)
		unservedRecent.Served = false
		unservedOld := overviewOrderLanguage("aa", "Alpha", 0, time.Time{})
		unservedOld.Served = false
		unservedNoCards := overviewOrderLanguage("mm", "Middle", 0, time.Time{})
		unservedNoCards.Served = false
		activeDone := overviewOrderLanguage("de", "German", 0, time.Time{})
		assert.Equal(t, []string{"de", "aa", "mm", "zz"},
			overviewOrder(unservedRecent, activeDone, unservedNoCards, unservedOld))
	})
	t.Run("does not change its input", func(t *testing.T) {
		t.Parallel()
		input := []StudyOverviewLanguage{
			overviewOrderLanguage("b", "B", 0, time.Time{}),
			overviewOrderLanguage("a", "A", 1, time.Time{}),
		}
		OrderStudyOverview(input)
		assert.Equal(t, "b", input[0].Language)
	})
}
