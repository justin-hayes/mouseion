package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookReadingShareReturnsTheSeededUnitsOfOneBook(t *testing.T) {
	t.Parallel()
	store := NewStore()
	readAt := time.Date(2026, time.March, 2, 10, 0, 0, 0, time.UTC)
	store.SeedBookReadingShare(OwnerID, BookID, 50, []SeededReadingShareUnit{
		{UnitID: "one", Title: "Kapitel Eins", Share: 75, LastRead: readAt},
		{UnitID: "two", Title: "Kapitel Zwei", Share: 50, LastRead: readAt.Add(-time.Hour)},
		{UnitID: "three", Title: "Kapitel Drei"},
	})
	store.SeedBookReadingShare(OwnerID, LemmaFlagBookID, 100, []SeededReadingShareUnit{{UnitID: "other", Title: "Anderes", Share: 100}})

	share, err := store.BookReadingShare(t.Context(), OwnerID, BookID)
	require.NoError(t, err)
	assert.Equal(t, 50, share.Total)
	assert.Equal(t, []domain.BookReadingShareUnit{
		{UnitID: "one", Title: "Kapitel Eins", Share: 75, LastRead: readAt},
		{UnitID: "two", Title: "Kapitel Zwei", Share: 50, LastRead: readAt.Add(-time.Hour)},
		{UnitID: "three", Title: "Kapitel Drei"},
	}, share.Units)

	t.Run("another Book's reading is not returned", func(t *testing.T) {
		t.Parallel()
		other, err := store.BookReadingShare(t.Context(), OwnerID, LemmaFlagBookID)
		require.NoError(t, err)
		assert.Equal(t, 100, other.Total)
	})
	t.Run("another learner's reading is not returned", func(t *testing.T) {
		t.Parallel()
		other, err := store.BookReadingShare(t.Context(), "someone-else", BookID)
		require.NoError(t, err)
		assert.Empty(t, other.Units)
	})
	t.Run("a Book with nothing seeded shows nothing", func(t *testing.T) {
		t.Parallel()
		other, err := store.BookReadingShare(t.Context(), OwnerID, "fixture-no-reading")
		require.NoError(t, err)
		assert.Empty(t, other.Units)
	})
}
