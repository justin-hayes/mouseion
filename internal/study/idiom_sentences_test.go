package study

import (
	"context"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sentenceStoreStub is an idiomSentenceStore with fixed answers; failing names
// the call that returns errReviewStore.
type sentenceStoreStub struct {
	refs      []persistence.StudyIdiomSentenceRef
	sentences []persistence.StudyIdiomSentence
	failing   string
}

func (s sentenceStoreStub) ListStudyIdiomSentenceRefs(context.Context, string, string, string, []string) ([]persistence.StudyIdiomSentenceRef, error) {
	if s.failing == "refs" {
		return nil, errReviewStore
	}
	return s.refs, nil
}

func (s sentenceStoreStub) LoadStudyIdiomSentences(context.Context, string, []persistence.StudyIdiomSentenceRef) ([]persistence.StudyIdiomSentence, error) {
	if s.failing == "load" {
		return nil, errReviewStore
	}
	return s.sentences, nil
}

func TestIdiomChoicesReportAStoreOrIndexFailure(t *testing.T) {
	entry := mitDemHaus()
	reader := func(index idiom.Index) *idiomReader {
		return switchOn(index).reader("de")
	}
	refs := []persistence.StudyIdiomSentenceRef{{BookID: "b", SentenceOrdinal: 1}}
	sentence := idiomTestSentence(1, "Emma", "haus", nounNominativeMorphology())

	t.Run("sentence references that cannot be read", func(t *testing.T) {
		_, _, err := idiomChoicesOf(t.Context(), sentenceStoreStub{failing: "refs"}, "owner", reader(&fakeIdiomIndex{}), entry, nil, nil, "")
		require.ErrorIs(t, err, errReviewStore)
	})
	t.Run("sentences that cannot be loaded", func(t *testing.T) {
		_, _, err := idiomChoicesOf(t.Context(), sentenceStoreStub{refs: refs, failing: "load"}, "owner", reader(&fakeIdiomIndex{}), entry, nil, nil, "")
		require.ErrorIs(t, err, errReviewStore)
	})
	t.Run("an index that cannot be read", func(t *testing.T) {
		_, _, err := idiomChoicesOf(t.Context(), sentenceStoreStub{refs: refs, sentences: []persistence.StudyIdiomSentence{sentence}}, "owner", reader(&fakeIdiomIndex{err: errReviewStore}), entry, nil, nil, "")
		require.ErrorIs(t, err, errReviewStore)
	})
	t.Run("an entry the index cannot be asked for", func(t *testing.T) {
		_, _, err := reader(&fakeIdiomIndex{err: errReviewStore}).entry(t.Context(), "mit dem haus")
		require.ErrorIs(t, err, errReviewStore)
	})
}

func TestMatchedFormsSkipATokenTheSentenceDoesNotHave(t *testing.T) {
	tokens := []analyzer.Token{{Surface: "mit"}, {Surface: "dem"}, {Surface: "haus"}}

	forms, kept := matchedForms(tokens, []int{-1, 0, 2, 9})

	assert.Equal(t, []string{"mit", "haus"}, forms)
	assert.Equal(t, []int{0, 2}, kept)
}

func TestBetterIdiomChoiceOrdersByQualityThenPosition(t *testing.T) {
	choice := func(gdex float64, score int, offset, ordinal int64) idiomChoice {
		return idiomChoice{quality: sentencequality.SentenceQuality{GDEXScore: gdex, Score: score}, offset: offset, sentenceRef: domain.StudyOccurrenceRef{SentenceOrdinal: ordinal}}
	}
	cases := []struct {
		name string
		a, b idiomChoice
	}{
		{"a higher GDEX score first", choice(2, 1, 9, 9), choice(1, 5, 0, 0)},
		{"a higher quality score next", choice(1, 5, 9, 9), choice(1, 3, 0, 0)},
		{"an earlier offset next", choice(1, 3, 1, 9), choice(1, 3, 2, 0)},
		{"an earlier sentence last", choice(1, 3, 1, 1), choice(1, 3, 1, 2)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.True(t, betterIdiomChoice(c.a, c.b))
			require.False(t, betterIdiomChoice(c.b, c.a))
		})
	}
}

// idiomTestSentence is a candidate sentence of "mit dem haus" whose subject
// is name (four letters) and whose "haus" has the surface and morphology given.
func idiomTestSentence(ordinal int64, name, surface string, morphology map[string]string) persistence.StudyIdiomSentence {
	seeded := testutil.GatePassingSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
	seeded.Text = strings.Replace(seeded.Text, "Anna", name, 1)
	seeded.Tokens[0].Surface, seeded.Tokens[0].RawLemma, seeded.Tokens[0].CanonicalLemma = name, name, name
	last := len(seeded.Tokens) - 1
	start := seeded.Tokens[last].Location.StartOffset
	seeded.Text = seeded.Text[:start] + surface + "."
	seeded.Tokens[last].Surface = surface
	seeded.Tokens[last].Location = analyzer.SourceLocation{StartOffset: start, EndOffset: start + uint64(len(surface))}
	seeded.Tokens[last].Morphology = morphology
	return persistence.StudyIdiomSentence{
		BookID: otherBook, AnalysisRunID: "run-" + otherBook, CorpusID: "corpus-" + otherBook, SentenceOrdinal: ordinal, BookStartOffset: ordinal * 100,
		Sentence: analyzer.Sentence{Text: seeded.Text, Tokens: seeded.Tokens}, Effective: seeded.Tokens,
	}
}

func TestIdiomFormTellsInflectionAndArrangementApart(t *testing.T) {
	tokens := func(gap bool, number string) []analyzer.Token {
		result := []analyzer.Token{
			{Surface: "mit", Morphology: map[string]string{}},
			{Surface: "dem", Morphology: map[string]string{"Case": "Dat"}},
			{Surface: "x"},
			{Surface: "haus", Morphology: map[string]string{"Number": number}},
		}
		if !gap {
			result = append(result[:2], result[3])
		}
		return result
	}
	matched := func(gap bool) []int {
		if gap {
			return []int{0, 1, 3}
		}
		return []int{0, 1, 2}
	}
	base := idiomFormOf(tokens(false, "Sing"), matched(false))
	assert.Equal(t, base.Key(), idiomFormOf(tokens(false, "Sing"), matched(false)).Key())
	assert.NotEqual(t, base.Key(), idiomFormOf(tokens(false, "Plur"), matched(false)).Key(), "a different inflection")
	assert.NotEqual(t, base.Key(), idiomFormOf(tokens(true, "Sing"), matched(true)).Key(), "a different arrangement: a word between the matched ones")
	assert.Equal(t, "mit dem haus", strings.ToLower(base.Surface))
}
