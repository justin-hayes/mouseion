//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

const namedEntitiesText = "Er besucht Palazzo Madama heute. Morgen kommt Anna aus Rom."

// analyzeNamedEntityBook runs a fake analyzer's namedEntitiesText through
// analysis persistence for alice. entities[ordinal] are the entities of the
// sentence at that ordinal, so a fixture can put spans in more than one
// sentence. It returns the analysed Book.
func analyzeNamedEntityBook(t *testing.T, s *lookupsSetup, suffix, language string, entities map[int][]analyzer.NamedEntity) analyzedBook {
	t.Helper()
	return analyzeBook(t, s, suffix, language, "Names "+suffix, namedEntitiesText, func(unitID string, req analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, lemma string, upos domain.UPOS, dependency string, head uint32, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, Location: at(start, end)}
		}
		sentences := []analyzer.Sentence{
			{
				Text: "Er besucht Palazzo Madama heute.", Location: at(0, 32),
				Tokens: []analyzer.Token{
					word("Er", "er", "PRON", "nsubj", 1, 0, 2),
					word("besucht", "besuchen", "VERB", "root", 1, 3, 10),
					word("Palazzo", "Palazzo", "PROPN", "obj", 1, 11, 18),
					word("Madama", "Madama", "PROPN", "flat", 2, 19, 25),
					word("heute", "heute", "ADV", "advmod", 1, 26, 31),
					word(".", ".", "PUNCT", "punct", 1, 31, 32),
				},
			},
			{
				Text: "Morgen kommt Anna aus Rom.", Location: at(33, 59),
				Tokens: []analyzer.Token{
					word("Morgen", "morgen", "ADV", "advmod", 1, 33, 39),
					word("kommt", "kommen", "VERB", "root", 1, 40, 45),
					word("Anna", "Anna", "PROPN", "nsubj", 1, 46, 50),
					word("aus", "aus", "ADP", "case", 4, 51, 54),
					word("Rom", "Rom", "PROPN", "obl", 1, 55, 58),
					word(".", ".", "PUNCT", "punct", 1, 58, 59),
				},
			},
		}
		for ordinal := range sentences {
			sentences[ordinal].Entities = entities[ordinal]
		}
		return analyzer.Result{
			SchemaVersion: "1.2.0", Language: req.Language, Sentences: sentences,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "casefold", Version: "1"},
		}
	})
}

func TestAnalysisExportWritesANamedEntitySpanAsBAndI(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := analyzeNamedEntityBook(t, s, "export-ne-de", "de", map[int][]analyzer.NamedEntity{
		0: {{FirstWord: 2, LastWord: 3, Type: analyzer.NamedEntityPlace}},
		1: {
			{FirstWord: 2, LastWord: 2, Type: analyzer.NamedEntityPerson},
			{FirstWord: 4, LastWord: 4, Type: analyzer.NamedEntityPlace},
		},
	})
	exports := newAnalysisExportRequester(t, s)

	sentences := exports.download(fixture.book.ID).Sentences
	t.Run("the two words of the place are B-place then I-place", func(t *testing.T) {
		words := sentences[0].Words()
		require.Equal(t, "B-place", words[2].Misc["NE"])
		require.Equal(t, "I-place", words[3].Misc["NE"])
	})
	t.Run("words outside the entity carry no NE", func(t *testing.T) {
		var marked []string
		words := sentences[0].Words()
		for _, index := range []int{0, 1, 4, 5} {
			if ne, ok := words[index].Misc["NE"]; ok {
				marked = append(marked, words[index].ID+"="+ne)
			}
		}
		require.Empty(t, marked, "a word outside the entity has no NE key")
	})
	t.Run("another sentence writes its own single-word entities", func(t *testing.T) {
		var got []string
		for _, word := range sentences[1].Words() {
			got = append(got, word.Misc["NE"])
		}
		require.Equal(t, []string{"", "", "B-person", "", "B-place", ""}, got)
	})
}

func TestAnalysisExportOfAModernGreekBookWritesNoNE(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := analyzeNamedEntityBook(t, s, "export-ne-el", "el", nil)
	exports := newAnalysisExportRequester(t, s)

	var marked []string
	for _, sentence := range exports.download(fixture.book.ID).Sentences {
		for _, word := range sentence.Words() {
			if ne, ok := word.Misc["NE"]; ok {
				marked = append(marked, word.Form+"="+ne)
			}
		}
	}
	require.Empty(t, marked, "a Modern Greek run has no entities, so it writes no NE")
}
