//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestADocumentDigestIsRecordedOnlyWithItsOrigin proves the set never takes a
// digest whose origin is unnamed, on a new revision and on an existing one.
func TestADocumentDigestIsRecordedOnlyWithItsOrigin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)
	owner, err := store.CreateUser(ctx, "digest-origin", false)
	require.NoError(t, err)
	const digest = "59d481d168cca6267322f150c5f6a2a3"

	t.Run("a new revision with a digest and no origin is rejected", func(t *testing.T) {
		_, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{OwnerID: owner.ID, Language: "de", SourceIdentifier: "no-origin", Title: "No origin", MediaType: "application/epub+zip", Content: []byte("text"), FullText: "text", ContentHash: "no-origin-hash", DocumentDigest: digest}, extractedUnitsFixture())
		require.ErrorContains(t, err, "origin is required")
	})

	t.Run("filling an existing revision with no origin is rejected", func(t *testing.T) {
		source, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{OwnerID: owner.ID, Language: "de", SourceIdentifier: "with-origin", Title: "With origin", MediaType: "application/epub+zip", Content: []byte("text"), FullText: "text", ContentHash: "with-origin-hash"}, extractedUnitsFixture())
		require.NoError(t, err)
		err = store.FillContentRevisionDocumentDigest(ctx, owner.ID, source.ContentRevisionID, digest, "")
		require.ErrorContains(t, err, "origin is required")
	})
}
