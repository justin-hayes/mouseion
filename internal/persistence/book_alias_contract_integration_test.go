//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookAliasTypeContract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)

	owner, err := store.CreateUser(ctx, "alias-contract-owner")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Contract", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	err = store.AddBookAlias(ctx, owner.ID, book.ID, domain.AliasStrongBibliographic, "isbn", "978-contract")
	require.NoError(t, err)
	t.Run("the retired catalog-entry alias type is rejected", func(t *testing.T) {
		err := store.AddBookAlias(ctx, owner.ID, book.ID, "catalog_entry", domain.NamespaceSourceIdentifier, "retired")
		require.Error(t, err, "the retired catalog-entry alias type was accepted")
	})
	var aliasCount int
	err = store.Pool().QueryRow(ctx, `SELECT count(*) FROM book_aliases WHERE owner_id=$1`, owner.ID).Scan(&aliasCount)
	require.NoError(t, err)
	assert.Equal(t, 1, aliasCount)
}
