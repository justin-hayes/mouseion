package dictionary

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestItalianFullLemmaLookupReadsItsOwnHeadword pins ADR 0186 §7 at the real
// index: farcela is looked up under farcela and reads only farcela's senses,
// never fare's, and a Full lemma missing from the index is not found even when
// its base verb has an entry.
func TestItalianFullLemmaLookupReadsItsOwnHeadword(t *testing.T) {
	t.Parallel()
	index := newTestIndex(t,
		`INSERT INTO entries VALUES ('it', 'farcela', 'VERB', '[{"Gloss":"to manage"}]', '', '', '', '', '')`,
		`INSERT INTO entries VALUES ('it', 'fare', 'VERB', '[{"Gloss":"to do"}]', '', '', '', '', '')`,
	)

	entry, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{
		Language: "it", CanonicalLemma: "farcela", UPOS: "VERB",
	})
	require.NoError(t, err)
	require.True(t, found)
	require.NotEmpty(t, entry.Senses)
	assert.Equal(t, "to manage", entry.Senses[0].Gloss, "the Full lemma's own entry")
	for _, sense := range entry.Senses {
		assert.NotEqual(t, "to do", sense.Gloss, "fare's sense never appears")
	}
}

// TestItalianFullLemmaLookupDoesNotFallBackToTheBaseVerb pins the missing-entry
// half of ADR 0186 §7: with only fare indexed, farcela has no entry, so the
// caller goes on to the contextual Gloss.
func TestItalianFullLemmaLookupDoesNotFallBackToTheBaseVerb(t *testing.T) {
	t.Parallel()
	index := newTestIndex(t,
		`INSERT INTO entries VALUES ('it', 'fare', 'VERB', '[{"Gloss":"to do"}]', '', '', '', '', '')`,
	)

	entry, found, err := index.Lookup(t.Context(), enrichment.LexicalLookupRequest{
		Language: "it", CanonicalLemma: "farcela", UPOS: "VERB",
	})
	require.NoError(t, err)
	assert.False(t, found, "the base verb's entry is not the Full lemma's")
	assert.Empty(t, entry.Senses)
}
