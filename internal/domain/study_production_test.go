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
