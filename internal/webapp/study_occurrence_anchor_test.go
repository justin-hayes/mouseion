package webapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func webappTokens(t *testing.T, sentence string) []analyzer.Token {
	t.Helper()
	var tokens []analyzer.Token
	runes := []rune(sentence)
	add := func(surface string, start, end int) {
		startOffset, err := checked.Uint64FromInt(start)
		require.NoError(t, err)
		endOffset, err := checked.Uint64FromInt(end)
		require.NoError(t, err)
		tokens = append(tokens, analyzer.Token{
			Surface:  surface,
			Location: analyzer.SourceLocation{StartOffset: startOffset, EndOffset: endOffset},
		})
	}
	start := -1
	for index, r := range runes {
		if r == ' ' {
			if start >= 0 {
				add(string(runes[start:index]), start, index)
				start = -1
			}
			continue
		}
		if start < 0 {
			start = index
		}
	}
	if start >= 0 {
		add(string(runes[start:]), start, len(runes))
	}
	return tokens
}

// TestApplyCardOccurrenceBoldsTheScoredOccurrence pins ADR 0198 on a word
// card: a repeated target surface marks the scored occurrence, not the first.
func TestApplyCardOccurrenceBoldsTheScoredOccurrence(t *testing.T) {
	t.Parallel()
	const sentence = "Die Bank liegt an der Bank ."
	loaded := analyzer.Sentence{Text: sentence, Tokens: webappTokens(t, sentence)}
	face := cardFace{}

	applyCardOccurrence(&face, sentence, loaded, true, 5, "Bank", nil)
	require.True(t, face.Marked)
	assert.Equal(t, "Die Bank liegt an der ", face.Before)
	assert.Equal(t, "Bank", face.Target)
	assert.Equal(t, " .", face.After)
}

// TestApplyCardOccurrenceRendersNoBoldForInvalidOffsets pins ADR 0198 decision
// 5: an occurrence whose persisted offsets fail verification does not bold
// another occurrence.
func TestApplyCardOccurrenceRendersNoBoldForInvalidOffsets(t *testing.T) {
	t.Parallel()
	const sentence = "Das Haus ist ein Haus ."
	tokens := webappTokens(t, sentence)
	tokens[4].Location = analyzer.SourceLocation{StartOffset: 0, EndOffset: 3}
	loaded := analyzer.Sentence{Text: sentence, Tokens: tokens}
	face := cardFace{}

	applyCardOccurrence(&face, sentence, loaded, true, 4, "Haus", nil)
	assert.False(t, face.Marked)
	assert.Equal(t, sentence, face.Before+face.Target+face.After)
	assert.Empty(t, face.Target)
}

// TestApplyCardOccurrenceFallsBackWhenOffsetsAreMissing pins ADR 0198 decision
// 5: an occurrence without persisted offsets anchors by the surface fallback.
func TestApplyCardOccurrenceFallsBackWhenOffsetsAreMissing(t *testing.T) {
	t.Parallel()
	const sentence = "Das Haus ist ein Haus ."
	tokens := webappTokens(t, sentence)
	for index := range tokens {
		tokens[index].Location = analyzer.SourceLocation{}
	}
	loaded := analyzer.Sentence{Text: sentence, Tokens: tokens}
	face := cardFace{}

	applyCardOccurrence(&face, sentence, loaded, true, 4, "Haus", nil)
	require.True(t, face.Marked)
	assert.Equal(t, "Das ", face.Before)
	assert.Equal(t, "Haus", face.Target)
}

// TestApplyCardOccurrenceAnchorsAMultiwordTokensWrittenForm pins ADR 0198
// decision 3 on a card: the word inside a Multiword token marks the written
// form once.
func TestApplyCardOccurrenceAnchorsAMultiwordTokensWrittenForm(t *testing.T) {
	t.Parallel()
	const sentence = "Mario non vuole dirglielo domani ."
	whole := analyzer.SourceLocation{StartOffset: 16, EndOffset: 25}
	word := func(surface string) analyzer.Token {
		return analyzer.Token{Surface: surface, Location: whole}
	}
	tokens := []analyzer.Token{
		{Surface: "Mario", Location: analyzer.SourceLocation{StartOffset: 0, EndOffset: 5}},
		{Surface: "non", Location: analyzer.SourceLocation{StartOffset: 6, EndOffset: 9}},
		{Surface: "vuole", Location: analyzer.SourceLocation{StartOffset: 10, EndOffset: 15}},
		word("dire"), word("gli"), word("lo"),
		{Surface: "domani", Location: analyzer.SourceLocation{StartOffset: 26, EndOffset: 32}},
		{Surface: ".", Location: analyzer.SourceLocation{StartOffset: 33, EndOffset: 34}},
	}
	multiwords := []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 5, WrittenForm: "dirglielo", Location: whole}}
	loaded := analyzer.Sentence{Text: sentence, Tokens: tokens, MultiwordTokens: multiwords}
	face := cardFace{}

	applyCardOccurrence(&face, sentence, loaded, true, 3, "dire", nil)
	require.True(t, face.Marked)
	assert.Equal(t, "Mario non vuole ", face.Before)
	assert.Equal(t, "dirglielo", face.Target)
	assert.Equal(t, " domani .", face.After)
}

