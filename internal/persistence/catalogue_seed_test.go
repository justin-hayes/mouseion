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

// seedAliasedBook seeds a To Read Book with a connectionless
// strong-bibliographic alias for identifier, the shape the retired
// catalog-entry alias left behind (spec #3020, ticket #3160).
func seedAliasedBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, identifier, title, author, language string) (domain.Book, error) {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title, Author: author, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: language,
	})
	if err != nil {
		return domain.Book{}, err
	}
	_, err = store.Pool().Exec(ctx, `INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value)
		VALUES($1, $2, $3, $4, $5)`, owner, book.ID, domain.AliasStrongBibliographic, domain.NamespaceSourceIdentifier, identifier)
	require.NoError(t, err)
	return book, nil
}
