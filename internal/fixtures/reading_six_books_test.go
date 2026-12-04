package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSeedReadingSixBooksLaysOutTheReferenceShelf pins the six-Book fixture the
// Reading-across-languages browser spec reads: six Started Books in four
// languages, the Italian Book as the one Current reading, three Also reading
// cards and the two-Book summary row.
func TestSeedReadingSixBooksLaysOutTheReferenceShelf(t *testing.T) {
	t.Parallel()
	store := NewStore()
	store.SeedReadingSixBooks(OwnerID)
	ctx := context.Background()

	books, err := store.ListMyBooksWithEvidence(ctx, OwnerID)
	require.NoError(t, err)
	require.Len(t, books, 6)
	languages := make(map[string]struct{}, 4)
	for _, book := range books {
		assert.Equal(t, domain.ReadingBucketStarted, book.ReadingBucket, book.Book.ID)
		assert.NotNil(t, book.LastRead, book.Book.ID)
		assert.Equal(t, domain.BookCoverAvailable, book.Cover.State, book.Book.ID)
		assert.Positive(t, book.CoverageTotalTokens, book.Book.ID)
		languages[book.Book.LanguageTag] = struct{}{}
	}
	assert.Len(t, languages, 4)

	current, err := store.GetCurrentReadingAcrossLanguages(ctx, OwnerID)
	require.NoError(t, err)
	require.NotNil(t, current)
	assert.Equal(t, readingSixItalianBookID, current.BookID)

	features := domain.FeatureReading(books, current.BookID, time.Now())
	require.NotNil(t, features.Hero)
	assert.Equal(t, readingSixItalianBookID, features.Hero.Book.ID)
	assert.Equal(t, []string{
		readingSixGermanBookID, readingSixOdysseyBookID, readingSixCaesarBookID,
	}, fixtureBookIDs(features.AlsoReading))
	assert.Equal(t, []string{
		readingSixAnabasisBookID, readingSixOvidBookID,
	}, fixtureBookIDs(features.Remaining))
	assert.True(t, features.ShowLanguageLabels)
}