// TestMarkCardSentenceAnchorsAReviewContextsOwnOccurrence pins ADR 0198 on a
// Review-context card: it marks the context's own occurrence, not the first
// match of the surface.
func TestMarkCardSentenceAnchorsAReviewContextsOwnOccurrence(t *testing.T) {
	t.Parallel()
	const sentence = "Die Bank liegt an der Bank ."
	loaded := analyzer.Sentence{Text: sentence, Tokens: webappTokens(t, sentence)}
	store := &productionSentenceStore{sentences: map[int64]analyzer.Sentence{2: loaded}}
	progress := domain.StudyProgress{StudyItem: domain.WordItem("de", "bank", "NOUN", "")}
	card := domain.StudyCard{
		Progress: progress,
		Context: &domain.ReviewContext{
			CorpusID: "corpus", SentenceOrdinal: 2, TokenOrdinal: 5,
			Sentence: sentence, TargetWord: "Bank",
		},
	}
	view := &studyCardView{cardFace: newCardFace("de", progress, sentence, "Bank", "", nil, false)}
	require.True(t, view.Marked, "the fallback marks the first match")
	require.Equal(t, "Die ", view.Before)

	require.NoError(t, (&Handler{}).markCardSentence(t.Context(), store, "owner", card, view))
	assert.Equal(t, "Die Bank liegt an der ", view.Before)
	assert.Equal(t, "Bank", view.Target)
	assert.Equal(t, " .", view.After)
}

// TestProductionCardBlanksTheScoredOccurrence pins ADR 0198 on a Production
// card and its blankable filter: both use the occurrence's own anchor.
func TestProductionCardBlanksTheScoredOccurrence(t *testing.T) {
	t.Parallel()
	const sentence = "Die Bank liegt an der Bank ."
	loaded := analyzer.Sentence{Text: sentence, Tokens: webappTokens(t, sentence)}
	store := &productionSentenceStore{sentences: map[int64]analyzer.Sentence{2: loaded}}
	progress := productionCardWord()
	progress.StudyItem = domain.WordItem("de", "bank", "NOUN", "")
	sentenceValue := domain.StudyProductionSentence{
		ContextKind: domain.ReviewContextIntroducing, CorpusID: "corpus",
		SentenceOrdinal: 2, TokenOrdinal: 5, Sentence: sentence, TargetWord: "Bank",
		Gloss: "a bench", SentenceTranslation: "The bench lies by the bench.",
	}
	loadedByKey := map[productionSentenceKey]analyzer.Sentence{
		{corpusID: "corpus", sentenceOrdinal: 2}: loaded,
	}
	assert.Len(t, blankableProductionSentences([]domain.StudyProductionSentence{sentenceValue}, loadedByKey), 1)

	candidate := domain.StudyProductionCandidate{
		Progress: progress, Production: domain.ProductionProgress{ID: "production-1", ProgressID: progress.ID},
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil)
	view := studyPageView{Language: "de"}
	require.NoError(t, (&Handler{}).presentStudyProductionCard(request, store, "owner", &view, candidate, sentenceValue, false))
	assert.Equal(t, "Die Bank liegt an der ", view.Production.Before)
	assert.Equal(t, "Bank", view.Production.Target)
	assert.Equal(t, " .", view.Production.After)

	invalid := webappTokens(t, sentence)
	invalid[5].Location = analyzer.SourceLocation{StartOffset: 0, EndOffset: 4}
	invalidMap := map[productionSentenceKey]analyzer.Sentence{
		{corpusID: "corpus", sentenceOrdinal: 2}: {Text: sentence, Tokens: invalid},
	}
	assert.Empty(t, blankableProductionSentences([]domain.StudyProductionSentence{sentenceValue}, invalidMap))

	unknown := webappTokens(t, sentence)
	for index := range unknown {
		unknown[index].Location = analyzer.SourceLocation{}
	}
	unknownMap := map[productionSentenceKey]analyzer.Sentence{
		{corpusID: "corpus", sentenceOrdinal: 2}: {Text: sentence, Tokens: unknown},
	}
	assert.Len(t, blankableProductionSentences([]domain.StudyProductionSentence{sentenceValue}, unknownMap), 1, "the surface fallback still blanks the sentence")
}

// TestAnchoredTargetTextAnchorsAReportsOwnOccurrence pins ADR 0198 on the
// reports list and Undo sentence: a repeated surface marks the source
// occurrence's own span.
func TestAnchoredTargetTextAnchorsAReportsOwnOccurrence(t *testing.T) {
	t.Parallel()
	const sentence = "Elle a acheté un livre et une livre de cerises ."
	loaded := analyzer.Sentence{Text: sentence, Tokens: webappTokens(t, sentence)}
	before, target, after, marked := anchoredTargetText(sentence, loaded, true, 7, "livre")
	require.True(t, marked)
	assert.Equal(t, "livre", target)
	assert.Equal(t, "Elle a acheté un livre et une ", before)
	assert.Equal(t, " de cerises .", after)
	assert.True(t, strings.HasPrefix(sentence, before))
}
