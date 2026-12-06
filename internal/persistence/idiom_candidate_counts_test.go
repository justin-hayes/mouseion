package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/require"
)

// TestIdiomIndexVersionPinsTheCurrentRules pins the index identity today's
// counts are stamped with: Italian, Greek and French match with
// idiom-matcher/2 and German with idiom-matcher/3, so the string names both.
func TestIdiomIndexVersionPinsTheCurrentRules(t *testing.T) {
	for name, test := range map[string]struct {
		dictionaryVersion string
		idiomDigest       string
		want              string
	}{
		"plain": {
			dictionaryVersion: "dictionary-v1",
			idiomDigest:       "digest",
			want:              "idiom-matcher/2+idiom-matcher/3|dictionary-v1|digest",
		},
		"dictionary version is trimmed": {
			dictionaryVersion: " dictionary-v1 ",
			idiomDigest:       "digest",
			want:              "idiom-matcher/2+idiom-matcher/3|dictionary-v1|digest",
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, IdiomIndexVersion(test.dictionaryVersion, test.idiomDigest))
		})
	}
}

func TestEffectiveIdiomTokenCarriesTheAnalyzedSyntax(t *testing.T) {
	correction := "geben"

	t.Run("a confirmed correction replaces the lemma and keeps the syntax", func(t *testing.T) {
		token := effectiveIdiomToken("gab", "geben", &correction, false, "VERB", "root", 2)

		require.Equal(t, analyzer.Token{
			Surface: "gab", CanonicalLemma: "geben", UPOS: "VERB", Dependency: "root", Head: 2,
		}, token)
	})

	t.Run("an excluded occurrence carries no syntax", func(t *testing.T) {
		token := effectiveIdiomToken("gab", "geben", nil, true, "VERB", "root", 2)

		require.Equal(t, analyzer.Token{}, token)
	})
}
