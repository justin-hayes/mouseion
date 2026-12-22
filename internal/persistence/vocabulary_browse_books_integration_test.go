//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVocabularyBrowseBooksScopesOwnerAndLanguageAndOrdersByTitle holds the
// dedicated Vocabulary Book-options query: only the learner's Books in the
// requested language return, ordered case-insensitively by title and then Book
// id, with their analysis classification intact.
func TestVocabularyBrowseBooksScopesOwnerAndLanguageAndOrdersByTitle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	alice, err := store.CreateUser(ctx, "vocab-books-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "vocab-books-bob")
	require.NoError(t, err)
	create := func(owner, title, language string) domain.Book {
		t.Helper()
		book, createErr := store.CreateBook(ctx, domain.Book{
			OwnerID: owner, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: language,
		})
		require.NoError(t, createErr)
		return book
	}
	alphaUpper := create(alice.ID, "Alpha", "de")
	alphaLower := create(alice.ID, "alpha", "de")
	beta := create(alice.ID, "Beta", "de")
	create(alice.ID, "Casa", "it")
	create(bob.ID, "Alpha for Bob", "de")
	analyzed, source := createReadingFixtureInLanguage(t, ctx, store, alice.ID, "de", "vocab-books-analyzed")
	makeAnalyzedToReadBook(t, ctx, store, analyzed, source)

	options, err := store.ListVocabularyBrowseBooks(ctx, alice.ID, "DE")
	require.NoError(t, err)
	alphaIDs := []string{alphaUpper.ID, alphaLower.ID}
	expected := []string{minString(alphaIDs[0], alphaIDs[1]), maxString(alphaIDs[0], alphaIDs[1]), beta.ID, analyzed.ID}
	got := make([]string, 0, len(options))
	for _, option := range options {
		got = append(got, option.Book.ID)
		assert.Equal(t, alice.ID, option.Book.OwnerID)
		assert.Equal(t, "de", option.Book.LanguageTag)
	}
	assert.Equal(t, expected, got, "the learner's German Books ordered by lowercased title then id; other languages and owners excluded")

	byID := make(map[string]domain.MyBook, len(options))
	for _, option := range options {
		byID[option.Book.ID] = option
	}
	assert.False(t, byID[beta.ID].Classification().AnalysisInEffect(), "a Book without a current analysis still appears as an unanalyzed option")
	assert.True(t, byID[analyzed.ID].Classification().AnalysisInEffect(), "an analyzed Book keeps its classification for the selector")
	assert.Equal(t, domain.ReadingBucketToRead, byID[analyzed.ID].ReadingBucket)

	none, err := store.ListVocabularyBrowseBooks(ctx, alice.ID, "  ")
	require.NoError(t, err)
	assert.Empty(t, none)
}
