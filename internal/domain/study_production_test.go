package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// productionEligibleWord is a word on a Mature schedule.
func productionEligibleWord() StudyProgress {
	return StudyProgress{
		ID: "word", StudyItem: WordItem("de", "haus", "NOUN", ""),
		Memory: StudyMemory{State: StudyStateReview, Stability: 5, Due: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC), ScheduledDays: MatureDays},
	}
}

// productionEligibleMaterial is a translated Study material sentence.
func productionEligibleMaterial() StudyMaterial {
	return StudyMaterial{ID: "material", Sentence: "Das Haus steht hier.", TargetWord: "Haus", SentenceTranslation: "The house stands here."}
}

func TestStudyProductionEligibleNeedsAMatureEligibleWord(t *testing.T) {
	t.Parallel()
	material := productionEligibleMaterial()
	assert.True(t, StudyProductionEligible(productionEligibleWord(), material, StudyMaterialPosition{}, nil))

	cases := []struct {
		name   string
		mutate func(*StudyProgress)
	}{
		{"not Mature", func(p *StudyProgress) { p.Memory.ScheduledDays = MatureDays - 1 }},
		{"lapsed", func(p *StudyProgress) { p.Memory.State = StudyStateRelearning }},
		{"held", func(p *StudyProgress) { p.Held = true }},
		{"withdrawn", func(p *StudyProgress) { p.Withdrawn = true }},
		{"reintroducing", func(p *StudyProgress) { p.Reintroducing = true }},
		{"an Idiom", func(p *StudyProgress) { p.StudyItem = IdiomItem("de", "auf jeden fall") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			word := productionEligibleWord()
			tc.mutate(&word)
			assert.False(t, StudyProductionEligible(word, material, StudyMaterialPosition{}, nil))
		})
	}
}

// firstProductionAt is Production progress created at the given time: a first
// production attempt made then.
func firstProductionAt(created time.Time) ProductionProgress {
	return ProductionProgress{ID: "production", CreatedAt: created}
}

func TestStudyKeepGoingFirstProductionsAllowedCountsTheStudyDaysAttempts(t *testing.T) {
	t.Parallel()
	now := berlin(11, 26, 9, 0)
	start, boundary := StudyDayStart(now), NextStudyDayStart(now)
	firstAttempts := func(n int, created time.Time) []ProductionProgress {
		rows := make([]ProductionProgress, 0, n)
		for range n {
			rows = append(rows, firstProductionAt(created))
		}
		return rows
	}

	assert.True(t, StudyKeepGoingFirstProductionsAllowed(nil, now), "a day with no first attempt allows one")
	assert.True(t, StudyKeepGoingFirstProductionsAllowed(firstAttempts(KeepGoingFirstProductionsPerDay-1, now), now),
		"the day's last first attempt is offered")
	assert.False(t, StudyKeepGoingFirstProductionsAllowed(firstAttempts(KeepGoingFirstProductionsPerDay, now), now),
		"the day's eleventh first attempt is not offered")
	assert.True(t, StudyKeepGoingFirstProductionsAllowed(firstAttempts(KeepGoingFirstProductionsPerDay, start.Add(-time.Second)), now),
		"an attempt before 05:00 belongs to the day before")
	assert.True(t, StudyKeepGoingFirstProductionsAllowed(firstAttempts(KeepGoingFirstProductionsPerDay, boundary), now),
		"an attempt at the boundary belongs to the next day")
}

// Both daylight-saving changes move the clock by an hour, so the Study day is
// 23 or 25 hours long, and the count follows the boundary at 05:00 local.
func TestStudyKeepGoingFirstProductionsAllowedUsesTheStudyDayBoundaryAcrossDaylightSavingChanges(t *testing.T) {
	cases := []struct {
		name string
		late time.Time
	}{
		{"spring forward", berlin(3, 28, 22, 0)},
		{"autumn back", berlin(10, 24, 22, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := StudyDayStart(tc.late)
			boundary := NextStudyDayStart(tc.late)
			rows := []ProductionProgress{
				firstProductionAt(start),
				firstProductionAt(tc.late),
				firstProductionAt(boundary.Add(-3 * time.Hour)),
				firstProductionAt(boundary.Add(-time.Second)),
				firstProductionAt(start.Add(-time.Second)),
				firstProductionAt(boundary),
			}
			assert.Equal(t, 4, StudyFirstProductionCount(rows, tc.late), "the day is as long as the clock change makes it")
			assert.Zero(t, StudyFirstProductionCount(rows[1:4], boundary), "the day before's attempts are not in the new day")
			assert.Equal(t, 1, StudyFirstProductionCount(rows, boundary), "only the attempt at the boundary is in the new day")
		})
	}
}

func TestStudyProductionEligibleNeedsATranslatedSentenceInReadText(t *testing.T) {
	t.Parallel()
	word := productionEligibleWord()
	position := StudyMaterialPosition{BookID: "book", BookStartOffset: 40}
	read := []StudyBookReadText{{BookID: "book", Ranges: []StudyReadRange{{Start: 0, End: 100}}}}

	t.Run("a translation in Read text is usable", func(t *testing.T) {
		t.Parallel()
		assert.True(t, StudyProductionEligible(word, productionEligibleMaterial(), position, read))
	})
	t.Run("a sentence with no translation is never usable", func(t *testing.T) {
		t.Parallel()
		material := productionEligibleMaterial()
		material.SentenceTranslation = " "
		assert.False(t, StudyProductionEligible(word, material, position, read))
	})
	t.Run("a sentence outside Read text is not usable", func(t *testing.T) {
		t.Parallel()
		outside := StudyMaterialPosition{BookID: "book", BookStartOffset: 240}
		assert.False(t, StudyProductionEligible(word, productionEligibleMaterial(), outside, read))
	})
	t.Run("an unknown position cannot be shown outside Read text", func(t *testing.T) {
		t.Parallel()
		assert.True(t, StudyProductionEligible(word, productionEligibleMaterial(), StudyMaterialPosition{}, nil))
	})
}
