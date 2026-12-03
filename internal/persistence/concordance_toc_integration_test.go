//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A unit the EPUB's landmarks name as its table of contents holds navigation,
// not prose: the lookup counts its matches but never lists them, whichever
// way the landmark is cased, and a body unit's match is unaffected.
func TestConcordanceLeavesTableOfContentsMatchesOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	user, err := store.CreateUser(ctx, "concordance-toc", false)
	require.NoError(t, err)

	contents := concordanceUnit(0, "contents", "Haus", 0, 4)
	contents.LandmarkTypes = []string{"cover", " TOC "}
	shouting := concordanceUnit(1, "verzeichnis", "Haus", 6, 10)
	shouting.LandmarkTypes = []string{"toc"}
	body := concordanceUnit(2, "chapter", "Haus", 12, 16)
	body.LandmarkTypes = []string{"bodymatter"}
	book, source := createConcordanceBook(t, ctx, store, user.ID, "Contents", "toc", []domain.ExtractedUnit{contents, shouting, body})
	sentence := func(unit string, ordinal int64) concordanceSentence {
		return concordanceSentence{UnitID: unit, Ordinal: ordinal, Text: "Haus", Start: 0, End: 4, Tokens: []concordanceToken{{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 0, End: 4}}}
	}
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{
		sentence("epub-unit-v1:0:contents", 0), sentence("epub-unit-v1:1:verzeichnis", 1), sentence("epub-unit-v1:2:chapter", 2),
	})

	for name, lookup := range map[string]domain.ConcordanceLookup{
		"lemma": {Term: "Haus", Page: 1},
		"form":  {Term: "Haus", Match: domain.ConcordanceMatchForm, Page: 1},
	} {
		result, err := store.ListVocabularyConcordance(ctx, user.ID, "de", lookup)
		require.NoError(t, err, name)
		require.Len(t, result.Occurrences, 1, name)
		assert.Equal(t, book.ID, result.Occurrences[0].BookID, name)
		assert.Equal(t, "epub-unit-v1:2:chapter", result.Occurrences[0].UnitID, name)
		assert.Equal(t, int64(2), result.TocHidden, name)
		assert.False(t, result.HasNext, name)
	}
}
