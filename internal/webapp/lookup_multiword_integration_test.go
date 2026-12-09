//go:build integration

package webapp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// zumLookups sends a plugin Lookup of zum and of Haus in "Er geht zum Haus."
// analysed as fixture, links the Book and resolves them.
func zumLookups(t *testing.T, s *lookupsSetup, fixture analyzedBook) *resolutionSetup {
	t.Helper()
	setup := &resolutionSetup{lookupsSetup: s, book: fixture.book, source: fixture.source, runID: fixture.runID}
	status, body := s.postAsAlice(t, lookupBatchJSON(t,
		lookupJSON{Digest: lookupsDigest, Word: "zum", Selection: "zum", ContextBefore: "Er geht", ContextAfter: "Haus.", LookedUpAt: 1790000001},
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "Er geht zum", ContextAfter: ".", LookedUpAt: 1790000002},
	))
	require.Equal(t, 200, status, body)
	setup.link(t)
	setup.resolve(t)
	return setup
}

// TestLookupOnAnAnalysisWithoutMultiwordTokensResolvesToTheOneWord resolves a
// Lookup of zum when the analysis holds it as one word.
func TestLookupOnAnAnalysisWithoutMultiwordTokensResolvesToTheOneWord(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	setup := zumLookups(t, s, analyzeZumBook(t, s, "lookupplain", zumOneWord))
	item := lookupItem(setup.detail(t), "zum")
	assert.Contains(t, item, `term=zum&amp;upos=NOUN`)
	assert.NotContains(t, item, "data-lookup-multiword")
}

// TestLookupOnAMultiwordTokenWithNoWordIsNotListed resolves a plugin Lookup of
// zum in "Er geht zum Haus." analysed with zum expanded to zu + dem (which
// share its span and are both function words), and a Lookup of Haus in the same
// sentence.
func TestLookupOnAMultiwordTokenWithNoWordIsNotListed(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	detail := zumLookups(t, s, analyzeZumBook(t, s, "lookupmwt", zumMultiword)).detail(t)

	t.Run("the Lookup of zum names no word, so it is not listed", func(t *testing.T) {
		require.Empty(t, lookupItem(detail, "zum"))
	})

	t.Run("a Lookup outside any Multiword token behaves as before", func(t *testing.T) {
		item := lookupItem(detail, "Haus")
		require.Contains(t, item, `term=haus&amp;upos=NOUN`)
		require.NotContains(t, item, "data-lookup-multiword")
	})
}
