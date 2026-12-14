package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/require"
)

// TestIdiomIndexVersionPinsTheCurrentRules pins the index identity today's
// counts are stamped with: Italian matches with idiom-matcher/2, German with
// idiom-matcher/3, French with idiom-matcher/5 and Greek with idiom-matcher/6,
// so the string names every language's matching rules.
func TestIdiomIndexVersionPinsTheCurrentRules(t *testing.T) {
	for name, test := range map[string]struct {
		dictionaryVersion    string
		functionWordsVersion string
		idiomDigest          string
		want                 string
	}{
		"plain": {
			dictionaryVersion:    "dictionary-v1",
			functionWordsVersion: "german-function-words/1",
			idiomDigest:          "digest",
			want:                 "idiom-matcher/2+idiom-matcher/3+idiom-matcher/5+idiom-matcher/6|dictionary-v1|german-function-words/1|digest",
		},
		"versions are trimmed": {
			dictionaryVersion:    " dictionary-v1 ",
			functionWordsVersion: " german-function-words/1 ",
			idiomDigest:          "digest",
			want:                 "idiom-matcher/2+idiom-matcher/3+idiom-matcher/5+idiom-matcher/6|dictionary-v1|german-function-words/1|digest",
		},
		"an index without a function-word list keeps its empty component": {
			dictionaryVersion: "dictionary-v1",
			idiomDigest:       "digest",
			want:              "idiom-matcher/2+idiom-matcher/3+idiom-matcher/5+idiom-matcher/6|dictionary-v1||digest",
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, IdiomIndexVersion(test.dictionaryVersion, test.functionWordsVersion, test.idiomDigest))
		})
	}
}

func TestEffectiveIdiomTokenCarriesTheAnalyzedSyntax(t *testing.T) {
	correction := "geben"
	analyzed := analyzer.Token{Surface: "gab", CanonicalLemma: "geben", UPOS: "VERB", Dependency: "root", Head: 2}

	t.Run("a confirmed correction replaces the lemma and keeps the syntax", func(t *testing.T) {
		token := effectiveIdiomToken(analyzed, &correction, false)

		require.Equal(t, analyzer.Token{
			Surface: "gab", CanonicalLemma: "geben", UPOS: "VERB", Dependency: "root", Head: 2,
		}, token)
	})

	t.Run("an excluded occurrence carries no syntax", func(t *testing.T) {
		token := effectiveIdiomToken(analyzed, nil, true)

		require.Equal(t, analyzer.Token{}, token)
	})
}
