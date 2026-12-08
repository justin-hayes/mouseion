//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyCorpusChangedAtAdvancesWhenABookIsCreated holds that the Study
// Corpus change time follows Book creation, not My Books membership (ADR 0167):
// every Book of the language is in the Corpus whatever its bucket.
func TestStudyCorpusChangedAtAdvancesWhenABookIsCreated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-corpus-changed-at")
	require.NoError(t, err)

	before, err := store.StudyCorpusChangedAt(ctx, owner.ID, "de")
	require.NoError(t, err)

	book, err := newTestBook(domain.Book{
		OwnerID:            owner.ID,
		Title:              "German",
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState:      domain.LanguageChosen,
		LanguageTag:        "de",
	})
	require.NoError(t, err)
	_, err = store.CreateBook(ctx, book)
	require.NoError(t, err)

	after, err := store.StudyCorpusChangedAt(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.True(t, after.After(before), "a created Book advances the Corpus change time")
}
