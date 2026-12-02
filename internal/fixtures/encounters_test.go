package fixtures

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookEncountersCountsTheSeededReadingByIdentityAndBook(t *testing.T) {
	store := NewStore()
	store.SeedBookEncounters(OwnerID, BookID, "de", []SeededEncounter{
		{CanonicalLemma: "haus", UPOS: "NOUN", Count: 2},
		{CanonicalLemma: "lesen", UPOS: "VERB", Count: 5},
		{CanonicalLemma: "haus", UPOS: "NOUN", Count: 1},
	})
	store.SeedBookEncounters(OwnerID, LemmaFlagBookID, "de", []SeededEncounter{{CanonicalLemma: "haus", UPOS: "NOUN", Count: 9}})
	store.SeedBookEncounters(OwnerID, BookID, "it", []SeededEncounter{{CanonicalLemma: "casa", UPOS: "NOUN", Count: 4}})

	counts, err := store.BookEncounters(t.Context(), OwnerID, "de", BookID)
	require.NoError(t, err)
	assert.Equal(t, map[domain.LookupIdentity]int64{
		{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}:  3,
		{Language: "de", CanonicalLemma: "lesen", UPOS: "VERB"}: 5,
	}, counts)

	t.Run("another Book's reading is not counted", func(t *testing.T) {
		counts, err := store.BookEncounters(t.Context(), OwnerID, "de", LemmaFlagBookID)
		require.NoError(t, err)
		assert.Equal(t, int64(9), counts[domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}])
	})
	t.Run("another study language is not counted", func(t *testing.T) {
		counts, err := store.BookEncounters(t.Context(), OwnerID, "it", BookID)
		require.NoError(t, err)
		assert.Len(t, counts, 1)
	})
	t.Run("another learner's reading is not counted", func(t *testing.T) {
		counts, err := store.BookEncounters(t.Context(), "someone-else", "de", BookID)
		require.NoError(t, err)
		assert.Empty(t, counts)
	})
}

func TestVocabularyBrowseMarksTheBooksEncounters(t *testing.T) {
	store := NewStore()
	store.SeedBookEncounters(OwnerID, BookID, "de", []SeededEncounter{{CanonicalLemma: "lesen", UPOS: "VERB", Count: 3}})

	page, err := store.ListVocabularyBrowsePage(t.Context(), OwnerID, "de", domain.VocabularyBrowseQuery{CurrentBookID: BookID, Page: 1})
	require.NoError(t, err)
	for _, row := range page.Rows {
		if row.CanonicalLemma == "lesen" {
			assert.Equal(t, int64(3), row.EncounterCount)
			continue
		}
		assert.Zero(t, row.EncounterCount, "a word the reading did not give shows nothing")
	}
}
