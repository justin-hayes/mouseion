//go:build integration

package webapp

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/require"
)

// seedWebappToReadBook seeds one chosen To Read Book.
func seedWebappToReadBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, title, author, language string) domain.Book {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title, Author: author, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: language,
	})
	require.NoError(t, err)
	require.NoError(t, store.SetBookDisposition(ctx, owner, book.ID, domain.BookDispositionToRead))
	return book
}

// seedWebappSelectedCover seeds a To Read Book that selected a Catalog entry's
// cover before OPDS catalog connections were retired (ADR 0147). Nothing writes
// such a selection any more, so the rows are inserted directly. An empty body
// is an unavailable cover.
func seedWebappSelectedCover(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, title, contentHash string, body []byte) domain.Book {
	t.Helper()
	book := seedWebappToReadBook(t, ctx, store, owner, title, "", "de")
	var connectionID string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`INSERT INTO opds_connections(owner_id, name, url, language) VALUES($1, $2, 'https://cover.example/opds', '') RETURNING id::text`,
		owner, title).Scan(&connectionID))
	if len(body) > 0 {
		_, err := store.Pool().Exec(ctx, `
			INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, media_type, width, height, content_hash, bytes)
			VALUES($1, $2, 'entry', 'available', now(), 'image/png', 2, 3, $3, $4)`, owner, connectionID, contentHash, body)
		require.NoError(t, err)
	} else {
		_, err := store.Pool().Exec(ctx, `
			INSERT INTO catalog_entry_covers(owner_id, connection_id, entry_identifier, state, advertised_at, failure_reason)
			VALUES($1, $2, 'entry', 'unavailable', now(), 'fetch failed')`, owner, connectionID)
		require.NoError(t, err)
	}
	_, err := store.Pool().Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, selected_connection_id, selected_source_identifier)
		VALUES($1, $2, $3, 'entry')`, owner, book.ID, connectionID)
	require.NoError(t, err)
	return book
}
