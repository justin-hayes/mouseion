//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// testConnection is one OPDS connection row, which tests seed with SQL: no
// application path creates one any more (ADR 0147).
type testConnection struct {
	ID, OwnerID, Name string
}

// insertTestConnection inserts one connection row directly.
func insertTestConnection(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, name string) testConnection {
	t.Helper()
	connection := testConnection{OwnerID: owner, Name: name}
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO opds_connections(owner_id, name, url, language) VALUES($1, $2, $3, '') RETURNING id::text`,
		owner, name, "https://catalog.example/opds/"+name).Scan(&connection.ID))
	return connection
}

// seedCatalogueBook seeds a To Read Book carrying the catalog-entry alias an
// OPDS Add used to leave, so migration and read tests can start from that
// legacy shape.
func seedCatalogueBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, connectionID, identifier, title, author, language string) (domain.Book, error) {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title, Author: author, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: language,
	})
	if err != nil {
		return domain.Book{}, err
	}
	_, err = store.Pool().Exec(ctx, `INSERT INTO book_aliases(owner_id, book_id, connection_id, alias_type, namespace, value)
		VALUES($1, $2, $3, $4, $5, $6)`, owner, book.ID, connectionID, domain.AliasCatalogEntry, domain.NamespaceSourceIdentifier, identifier)
	require.NoError(t, err)
	require.NoError(t, store.SetBookDisposition(ctx, owner, book.ID, domain.BookDispositionToRead))
	return book, nil
}
