//go:build integration

package cataloguesync

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeletingConnectionRemovesItsCatalogueIndexAndKeepsBooks(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "catalogue-index-integration-secret")
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "catalogue index store", store.Close)
	owner, err := store.CreateUser(ctx, "catalogue-index-owner", false)
	require.NoError(t, err)
	connection, err := store.CreateOpdsConnection(ctx, owner.ID, domain.OpdsConnection{Name: "Index catalog", URL: "https://catalog.example/opds"})
	require.NoError(t, err)
	require.NoError(t, store.ReconcileCatalogueIndex(ctx, owner.ID, connection.ID, []domain.CatalogueIndexEntry{{
		EntryIdentifier: "entry-de", Title: "German title", Author: "German author", LanguageTag: "de", EPUBHref: "https://catalog.example/de.epub",
	}}, time.Now()))
	added, err := store.AddCatalogueEntry(ctx, owner.ID, connection.ID, "entry-de")
	require.NoError(t, err)
	require.NoError(t, store.DeleteOpdsConnection(ctx, owner.ID, connection.ID))

	entries, err := store.ListCatalogueEntries(ctx, owner.ID, connection.ID)
	require.NoError(t, err)
	assert.Empty(t, entries)
	var indexRows int
	err = store.Pool().QueryRow(ctx, `SELECT count(*) FROM catalogue_entries WHERE connection_id=$1`, connection.ID).Scan(&indexRows)
	require.NoError(t, err)
	assert.Zero(t, indexRows, "deleting a connection left its index rows behind")
	books, err := store.ListMyBooks(ctx, owner.ID)
	require.NoError(t, err)
	require.Len(t, books, 1, "deleting a connection removed Books")
	assert.Equal(t, added.Book.ID, books[0].ID)
}
