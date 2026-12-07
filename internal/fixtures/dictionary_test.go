package fixtures

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

func TestDictionaryAnswersItsWordsOnly(t *testing.T) {
	t.Parallel()
	lexicon := Dictionary{}
	haus := enrichment.LexicalLookupRequest{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}

	t.Run("it names itself as the Kaikki index", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "kaikki", lexicon.Name())
		require.Equal(t, "fixture-v1", lexicon.Version())
	})
	t.Run("a held word gives its article and plural", func(t *testing.T) {
		t.Parallel()
		entry, found, err := lexicon.Lookup(t.Context(), haus)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, [2]string{"das", "Häuser"}, [2]string{entry.Article, entry.Plural})
	})
	t.Run("a caller cannot change the fixture", func(t *testing.T) {
		t.Parallel()
		entry, _, err := lexicon.Lookup(t.Context(), haus)
		require.NoError(t, err)
		entry.Senses[0].Gloss = "changed"
		again, _, err := lexicon.Lookup(t.Context(), haus)
		require.NoError(t, err)
		require.Equal(t, "house", again.Senses[0].Gloss)
	})
	t.Run("another part of speech is not in the index", func(t *testing.T) {
		t.Parallel()
		_, found, err := lexicon.Lookup(t.Context(), enrichment.LexicalLookupRequest{Language: "de", CanonicalLemma: "haus", UPOS: "VERB"})
		require.NoError(t, err)
		require.False(t, found)
	})
}
