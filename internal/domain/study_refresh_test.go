package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFluencyContextNeedsRefresh(t *testing.T) {
	source := located(StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-1", CorpusID: "c1", SentenceOrdinal: 4, TokenOrdinal: 2})
	moved := located(StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-2", CorpusID: "c2", SentenceOrdinal: 7, TokenOrdinal: 1})
	tests := []struct {
		name     string
		evidence StudySentenceEvidence
		want     bool
	}{
		{
			"a context still in its own run is shown",
			StudySentenceEvidence{Source: source, Current: source, Sentence: "a", CurrentSentence: "a"},
			false,
		},
		{
			"the same token in the same sentence names the new analysis and is shown",
			StudySentenceEvidence{Source: source, Current: moved, Sentence: "a b", CurrentSentence: "a b"},
			false,
		},
		{
			"the same token in a changed sentence needs a refresh",
			StudySentenceEvidence{Source: source, Current: moved, Sentence: "a", CurrentSentence: "a b"},
			true,
		},
		{
			"whitespace around the sentence does not change it",
			StudySentenceEvidence{Source: source, Current: moved, Sentence: " a b ", CurrentSentence: "a b"},
			false,
		},
		{
			"a token the current analysis does not hold is left to the correction check",
			StudySentenceEvidence{Source: source, Sentence: "a"},
			false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, FluencyContextNeedsRefresh(test.evidence))
		})
	}
}

func TestStudyOccurrenceIdentifies(t *testing.T) {
	word := StudyItem{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}
	idiom := IdiomItem("de", "mit dem haus")
	tests := []struct {
		name                 string
		item                 StudyItem
		excluded             bool
		effectiveLemma, upos string
		want                 bool
	}{
		{"the token still resolves to the word", word, false, "haus", "NOUN", true},
		{"an excluded token no longer resolves", word, true, "haus", "NOUN", false},
		{"a corrected lemma no longer resolves", word, false, "hof", "NOUN", false},
		{"another part of speech no longer resolves", word, false, "haus", "VERB", false},
		{"an item without a part of speech accepts any", StudyItem{CanonicalLemma: "haus"}, false, "haus", "VERB", true},
		{"an excluded Idiom token no longer resolves", idiom, true, "mit", "APPR", false},
		{"an Idiom's token is a word of its headword", idiom, false, "mit", "APPR", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, StudyOccurrenceIdentifies(test.item, test.excluded, test.effectiveLemma, test.upos))
		})
	}
}

func TestReviewStudySentence(t *testing.T) {
	source := located(StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-1", CorpusID: "c1", SentenceOrdinal: 4, TokenOrdinal: 2})
	moved := located(StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-2", CorpusID: "c2", SentenceOrdinal: 7, TokenOrdinal: 1})
	otherToken := located(StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-2", CorpusID: "c2", SentenceOrdinal: 7, TokenOrdinal: 3})
	otherToken.StartOffset, otherToken.EndOffset = 60, 65
	tests := []struct {
		name     string
		evidence StudySentenceEvidence
		want     StudyOccurrenceRef
		action   StudyRefreshAction
	}{
		{
			"the occurrence is still in its own run",
			StudySentenceEvidence{Source: source, Current: source, Sentence: "a", CurrentSentence: "a"},
			StudyOccurrenceRef{}, StudyRefreshNone,
		},
		{
			"the same token in the same sentence names the new analysis",
			StudySentenceEvidence{Source: source, Current: moved, Sentence: "a b", CurrentSentence: "a b"},
			moved, StudyRefreshRelocate,
		},
		{
			"the same token in a changed sentence needs a refresh",
			StudySentenceEvidence{Source: source, Current: moved, Sentence: "a", CurrentSentence: "a b"},
			moved, StudyRefreshRefresh,
		},
		{
			"a relocation that left the old sentence stored needs a refresh",
			StudySentenceEvidence{Source: source, Current: source, Sentence: "a", CurrentSentence: "a b"},
			source, StudyRefreshRefresh,
		},
		{
			"whitespace around the sentence does not change it",
			StudySentenceEvidence{Source: source, Current: moved, Sentence: " a b ", CurrentSentence: "a b"},
			moved, StudyRefreshRelocate,
		},
		{
			"the current analysis does not hold the token",
			StudySentenceEvidence{Source: source, Sentence: "a"},
			StudyOccurrenceRef{}, StudyRefreshNone,
		},
		{
			"another token is not this occurrence",
			StudySentenceEvidence{Source: source, Current: otherToken, Sentence: "a", CurrentSentence: "b"},
			StudyOccurrenceRef{}, StudyRefreshNone,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, action := ReviewStudySentence(test.evidence)
			assert.Equal(t, test.action, action)
			assert.Equal(t, test.want, got)
		})
	}
}
