package fixtures

import (
	"testing"
	"time"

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

func TestIdentityEncountersAggregatesSeededReadingAcrossBooks(t *testing.T) {
	store := NewStore()
	first := time.Date(2026, time.November, 20, 9, 0, 0, 0, time.UTC)
	second := first.Add(48 * time.Hour)
	store.SeedBookEncounters(OwnerID, BookID, "de", []SeededEncounter{{
		CanonicalLemma: "haus", UPOS: "NOUN", Count: 2, First: first, Last: first.Add(time.Hour),
		Occurrences: []SeededEncounterOccurrence{{UnitID: "unit-1", Start: 3, End: 7, Last: first.Add(time.Hour)}},
	}})
	store.SeedBookEncounters(OwnerID, LemmaFlagBookID, "de", []SeededEncounter{{
		CanonicalLemma: "haus", UPOS: "NOUN", Count: 3, First: second, Last: second.Add(2 * time.Hour),
	}})
	store.SeedBookEncounters(OwnerID, BookID, "it", []SeededEncounter{{CanonicalLemma: "haus", UPOS: "NOUN", Count: 9}})

	stats, err := store.IdentityEncounters(t.Context(), OwnerID, []domain.LookupIdentity{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}})
	require.NoError(t, err)
	identity := domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}
	stat, ok := stats[identity]
	require.True(t, ok)
	assert.Equal(t, int64(5), stat.Count)
	assert.Equal(t, 2, stat.BookCount)
	assert.True(t, stat.First.Equal(first))
	assert.True(t, stat.Last.Equal(second.Add(2*time.Hour)))
	assert.Equal(t, map[domain.EncounterOccurrenceKey]time.Time{
		{BookID: BookID, UnitID: "unit-1", Start: 3, End: 7}: first.Add(time.Hour),
	}, stat.OccurrenceLast)

	t.Run("a word the reading never met is absent", func(t *testing.T) {
		stats, err := store.IdentityEncounters(t.Context(), OwnerID, []domain.LookupIdentity{{Language: "de", CanonicalLemma: "lesen", UPOS: "VERB"}})
		require.NoError(t, err)
		assert.Empty(t, stats)
	})
	t.Run("another learner's reading is not counted", func(t *testing.T) {
		stats, err := store.IdentityEncounters(t.Context(), "someone-else", []domain.LookupIdentity{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}})
		require.NoError(t, err)
		assert.Empty(t, stats)
	})
}
