//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/require"
)

const namedEntitiesText = "Er besucht Palazzo Madama heute."

// analyzeNamedEntityBook runs a fake analyzer's namedEntitiesText through
// analysis persistence for alice, with the entities it reports, and returns the
// analysed Book.
func analyzeNamedEntityBook(t *testing.T, s *lookupsSetup, suffix, language string, entities []analyzer.NamedEntity) analyzedBook {
	t.Helper()
	return analyzeBook(t, s, suffix, language, "Names "+suffix, namedEntitiesText, func(unitID string, req analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, lemma, upos, dependency string, head uint32, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, Location: at(start, end)}
		}
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{{
			Text: namedEntitiesText, Location: at(0, uint64(len([]rune(namedEntitiesText)))),
			Tokens: []analyzer.Token{
				word("Er", "er", "PRON", "nsubj", 1, 0, 2),
				word("besucht", "besuchen", "VERB", "root", 1, 3, 10),
				word("Palazzo", "Palazzo", "PROPN", "obj", 1, 11, 18),
				word("Madama", "Madama", "PROPN", "flat", 2, 19, 25),
				word("heute", "heute", "ADV", "advmod", 1, 26, 31),
				word(".", ".", "PUNCT", "punct", 1, 31, 32),
			},
			Entities: entities,
		}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "casefold", Version: "1"}}
	})
}

func TestAnalysisExportWritesANamedEntitySpanAsBAndI(t *testing.T) {
	s := newLookupsSetup(t)
	fixture := analyzeNamedEntityBook(t, s, "export-ne-de", "de", []analyzer.NamedEntity{{FirstWord: 2, LastWord: 3, Type: analyzer.NamedEntityPlace}})
	exports := newAnalysisExportRequester(t, s)

	words := exports.download(fixture.book.ID).Sentences[0].Words()
	t.Run("the two words of the place are B-place then I-place", func(t *testing.T) {
		require.Equal(t, "B-place", words[2].Misc["NE"])
		require.Equal(t, "I-place", words[3].Misc["NE"])
	})
	t.Run("words outside the entity carry no NE", func(t *testing.T) {
		var got []string
		for _, index := range []int{0, 1, 4, 5} {
			got = append(got, words[index].Misc["NE"])
		}
		require.Equal(t, []string{"", "", "", ""}, got)
	})
}

func TestAnalysisExportOfAModernGreekBookWritesNoNE(t *testing.T) {
	s := newLookupsSetup(t)
	fixture := analyzeNamedEntityBook(t, s, "export-ne-el", "el", nil)
	exports := newAnalysisExportRequester(t, s)

	var marked []string
	for _, word := range exports.download(fixture.book.ID).Sentences[0].Words() {
		if ne, ok := word.Misc["NE"]; ok {
			marked = append(marked, word.Form+"="+ne)
		}
	}
	require.Empty(t, marked, "a Modern Greek run has no entities, so it writes no NE")
}
