//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestAnalysisExportWritesAGermanBooksSTTSTags(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := analyzeNativeTagBook(t, s, "export-native-stts", "stts")
	exports := newAnalysisExportRequester(t, s)

	first := exports.download(fixture.book.ID).Sentences[0]
	t.Run("the header names the STTS tagset", func(t *testing.T) {
		tagset, ok := first.Comment("tagset")
		require.True(t, ok, "a run that records a tagset names it in the header")
		require.Equal(t, "stts", tagset)
	})
	t.Run("every tagged word carries its STTS tag in XPOS", func(t *testing.T) {
		var got []string
		for _, word := range first.Words() {
			got = append(got, word.XPOS)
		}
		require.Equal(t, []string{"ART", "NN", "VVFIN", "_"}, got)
	})
}

// frenchExportBook analyzes a French Book whose analyzer reports no Native tag
// scheme and no tags.
func frenchExportBook(t *testing.T, s *lookupsSetup, suffix string) analyzedBook {
	t.Helper()
	const text = "Le chat dort."
	return analyzeBookWithCapabilities(t, s, suffix, "fr", "French "+suffix, text, func(unitID string, _ analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, lemma string, upos domain.UPOS, dependency string, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: 1, Location: at(start, end)}
		}
		return analyzer.Result{
			SchemaVersion: "1.2.0", Language: "fr", Sentences: []analyzer.Sentence{{
				Text: text, Location: at(0, uint64(len([]rune(text)))),
				Tokens: []analyzer.Token{
					word("Le", "le", "DET", "det", 0, 2),
					word("chat", "chat", "NOUN", "root", 3, 7),
					word("dort", "dormir", "VERB", "cop", 8, 12),
					word(".", ".", "PUNCT", "punct", 12, 13),
				},
			}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "french", Version: "2"},
		}
	}, analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{{
		Language: "fr", Ready: true, SupportedFeatures: []string{analyzer.FeatureDepparse},
	}}}})
}

func TestAnalysisExportOfAFrenchBookWritesNoNativeTag(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := frenchExportBook(t, s, "export-native-fr")
	exports := newAnalysisExportRequester(t, s)

	first := exports.download(fixture.book.ID).Sentences[0]
	t.Run("the header names no tagset", func(t *testing.T) {
		_, ok := first.Comment("tagset")
		require.False(t, ok, "a run with no scheme names no tagset")
	})
	t.Run("every word writes _ for XPOS", func(t *testing.T) {
		var got []string
		for _, word := range first.Words() {
			got = append(got, word.XPOS)
		}
		require.Equal(t, []string{"_", "_", "_", "_"}, got)
	})
}
