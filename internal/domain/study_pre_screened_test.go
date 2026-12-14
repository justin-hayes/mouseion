package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStudyPreScreenedEnters(t *testing.T) {
	t.Parallel()
	word := WordItem("de", "haus", "NOUN", "")
	occurrence := StudyOccurrenceRef{
		BookID: "book", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 1, TokenOrdinal: 2,
	}
	tests := []struct {
		name string
		word StudyPreScreenedWord
		want bool
	}{
		{"a met Pre-screened word enters", StudyPreScreenedWord{StudyItem: word, Occurrences: []StudyOccurrenceRef{occurrence}}, true},
		{"a word never met in Read text stays pre-screened", StudyPreScreenedWord{StudyItem: word}, false},
		{"a looked-up word lapses", StudyPreScreenedWord{StudyItem: word, HasResolvedLookup: true, Occurrences: []StudyOccurrenceRef{occurrence}}, false},
		{"a word already in study is untouched", StudyPreScreenedWord{StudyItem: word, InStudy: true, Occurrences: []StudyOccurrenceRef{occurrence}}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, StudyPreScreenedEnters(test.word))
		})
	}
}

func TestStudyPreScreenedKeepsMaterialOnlyForAReadyReadSentence(t *testing.T) {
	t.Parallel()
	occurrence := StudyOccurrenceRef{
		BookID: "book", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 1, TokenOrdinal: 2,
	}
	other := StudyOccurrenceRef{
		BookID: "book", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 9, TokenOrdinal: 4,
	}
	ready := StudyMaterial{
		State: StudyMaterialReady, BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID,
		CorpusID: occurrence.CorpusID, SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
	}
	tests := []struct {
		name     string
		material StudyMaterial
		want     bool
	}{
		{"ready material from a read sentence serves", ready, true},
		{"ready material from an unread sentence is prepared again", func() StudyMaterial {
			material := ready
			material.SentenceOrdinal = other.SentenceOrdinal
			return material
		}(), false},
		{"pending material has no sentence to serve", StudyMaterial{State: StudyMaterialPending}, false},
		{"unpreparable material has no sentence to serve", StudyMaterial{State: StudyMaterialUnpreparable}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, StudyPreScreenedKeepsMaterial(test.material, []StudyOccurrenceRef{occurrence}))
		})
	}
}
