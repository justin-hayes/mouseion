package fixtures

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVocabularyBrowseBooksListsLanguageOptionsInTitleOrder(t *testing.T) {
	t.Parallel()
	store := NewStore()
	store.books = nil
	store.myBooks = []domain.MyBook{
		{Book: domain.Book{ID: "book-beta", OwnerID: OwnerID, Title: "Beta", LanguageTag: "de"}},
		{Book: domain.Book{ID: "book-alpha-b", OwnerID: OwnerID, Title: "alpha", LanguageTag: "de"}},
		{Book: domain.Book{ID: "book-alpha-a", OwnerID: OwnerID, Title: "ALPHA", LanguageTag: "de"}},
		{Book: domain.Book{ID: "book-italian", OwnerID: OwnerID, Title: "Casa", LanguageTag: "it"}},
		{Book: domain.Book{ID: "book-other", OwnerID: "other-owner", Title: "Fremd", LanguageTag: "de"}},
	}
	options, err := store.ListVocabularyBrowseBooks(context.Background(), OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, options, 3)
	assert.Equal(t, []string{"book-alpha-a", "book-alpha-b", "book-beta"}, []string{
		options[0].Book.ID, options[1].Book.ID, options[2].Book.ID,
	})
}

func TestVocabularyBrowseBooksIncludesUnanalyzedBooksAndTheFixtureBook(t *testing.T) {
	t.Parallel()
	store := NewStore()
	options, err := store.ListVocabularyBrowseBooks(context.Background(), OwnerID, "de")
	require.NoError(t, err)
	byID := make(map[string]domain.MyBook, len(options))
	for _, option := range options {
		byID[option.Book.ID] = option
	}
	analyzed, ok := byID[BookID]
	require.True(t, ok, "the fixture Book is a German option")
	assert.True(t, analyzed.Classification().AnalysisInEffect())
	unanalyzed, ok := byID["fixture-not-analyzed"]
	require.True(t, ok, "a Book without a current analysis is still an option")
	assert.False(t, unanalyzed.Classification().AnalysisInEffect())
	assert.NotContains(t, byID, "fixture-empty", "another study language's Books are excluded")
	assert.NotContains(t, byID, ItalianGoalBookID, "another study language's Books are excluded")

	require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioNoAnalysis))
	scenario, err := store.ListVocabularyBrowseBooks(context.Background(), OwnerID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, scenario)
	for _, option := range scenario {
		assert.False(t, option.Classification().AnalysisInEffect(), "the no-analysis scenario leaves every option without a current analysis")
	}
}

func TestVocabularyBrowseBooksKeepsReadingStateForComingUp(t *testing.T) {
	t.Parallel()
	store := NewStore()
	options, err := store.ListVocabularyBrowseBooks(context.Background(), OwnerID, "de")
	require.NoError(t, err)
	byID := make(map[string]domain.MyBook, len(options))
	for _, option := range options {
		byID[option.Book.ID] = option
	}
	current := byID[BookID]
	assert.Equal(t, domain.ReadingBucketStarted, current.ReadingBucket)
	assert.True(t, current.Classification().AnalysisInEffect(), "the fixture Book keeps its current analysis so Coming up can be offered")
}

