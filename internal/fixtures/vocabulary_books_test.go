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
