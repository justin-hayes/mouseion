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
	store.SeedBookEncounters(OwnerID, LemmaFlagBookID, "de", []SeededEncounter{{CanonicalLemma: "lesen", UPOS: "VERB", Count: 4}})
	store.SeedBookEncounters("someone-else", BookID, "de", []SeededEncounter{{CanonicalLemma: "lesen", UPOS: "VERB", Count: 10}})
	store.SeedBookEncounters(OwnerID, BookID, "it", []SeededEncounter{{CanonicalLemma: "lesen", UPOS: "VERB", Count: 20}})

	marks := func(query domain.VocabularyBrowseQuery) map[string]int64 {
		page, err := store.ListVocabularyBrowsePage(t.Context(), OwnerID, "de", query)
		require.NoError(t, err)
		met := make(map[string]int64, len(page.Rows))
		for _, row := range page.Rows {
			met[row.CanonicalLemma] = row.EncounterCount
		}
		return met
	}
	require.Equal(t, map[string]int64{"gehen": 0, "haus": 0, "lesen": 3}, marks(domain.VocabularyBrowseQuery{CurrentBookID: BookID, Page: 1}), "only the word the reading gave shows a count")
	require.Equal(t, int64(3), marks(domain.VocabularyBrowseQuery{BookIDs: []string{BookID}, Page: 1})["lesen"], "a selected Book keeps its own reading")
	require.Equal(t, int64(4), marks(domain.VocabularyBrowseQuery{BookIDs: []string{LemmaFlagBookID}, Page: 1})["lesen"], "another selected Book shows its own reading")
	require.Equal(t, int64(7), marks(domain.VocabularyBrowseQuery{Page: 1})["lesen"], "no selection sums every analyzed Book")
	require.Equal(t, int64(7), marks(domain.VocabularyBrowseQuery{BookIDs: []string{BookID, LemmaFlagBookID}, Page: 1})["lesen"], "two selected Books are summed")
}

func TestVocabularyBrowseScopesTheFixtureLookupMark(t *testing.T) {
	store := NewStore()
	lookedUp := func(query domain.VocabularyBrowseQuery) int64 {
		page, err := store.ListVocabularyBrowsePage(t.Context(), OwnerID, "de", query)
		require.NoError(t, err)
		for _, row := range page.Rows {
			if row.CanonicalLemma == "lesen" {
				return row.LookedUpCount
			}
		}
		require.Failf(t, "row absent", "no lesen row in %+v", page.Rows)
		return 0
	}
	assert.Equal(t, int64(3), lookedUp(domain.VocabularyBrowseQuery{CurrentBookID: BookID, Page: 1}), "the fixture Book's word list keeps its looked up mark")
	assert.Equal(t, int64(3), lookedUp(domain.VocabularyBrowseQuery{Page: 1}), "all Books include the fixture Book's looked up mark")
	assert.Equal(t, int64(3), lookedUp(domain.VocabularyBrowseQuery{BookIDs: []string{BookID, LemmaFlagBookID}, Page: 1}), "a selection including the fixture Book keeps its looked up mark")
	assert.Zero(t, lookedUp(domain.VocabularyBrowseQuery{BookIDs: []string{LemmaFlagBookID}, Page: 1}), "a selection without the fixture Book has no looked up mark")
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

func TestConcordanceReadByYouFilterKeepsOnlyTheSeededMetOccurrences(t *testing.T) {
	store := NewStore()
	last := time.Now().UTC().Add(-2 * time.Hour)
	store.SeedBookEncounters(OwnerID, BookID, "de", []SeededEncounter{ReadByYouFixtureEncounter(last)})

	read := func(readByYou bool, page int) domain.ConcordanceResult {
		result, err := store.ListVocabularyConcordance(t.Context(), OwnerID, "de", domain.ConcordanceLookup{
			Language: "de", Term: "Gewissen", Match: domain.ConcordanceMatchLemma, Priority: BookID, Page: page, ReadByYou: readByYou,
		})
		require.NoError(t, err)
		return result
	}

	unfiltered := read(false, 1)
	assert.Len(t, unfiltered.Occurrences, 25)
	assert.True(t, unfiltered.HasNext)

	first := read(true, 1)
	assert.Len(t, first.Occurrences, 25, "the met set still fills its first page")
	assert.True(t, first.HasNext)
	second := read(true, 2)
	assert.Len(t, second.Occurrences, 2, "27 met occurrences leave two on page 2")
	assert.False(t, second.HasNext)
	assert.True(t, second.HasPrevious)
	assert.NotEqual(t, first.Occurrences[0].UnitStartOffset, second.Occurrences[0].UnitStartOffset, "the pages partition the filtered set")

	unfilteredSecond := read(false, 2)
	assert.Len(t, unfilteredSecond.Occurrences, 5, "the filter drops the three never-read occurrences")
}
