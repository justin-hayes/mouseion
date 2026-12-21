package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStudyCoverageIndexClassifiesWordsByFullIdentity(t *testing.T) {
	mature := StudyProgress{StudyItem: WordItem("de", "Bank", "NOUN", "furniture"), Memory: StudyMemory{State: StudyStateReview, ScheduledDays: MatureDays}}
	learning := StudyProgress{StudyItem: WordItem("de", "Haus", "NOUN", ""), Memory: StudyMemory{State: StudyStateLearning}}
	withdrawn := StudyProgress{StudyItem: WordItem("de", "Dorf", "NOUN", ""), Withdrawn: true, Memory: StudyMemory{State: StudyStateReview, ScheduledDays: MatureDays}}
	idiom := StudyProgress{StudyItem: IdiomItem("de", "Katze"), Memory: StudyMemory{State: StudyStateReview, ScheduledDays: MatureDays}}
	index := NewStudyCoverageIndex([]StudyProgress{mature, learning, withdrawn, idiom})

	for _, tc := range []struct {
		name            string
		lemma           LemmaOccurrence
		inStudy, mature bool
	}{
		{"mature word", LemmaOccurrence{Language: "de", CanonicalLemma: "Bank", UPOS: "NOUN", LexicalDiscriminator: "furniture"}, true, true},
		{"other discriminator", LemmaOccurrence{Language: "de", CanonicalLemma: "Bank", UPOS: "NOUN", LexicalDiscriminator: "finance"}, false, false},
		{"learning word", LemmaOccurrence{Language: "de", CanonicalLemma: "Haus", UPOS: "NOUN"}, true, false},
		{"withdrawn word", LemmaOccurrence{Language: "de", CanonicalLemma: "Dorf", UPOS: "NOUN"}, false, false},
		{"idiom headword is not a word", LemmaOccurrence{Language: "de", CanonicalLemma: "Katze", UPOS: "NOUN"}, false, false},
		{"other language", LemmaOccurrence{Language: "it", CanonicalLemma: "Haus", UPOS: "NOUN"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inStudy, isMature := index.Classify(tc.lemma)
			assert.Equal(t, tc.inStudy, inStudy)
			assert.Equal(t, tc.mature, isMature)
		})
	}
}

func TestStudyCoverageIndexWithMarkedKnownTreatsWordsAsMature(t *testing.T) {
	marked := WordItem("de", "Haus", "NOUN", "")
	idiom := IdiomItem("de", "Bank")
	index := NewStudyCoverageIndex(nil).WithMarkedKnown([]StudyItem{marked, idiom})
	inStudy, mature := index.Classify(LemmaOccurrence{Language: "de", CanonicalLemma: "Haus", UPOS: "NOUN"})
	assert.True(t, inStudy)
	assert.True(t, mature)
	inStudy, mature = index.Classify(LemmaOccurrence{Language: "de", CanonicalLemma: "Bank", UPOS: "NOUN"})
	assert.False(t, inStudy, "an Idiom never changes word-token coverage")
	assert.False(t, mature)

	zero := StudyCoverageIndex{}.WithMarkedKnown([]StudyItem{marked})
	inStudy, mature = zero.Classify(LemmaOccurrence{Language: "de", CanonicalLemma: "Haus", UPOS: "NOUN"})
	assert.True(t, inStudy)
	assert.True(t, mature)
}