func TestVocabularyBrowseStudyStateCountsMatchSeededRows(t *testing.T) {
	store := NewStore()
	ctx := context.Background()
	sum := func(counts map[domain.VocabularyStudyState]int64) int64 {
		var total int64
		for _, count := range counts {
			total += count
		}
		return total
	}
	wantSingle := map[domain.VocabularyStudyState]int64{
		domain.VocabularyStudyNotIntroduced: 1,
		domain.VocabularyStudyInStudy:       1,
		domain.VocabularyStudyMature:        1,
		domain.VocabularyStudyMarkedKnown:   0,
		domain.VocabularyStudyDiscarded:     0,
	}

	t.Run("single Book path counts its seeded rows", func(t *testing.T) {
		page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{
			Language: "de", CurrentBookID: BookID, ReadingBookID: BookID, Page: 1,
		})
		require.NoError(t, err)
		require.Equal(t, wantSingle, page.StudyStateCounts)
		assert.Equal(t, page.ScopedInventoryTotal, sum(page.StudyStateCounts))
	})

	t.Run("selected Books path counts its seeded rows", func(t *testing.T) {
		page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{
			Language: "de", BookIDs: []string{BookID}, Sort: "occurrences", Page: 1,
		})
		require.NoError(t, err)
		require.Equal(t, wantSingle, page.StudyStateCounts)
		assert.Equal(t, page.ScopedInventoryTotal, sum(page.StudyStateCounts))
	})

	t.Run("filters do not change counts", func(t *testing.T) {
		page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{
			Language: "de", BookIDs: []string{BookID}, Prefix: "haus", StudyState: domain.VocabularyStudyMature, Page: 1,
		})
		require.NoError(t, err)
		require.Len(t, page.Rows, 1)
		require.Equal(t, wantSingle, page.StudyStateCounts)
		assert.Equal(t, int64(3), page.ScopedInventoryTotal)
		assert.Equal(t, page.ScopedInventoryTotal, sum(page.StudyStateCounts))
	})

	t.Run("all-Books scope counts its seeded rows before filters", func(t *testing.T) {
		wantAll := map[domain.VocabularyStudyState]int64{
			domain.VocabularyStudyNotIntroduced: 24,
			domain.VocabularyStudyInStudy:       1,
			domain.VocabularyStudyMature:        1,
			domain.VocabularyStudyMarkedKnown:   0,
			domain.VocabularyStudyDiscarded:     0,
		}
		cases := []struct {
			name  string
			query domain.VocabularyBrowseQuery
		}{
			{name: "no filter", query: domain.VocabularyBrowseQuery{Language: "de", Page: 1}},
			{name: "prefix filter", query: domain.VocabularyBrowseQuery{Language: "de", Prefix: "paging", Page: 1}},
			{name: "state filter", query: domain.VocabularyBrowseQuery{Language: "de", StudyState: domain.VocabularyStudyMature, Page: 1}},
			{name: "part-of-speech filter", query: domain.VocabularyBrowseQuery{Language: "de", UPOS: []string{"NOUN"}, Page: 1}},
			{name: "Coming up filter", query: domain.VocabularyBrowseQuery{Language: "de", Upcoming: true, Page: 1}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", tc.query)
				require.NoError(t, err)
				require.Equal(t, wantAll, page.StudyStateCounts)
				assert.Equal(t, int64(26), page.ScopedInventoryTotal)
				assert.Equal(t, page.ScopedInventoryTotal, sum(page.StudyStateCounts))
			})
		}
	})

	t.Run("withheld scenarios zero counts in both paths", func(t *testing.T) {
		for _, scenario := range []string{
			VocabularyBrowseScenarioNoAnalysis, VocabularyBrowseScenarioNoVocabulary,
			VocabularyBrowseScenarioCountsUpdating, VocabularyBrowseScenarioCountsUnavailable,
		} {
			t.Run(scenario, func(t *testing.T) {
				require.NoError(t, store.SetVocabularyBrowseScenario(scenario))
				single, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{
					Language: "de", CurrentBookID: BookID, ReadingBookID: BookID, Page: 1,
				})
				require.NoError(t, err)
				assert.Zero(t, sum(single.StudyStateCounts), "single Book")
				selected, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{
					Language: "de", BookIDs: []string{BookID}, Page: 1,
				})
				require.NoError(t, err)
				assert.Zero(t, sum(selected.StudyStateCounts), "selected Books")
				require.NoError(t, store.SetVocabularyBrowseScenario(VocabularyBrowseScenarioDefault))
			})
		}
	})
}

func TestVocabularyBrowseComingUpServesTheSelectedStartedFixtureBook(t *testing.T) {
	t.Parallel()
	store := NewStore()
	page, err := store.ListVocabularyBrowsePage(context.Background(), OwnerID, "de", domain.VocabularyBrowseQuery{
		Language: "de", CurrentBookID: routeMatchBookID, ReadingBookID: routeMatchBookID,
		BookIDs: []string{routeMatchBookID}, Upcoming: true, Sort: "occurrences", Page: 1,
	})
	require.NoError(t, err)
	require.Len(t, page.Books, 1)
	assert.Equal(t, routeMatchBookID, page.Books[0].ID)
	assert.Equal(t, int64(1), page.AnalyzedBooks)
	assert.Equal(t, int64(2), page.Total)
	require.Len(t, page.Rows, 2)
	assert.Equal(t, "lesen", page.Rows[0].CanonicalLemma)
	assert.Equal(t, int64(3), page.Rows[0].UpcomingCount)
	assert.Equal(t, "haus", page.Rows[1].CanonicalLemma)
	assert.Equal(t, int64(2), page.Rows[1].UpcomingCount)

	// A Current reading request that is not Coming up keeps the Book detail
	// fixture's single-Book contract.
	other, err := store.ListVocabularyBrowsePage(context.Background(), OwnerID, "de", domain.VocabularyBrowseQuery{
		Language: "de", CurrentBookID: routeMatchBookID, Page: 1,
	})
	require.NoError(t, err)
	assert.Empty(t, other.Books)
	assert.Empty(t, other.Rows)
}
