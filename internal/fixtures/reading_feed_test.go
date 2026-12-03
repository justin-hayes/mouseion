package fixtures

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOnlyTheMainFixtureBookIsInTheReadingFeed(t *testing.T) {
	t.Parallel()
	store := &Store{}
	file, err := store.GetCurrentLibraryFile(t.Context(), OwnerID, BookID)
	require.NoError(t, err)
	assert.Equal(t, fixtureLibraryFileSHA256, file.SHA256)
	_, err = store.GetCurrentLibraryFile(t.Context(), OwnerID, LemmaFlagBookID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = store.GetCurrentLibraryFile(t.Context(), "someone-else", BookID)
	require.ErrorIs(t, err, domain.ErrNotFound)
}
