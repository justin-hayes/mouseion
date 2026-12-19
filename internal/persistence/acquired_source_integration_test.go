//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestFindAcquiredSourceForBook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "acquired-source")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Metadata only", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de",
	})
	require.NoError(t, err)
	source, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "de", SourceIdentifier: "book-source", Title: "Source",
		MediaType: "application/epub+zip", Content: []byte("epub"), FullText: "text",
	}, extractedUnitsFixture())
	require.NoError(t, err)
	require.NoError(t, store.LinkSourceToBook(ctx, owner.ID, book.ID, source.ID))

	t.Run("a missing Book has no acquired source", func(t *testing.T) {
		_, found, err := store.FindAcquiredSourceForBook(ctx, owner.ID, "00000000-0000-0000-0000-000000000000")
		require.NoError(t, err)
		require.False(t, found)
	})
	t.Run("a metadata-only Book has no acquired source", func(t *testing.T) {
		metadata, err := store.CreateBook(ctx, domain.Book{
			OwnerID: owner.ID, Title: "Still metadata only", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de",
		})
		require.NoError(t, err)
		_, found, err := store.FindAcquiredSourceForBook(ctx, owner.ID, metadata.ID)
		require.NoError(t, err)
		require.False(t, found)
	})
	t.Run("an acquired Book returns its current source", func(t *testing.T) {
		got, found, err := store.FindAcquiredSourceForBook(ctx, owner.ID, book.ID)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, source.ID, got.ID)
		require.Equal(t, source.SourceIdentifier, got.SourceIdentifier)
		require.Equal(t, source.ContentHash, got.ContentHash)
		require.Equal(t, source.ContentDigest, got.ContentDigest)
		require.Equal(t, source.ContentRevisionID, got.ContentRevisionID)
	})
}
